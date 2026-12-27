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
	version uint32
	at      time.Time
	pairs   *pairs
	groups  map[uint32]*float64

	quiet sync.Mutex
	said  time.Time // when failed wrote to the journal

	tagged  kept[map[uint32]int64]   // see taggedFlows
	counted kept[map[uint32]float64] // see countedShares
}

const (
	figuresKept = 5 * time.Minute
	maxPairs    = 3_000_000 // about 50 MB. A network with more shows no figures by range
	maxGroups   = 60        // whose share a page shows
)

// pairs is the counted traffic of the past day between any two ranges, by their numbers. Every sum by range, label,
// organization and list is made from it: a flow between two ranges of one label counts once.
type pairs struct {
	from     time.Time
	src, dst []uint32
	bytes    []uint64
	total    float64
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

// day reads the pairs, or gives those of a moment ago. nil: not known.
func (f *figures) day(ctx context.Context, v model.Viewer) *pairs {
	f.mu.Lock()
	defer f.mu.Unlock()
	now, version := f.s.Now(), f.s.Settings.Current().Version
	if f.pairs != nil && f.version == version && now.Sub(f.at) < figuresKept {
		return f.pairs
	}
	p := &pairs{from: model.Settled(now).Add(-day).Truncate(5 * time.Minute)}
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
		f.failed(err)
		return nil
	}
	if len(p.src) > maxPairs {
		f.s.Log.Warn("the lists show no amounts by range: there are too many pairs of ranges", "limit", maxPairs)
		return nil
	}
	f.pairs, f.version, f.at, f.groups = p, version, now, nil
	return p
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
	for _, ids := range of {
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

// groupShares gives the part of the counted traffic whose far end is in each group: the same as the page of the group.
func (s *Server) groupShares(ctx context.Context, v model.Viewer, ids []int64) map[uint32]*float64 {
	p := s.figures.day(ctx, v)
	if p == nil || len(ids) > maxGroups {
		return nil
	}
	s.figures.mu.Lock()
	held := maps.Clone(s.figures.groups)
	s.figures.mu.Unlock()
	if held == nil {
		held = map[uint32]*float64{}
	}
	off := map[uint32]bool{}
	for _, g := range s.Settings.Current().Groups {
		off[g.ID] = g.Disabled
	}
	missing := slices.DeleteFunc(slices.Clone(ids), func(id int64) bool {
		_, has := held[uint32(id)]
		return has || off[uint32(id)]
	})
	var mu sync.Mutex // of held, from here on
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
			mu.Lock()
			defer mu.Unlock()
			if a.Total.In != nil && a.Total.Out != nil {
				held[uint32(id)] = share(new(*a.Total.In+*a.Total.Out), p.total)
			}
		})
	}
	all.Wait()
	s.figures.mu.Lock()
	defer s.figures.mu.Unlock()
	if s.figures.pairs == p {
		s.figures.groups = held
	}
	return held
}

// categoryShares gives the part of each application of the counted traffic.
func (s *Server) categoryShares(ctx context.Context, v model.Viewer) map[uint32]float64 {
	a, err := s.Questions.Query(ctx, v, model.Query{View: apitypes.QueryViewCounted, Kind: apitypes.QueryKindRanking, GroupBy: []string{"app"}, Limit: 500, Time: yesterday})
	if err != nil {
		s.figures.failed(err)
		return nil
	}
	total := both(a.Total)
	out := map[uint32]float64{}
	if total == nil || *total == 0 {
		return out
	}
	for _, c := range s.Settings.Current().Categories {
		out[uint32(c.ID)] = 0
	}
	for _, r := range a.Rows {
		id, _ := strconv.ParseUint(r.Key[0].Id, 10, 32)
		if n := both(r); n != nil {
			out[uint32(id)] = *n / *total
		}
	}
	return out
}

func both(r model.Row) *float64 {
	if r.In == nil || r.Out == nil {
		return nil
	}
	return new(*r.In + *r.Out)
}

// taggedFlows counts the counted records of the past day by their tags. nil: not known.
func (s *Server) taggedFlows(ctx context.Context) map[uint32]int64 {
	out, err := s.figures.tagged.try(ctx, s.Now(), s.readTagged)
	if err != nil {
		s.figures.failed(err)
	}
	return out
}

func (s *Server) readTagged(ctx context.Context) (map[uint32]int64, error) {
	a := &query.Args{}
	rows, err := rowsOf[struct {
		Tag uint32
		N   int64
	}](ctx, s, own, "SELECT arrayJoin(tags) AS Tag, count() AS N FROM flow WHERE time >= "+a.Moment(model.Settled(s.Now()).Add(-day))+" AND mark = 1 GROUP BY Tag", a)
	if err != nil {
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
