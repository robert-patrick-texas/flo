package api

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// figures are the amounts of the past day beside the things of a list. A list of settings works without them: while the flow
// database is away they are null.
type figures struct {
	s       *Server
	mu      sync.Mutex
	version uint32        // of the settings that daily is about
	daily   *kept[*pairs] // see day

	quiet sync.Mutex
	said  time.Time // when failed wrote to the journal

	there   kept[time.Time]          // see answers
	tagged  kept[map[uint32]int64]   // see taggedFlows
	counted kept[map[uint32]float64] // see countedShares
}

const (
	figuresKept = 5 * time.Minute
	maxPairs    = 3_000_000 // about 50 MB. A network with more shows no figures by range
	maxGroups   = 60        // whose share one page works out. The next look at it goes on with the others
)

// pairs is the counted traffic of the past day between any two ranges, by their numbers. Every sum by range, label,
// organization and list is made from it: a flow between two ranges of one label counts once.
type pairs struct {
	from     time.Time
	src, dst []uint32
	bytes    []uint64
	total    float64
	measured map[uint32]bool // the sites whose traffic flo knows, at least for a minute

	mu     sync.Mutex
	groups map[uint32]*float64 // see groupShares
}

// failed notes why a list has no figures, once a minute: while the flow database is away, every list has the same reason.
func (f *figures) failed(err error) {
	f.quiet.Lock()
	defer f.quiet.Unlock()
	if now := f.s.Now(); now.Sub(f.said) >= time.Minute {
		f.said = now
		f.s.Log.Warn("a list shows no amounts of the past day", "error", err)
	}
}

// answers asks the flow database for next to nothing, before a list asks for more. So a list waits a few seconds and not for
// the whole time of a question when the database hangs, and the next lists don't wait at all.
func (f *figures) answers(ctx context.Context) error {
	_, err := f.there.try(ctx, f.s.Now(), f.s.Questions.Newest)
	return err
}

func (f *figures) ready(ctx context.Context) bool {
	err := f.answers(ctx)
	if err != nil {
		f.failed(err)
	}
	return err == nil
}

// day reads the pairs, or gives those of a moment ago. nil: not known.
func (f *figures) day(ctx context.Context, v model.Viewer) *pairs {
	if !f.ready(ctx) {
		return nil
	}
	f.mu.Lock()
	if version := f.s.Settings.Current().Version; f.daily == nil || f.version != version {
		f.daily, f.version = &kept[*pairs]{keep: figuresKept}, version
	}
	daily := f.daily
	f.mu.Unlock()
	p, err := daily.try(ctx, f.s.Now(), func(ctx context.Context) (*pairs, error) { return f.readDay(ctx, v) })
	if err != nil {
		f.failed(err)
		return nil
	}
	return p
}

func (f *figures) readDay(ctx context.Context, v model.Viewer) (*pairs, error) {
	p := &pairs{from: model.Settled(f.s.Now()).Add(-day).Truncate(5 * time.Minute), groups: map[uint32]*float64{}}
	if whole, err := f.s.wholeFrom(ctx, "range_pair_5m"); err != nil || p.from.Before(whole) {
		return nil, err
	}
	var src, dst proto.ColUInt32
	var bytes proto.ColUInt64
	a := &query.Args{}
	err := f.s.Questions.Read(ctx, v, "SELECT src_range, dst_range, sum(bytes) AS b FROM range_pair_5m WHERE time >= "+a.Moment(p.from)+" GROUP BY src_range, dst_range LIMIT "+strconv.Itoa(maxPairs+1), a,
		proto.Results{{Name: "src_range", Data: &src}, {Name: "dst_range", Data: &dst}, {Name: "b", Data: &bytes}}, func(rows int) error {
			for i := range rows {
				p.src, p.dst, p.bytes = append(p.src, src.Row(i)), append(p.dst, dst.Row(i)), append(p.bytes, bytes.Row(i))
				p.total += float64(bytes.Row(i))
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	if len(p.src) > maxPairs {
		f.s.Log.Warn("the lists show no amounts by range: there are too many pairs of ranges", "limit", maxPairs)
		return nil, nil
	}
	p.measured, err = f.s.measuredSites(ctx, v, p.from)
	return p, err
}

// wholeFrom is the end of the last part of a table that went early, or long ago. What is left from before it would pass for all of that time, and
// an empty table for no traffic. A part that is still to come went while the clock was ahead.
func (s *Server) wholeFrom(ctx context.Context, table string) (time.Time, error) {
	a := &query.Args{}
	gone, err := query.Small[struct{ Until int64 }](ctx, s.Questions, "SELECT toUnixTimestamp(max(until)) AS Until FROM removed_part WHERE table = "+a.Text(table)+" AND until <= "+a.Moment(s.Now().Add(day)), a)
	if err != nil || len(gone) == 0 {
		return time.Time{}, err
	}
	return unix(gone[0].Until), nil
}

// recordPeriod is period for an answer that adds up the flow records itself. It refuses one whose records went early in part.
func (s *Server) recordPeriod(c *call) (from, to time.Time, err error) {
	if from, to, err = s.period(c); err != nil {
		return from, to, err
	}
	whole, err := s.wholeFrom(c.ctx(), "flow")
	if err == nil && from.Before(whole) {
		err = apitypes.NotPossible("Flow records of this period were removed early.", "Choose a period that begins at "+whole.In(s.Config().Zone()).Format("2006-01-02 15:04")+" or later.")
	}
	return from, to, err
}

// measuredSites gives the sites with a coverage above 0 since a time, for what leaves them. Without any, nothing was measured.
func (s *Server) measuredSites(ctx context.Context, v model.Viewer, from time.Time) (map[uint32]bool, error) {
	a := &query.Args{}
	rows, err := query.Rows[struct{ Site uint32 }](ctx, s.Questions, v, "SELECT DISTINCT site AS Site FROM coverage_1m WHERE time >= "+a.Moment(from)+" AND direction = "+a.Number(int64(model.Out))+" AND share > 0", a)
	out := map[uint32]bool{}
	for _, r := range rows {
		out[r.Site] = true
	}
	return out, err
}

// knows says that no traffic of a range means none, and not that nobody measured it. A range without a site has its traffic
// from all of them.
func (p *pairs) knows(site uint32) bool {
	return p.measured[site] || site < model.FirstNumber && len(p.measured) > 0
}

// sum adds up the bytes of each thing that a range belongs to. of gives the things of a range number: a flow counts once for
// each thing that holds an end of it.
func (p *pairs) sum(of map[uint32][]uint32) map[uint32]float64 {
	out := map[uint32]float64{}
	for i := range p.src {
		left, right := of[p.src[i]], of[p.dst[i]]
		for _, id := range left {
			out[id] += float64(p.bytes[i])
		}
		for _, id := range right {
			if !slices.Contains(left, id) {
				out[id] += float64(p.bytes[i])
			}
		}
	}
	return out
}

// amounts gives the bytes of the past day for each thing of a kind: label, organization, provider or range. A thing whose sum
// would be wrong is not in it.
func (s *Server) amounts(ctx context.Context, v model.Viewer, kind string) (map[uint32]float64, *pairs) {
	p := s.figures.day(ctx, v)
	if p == nil {
		return nil, nil
	}
	now := s.Settings.Current()
	of := s.belongs(now, kind)
	out := p.sum(of)
	sites := map[uint32]uint32{}
	for i := range now.Ranges {
		sites[now.Ranges[i].Number] = now.Ranges[i].Site
	}
	for number, ids := range of {
		if !p.knows(sites[number]) {
			continue
		}
		for _, id := range ids {
			out[id] += 0 // nothing came: that is known
		}
	}
	// Older flows carry the number of the range around a new one. Where the two belong to different things, both sums are wrong
	// for a day. A range that is only watched belongs to the same ones, so nothing shows that it is there.
	for i := range now.Ranges {
		r := &now.Ranges[i]
		if r.Ended != nil || !r.Since.After(p.from) {
			continue
		}
		mine, around := of[r.Number], of[r.Parent]
		for _, id := range slices.Concat(mine, around) {
			if slices.Contains(mine, id) != slices.Contains(around, id) {
				delete(out, id)
			}
		}
	}
	return out, p
}

// belongs leads from the number of each range to the things of a kind that hold it.
func (s *Server) belongs(now *model.Settings, kind string) map[uint32][]uint32 {
	of := map[uint32][]uint32{}
	parents := map[uint32]uint32{}
	switch kind {
	case "organization":
		for _, o := range now.Organizations {
			parents[o.ID] = o.Parent
		}
	case "range":
		for i := range now.Ranges {
			parents[now.Ranges[i].Number] = now.Ranges[i].Parent
		}
	}
	// up gives a thing and all that hold it.
	up := func(id uint32) (all []uint32) {
		for ; id != 0 && !slices.Contains(all, id); id = parents[id] {
			all = append(all, id)
		}
		return all
	}
	var lists *ranges.Table
	if kind == "provider" {
		lists = ranges.TableOf(&model.Settings{Providers: now.Providers})
		for _, l := range now.Providers {
			of[l.Number] = []uint32{l.Number}
		}
	}
	for i := range now.Ranges {
		r := &now.Ranges[i]
		switch kind {
		case "label":
			of[r.Number] = up(r.Label)
		case "organization":
			of[r.Number] = up(r.Organization)
		case "range":
			of[r.Number] = up(r.Number)
		case "provider":
			if n := lists.ListOf(r.Prefix); n != 0 && r.Scope.Outside() {
				of[r.Number] = []uint32{n}
			}
		}
	}
	return of
}

func known(m map[uint32]float64, id int64) *float64 {
	if v, ok := m[uint32(id)]; ok {
		return &v
	}
	return nil
}

func share(part *float64, all float64) *float64 {
	if part == nil || all == 0 {
		return nil
	}
	return new(*part / all)
}

// yesterday is the period of the figures.
var yesterday = model.TimeRange{Last: "24h"}

// groupShares gives the part of the counted traffic whose far end is in each group: the same as the page of the group. It is one
// question for each, so the first look at a long list shows some of them, and the next one more.
func (s *Server) groupShares(ctx context.Context, v model.Viewer, ids []int64) map[uint32]*float64 {
	p := s.figures.day(ctx, v)
	if p == nil {
		return nil
	}
	p.mu.Lock()
	held := maps.Clone(p.groups)
	p.mu.Unlock()
	off := map[uint32]bool{}
	for _, g := range s.Settings.Current().Groups {
		off[g.ID] = g.Disabled
	}
	missing := slices.DeleteFunc(slices.Clone(ids), func(id int64) bool {
		_, has := held[uint32(id)]
		return has || off[uint32(id)]
	})
	missing = missing[:min(len(missing), maxGroups)]
	var all sync.WaitGroup
	turn := make(chan struct{}, 3) // half of what one account may ask at once
	for _, id := range missing {
		all.Go(func() {
			turn <- struct{}{}
			defer func() { <-turn }()
			a, err := s.Questions.Query(ctx, own, model.Query{View: apitypes.QueryViewCounted, Kind: apitypes.QueryKindTotal, Time: yesterday, Selection: []model.Term{{Field: "group", Values: []string{strconv.FormatInt(id, 10)}}}})
			if err != nil {
				s.figures.failed(err)
				return
			}
			p.mu.Lock()
			defer p.mu.Unlock()
			p.groups[uint32(id)] = share(model.Both(a.Total), p.total) // nil: not known, and so it stays until the next pairs
		})
	}
	all.Wait()
	p.mu.Lock()
	defer p.mu.Unlock()
	return maps.Clone(p.groups)
}

// categoryShares gives the part of each application of the counted traffic.
func (s *Server) categoryShares(ctx context.Context, v model.Viewer) map[uint32]float64 {
	if !s.figures.ready(ctx) {
		return nil
	}
	a, err := s.Questions.Query(ctx, v, model.Query{View: apitypes.QueryViewCounted, Kind: apitypes.QueryKindRanking, GroupBy: []string{"app"}, Limit: 500, Time: yesterday})
	if err != nil {
		s.figures.failed(err)
		return nil
	}
	total := model.Both(a.Total)
	out := map[uint32]float64{}
	if total == nil || *total == 0 {
		return out
	}
	for _, c := range s.Settings.Current().Categories {
		out[uint32(c.ID)] = 0
	}
	for _, r := range a.Rows {
		id, _ := strconv.ParseUint(r.Key[0].Id, 10, 32)
		if n := model.Both(r); n != nil {
			out[uint32(id)] = *n / *total
		}
	}
	return out
}

// taggedFlows counts the counted records of the past day by their tags. nil: not known.
func (s *Server) taggedFlows(ctx context.Context) map[uint32]int64 {
	if !s.figures.ready(ctx) {
		return nil
	}
	out, err := s.figures.tagged.try(ctx, s.Now(), s.readTagged)
	if err != nil {
		s.figures.failed(err)
	}
	return out
}

func (s *Server) readTagged(ctx context.Context) (map[uint32]int64, error) {
	a, from := &query.Args{}, model.Settled(s.Now()).Add(-day)
	if whole, err := s.wholeFrom(ctx, "flow"); err != nil || from.Before(whole) {
		return nil, err
	}
	rows, err := query.Rows[struct {
		Tag uint32
		N   int64
	}](ctx, s.Questions, own, "SELECT arrayJoin(tags) AS Tag, count() AS N FROM flow WHERE time >= "+a.Moment(from)+" AND mark = 1 GROUP BY Tag", a)
	if err != nil {
		return nil, err
	}
	if measured, err := s.measuredSites(ctx, own, from); err != nil || len(measured) == 0 {
		return nil, err
	}
	out := map[uint32]int64{}
	for _, t := range s.Settings.Current().Tags {
		out[t.ID] = 0
	}
	for _, r := range rows {
		out[r.Tag] = r.N
	}
	return out, nil
}

// plainAddress writes an address of the flow database as people do: IPv4 without ::ffff:.
func plainAddress(text string) string { return strings.TrimPrefix(text, "::ffff:") }
