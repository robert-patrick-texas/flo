package query

import (
	"cmp"
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	mostFans  = 200 // hosts that the answer has
	mostHeavy = 500 // hosts whose usual value is looked up, for the order by bytes
	mostHours = 24  // hours of each of them: a host with a large job each night has its unusual hour beside it
	usualDays = 7   // before the hour of a host
	leastDays = 3   // of these that must be measured
)

// fan is one host in one hour: its busiest one, or the most unusual one.
type fan struct {
	X              netip.Addr // the host
	C              int64      // the hour, counted from the start of the period
	N, Ports, Sent int64
	one

	ByHosts, ByBytes int64 // its place in each order. 0: none

	at                time.Time
	usual, usualBytes *float64
	answered          *float64
}

// FanOut ranks hosts by how many others they contacted in their busiest hour, or by how much more than usual they sent in one.
func (q *Querier) FanOut(ctx context.Context, v model.Viewer, in apitypes.FanOutQuery) (*apitypes.FanOuts, error) {
	out := &apitypes.FanOuts{Items: []apitypes.HostFanOut{}}
	focus := apitypes.Focus{Selection: in.Selection, Search: in.Search, Time: in.Time}
	var err error
	out.Info, err = q.look(ctx, v, focus, sighting{back: (usualDays + 1) * 24 * time.Hour, met: true, hours: true, dir: directionOf(string(in.Direction))}, func(ctx context.Context, s *sight) error {
		out.Items = []apitypes.HostFanOut{} // it can be a second try
		heavy := in.Order == apitypes.FanOutQueryOrderBytes
		fans, err := s.fans(ctx, heavy)
		if err != nil || len(fans) == 0 {
			return err
		}
		if err := s.usual(ctx, fans); err != nil {
			return err
		}
		if heavy {
			slices.SortStableFunc(fans, func(a, b *fan) int { return cmp.Compare(b.more(), a.more()) })
			seen := map[netip.Addr]bool{}
			fans = slices.DeleteFunc(fans, func(f *fan) bool { defer func() { seen[f.X] = true }(); return seen[f.X] })
		}
		if len(fans) > mostFans {
			fans = fans[:mostFans]
			s.note("There are more than " + itoa(mostFans) + " hosts. These are the first of them. Choose a shorter period, or select less.")
		}
		if err := s.answered(ctx, fans); err != nil {
			return err
		}
		list := make([]place, len(fans))
		for i, f := range fans {
			list[i] = f.one.at(f.X, 0)
		}
		for i, host := range s.named(ctx, list) {
			f := fans[i]
			out.Items = append(out.Items, apitypes.HostFanOut{Host: host, Hosts: f.N, Usual: f.usual, Ports: f.Ports, Answered: f.answered, At: f.at, Bytes: float64(f.Sent), UsualBytes: f.usualBytes})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// more is what a host sent above its usual value. Where that is not known it can be all of it: a new host is no host to hide.
func (f *fan) more() float64 {
	if f.usualBytes == nil {
		return float64(f.Sent)
	}
	return float64(f.Sent) - *f.usualBytes
}

// hourly cuts a stretch of time into whole hours. The first one begins at or before it.
func hourly(from int64) cells { return cells{step: hour, eras: []era{{from, from / hour * hour}}} }

// began is SQL that is true where the source began the conversation.
const began = "initiator = 1"

// hours gives the SELECT of what each source sent and contacted by the hour. hosts holds it to some of them, and Host pairs can answer then. nil: all. wanted are the
// stretches of whole hours that it reads. None: all of the time.
func (s *sight) hours(a *args, from, to int64, hosts []netip.Addr, wanted ...span) string {
	qu := *s.qu
	if hosts != nil {
		qu.terms = append(slices.Clone(qu.terms), term{field: "host", end: "src", addrs: hosts})
	}
	if hosts == nil {
		qu.family = records // every host by the hour is as many rows in both, and the table needs more memory for it
	}
	b := s.builder(a, &qu, from, to)
	more := append([]string{"src_addr AS x", "dst_addr AS y", began + " AS asks", cmp.Or(b.mine(), "1") + " AS mine"}, b.facts("1", source)...)
	if len(wanted) == 0 || b.long() {
		wanted = []span{{from, to}}
	}
	var parts []string
	for _, x := range wanted {
		parts = append(parts, qu.selects(a, qu.fit(s.kept, period{from: x.from, to: x.to}), shape{cells: hourly(from), more: more})...)
	}
	return "SELECT x, toInt64(c) AS c, toInt64(uniqExactIf(y, asks)) AS n, toInt64(sum(b)) AS sent, " + strings.Join(choose("1", "b"), ", ") + " FROM (" + strings.Join(parts, " UNION ALL ") + ") WHERE mine GROUP BY x, c"
}

// fansSQL gives the hosts for both orders, each with its place in them: its busiest hour, and its hours with the most bytes. The page asks
// for both at once, and this way flo reads the records once.
func (s *sight) fansSQL(a *args) string {
	hours := "SELECT *, row_number() OVER (PARTITION BY x ORDER BY n DESC, sent DESC, c) AS nth, row_number() OVER (PARTITION BY x ORDER BY sent DESC, n DESC, c) AS nthsent, " +
		"max(tuple(n, sent)) OVER (PARTITION BY x) AS top, max(tuple(sent, n)) OVER (PARTITION BY x) AS topsent FROM (" + s.hours(a, s.p.from, s.p.to, nil) + ")"
	placed := "SELECT * EXCEPT (top, topsent), dense_rank() OVER (ORDER BY top DESC, x) AS place, dense_rank() OVER (ORDER BY topsent DESC, x) AS placesent FROM (" + hours + ")"
	return "SELECT * EXCEPT (nth, nthsent, place, placesent), if(n > 0 AND nth = 1 AND place <= " + itoa(mostFans+1) + ", place, 0) AS byhosts, if(sent > 0 AND nthsent <= " + itoa(mostHours) + " AND placesent <= " + itoa(mostHeavy+1) +
		", placesent, 0) AS bybytes FROM (" + placed + ") WHERE byhosts > 0 OR bybytes > 0"
}

// fans finds the hosts, each in its busiest hour. heavy: in its hours with the most bytes, of which its usual values say later which one
// to show.
func (s *sight) fans(ctx context.Context, heavy bool) ([]*fan, error) {
	a := &args{}
	list, err := rowsBy[*fan](ctx, s.q, s.fansSQL(a), a)
	place, first := func(f *fan) int64 { return f.ByHosts }, func(f *fan) int64 { return f.N }
	if heavy {
		place, first = func(f *fan) int64 { return f.ByBytes }, func(f *fan) int64 { return f.Sent }
	}
	list = slices.DeleteFunc(list, func(f *fan) bool { return place(f) == 0 })
	slices.SortFunc(list, func(x, y *fan) int {
		return cmp.Or(cmp.Compare(place(x), place(y)), cmp.Compare(first(y), first(x)), cmp.Compare(y.N, x.N), cmp.Compare(y.Sent, x.Sent), cmp.Compare(x.C, y.C))
	})
	if heavy {
		at := map[netip.Addr]bool{}
		for i, f := range list {
			if at[f.X] = true; len(at) > mostHeavy {
				list = list[:i]
				s.note("There are more than " + itoa(mostHeavy) + " hosts that sent something. flo compared those with the largest hours. Choose a shorter period, or select less.")
				break
			}
		}
	}
	for _, f := range list {
		f.at = time.UnixMilli(s.p.from/hour*hour + f.C*hour).UTC()
	}
	return list, err
}

// siteHour is one hour of a site and direction, or of a host.
type siteHour struct {
	site uint32
	dir  model.Direction
	at   int64
}

type hostHour struct {
	host netip.Addr
	at   int64
}

// before gives the same hour of the day on an earlier day, by the clock of flo.
func (s *sight) before(at time.Time, days int) time.Time {
	return at.In(s.qu.zone).AddDate(0, 0, -days).UTC()
}

// usual finds the median of each host for its hour of the day, over the measured days before.
func (s *sight) usual(ctx context.Context, fans []*fan) error {
	first, last := fans[0].at, fans[0].at
	hosts, wanted := []netip.Addr{}, map[int64]bool{}
	for _, f := range fans {
		hosts = append(hosts, f.X)
		first, last = model.Earlier(first, f.at), model.Later(last, f.at)
		for day := 1; day <= usualDays; day++ {
			wanted[s.before(f.at, day).UnixMilli()] = true
		}
	}
	from := max(s.before(first, usualDays).UnixMilli(), (s.since+hour-1)/hour*hour) // an hour that is not whole counts for nothing
	to := s.before(last, 1).UnixMilli() + hour
	if from >= to {
		return nil // flo has no earlier day
	}
	var cut []uint32
	for at := range wanted {
		if at >= from {
			cut = append(cut, uint32((at-from)/hour))
		}
	}
	slices.Sort(cut)
	slices.SortFunc(hosts, netip.Addr.Compare)
	hosts = slices.Compact(hosts)
	a := &args{}
	rows, err := rowsBy[*fan](ctx, s.q, "SELECT * FROM ("+s.hours(a, from, to, hosts, stretchesOf(from, cut)...)+") WHERE c IN "+a.ids(cut), a)
	if e, ok := errors.AsType[*ch.Exception](err); ok && e.IsCode(proto.ErrTooManyRows) {
		s.note("The usual values are not known: they would read too many flows. Choose a shorter period, or select less.")
		return nil
	}
	if err != nil {
		return err
	}
	seen := map[hostHour]*fan{}
	for _, r := range rows {
		seen[hostHour{r.X, from + r.C*hour}] = r
	}
	measured, err := s.measured(ctx, from, to)
	if err != nil {
		return err
	}
	for _, f := range fans {
		var hosts, bytes []float64
		for day := 1; day <= usualDays; day++ {
			at := s.before(f.at, day).UnixMilli()
			if at < from || measured[siteHour{f.Site1, model.Out, at}] < model.Sound {
				continue
			}
			n, sent := 0.0, 0.0 // measured, and nothing came: that is known
			if r := seen[hostHour{f.X, at}]; r != nil {
				n, sent = float64(r.N), float64(r.Sent)
			}
			hosts, bytes = append(hosts, n), append(bytes, sent)
		}
		if len(hosts) >= leastDays {
			f.usual, f.usualBytes = new(model.Median(hosts)), new(model.Median(bytes))
		}
	}
	return nil
}

// mostStretches is how many stretches of time one statement reads: with many it would be too long for the database.
const mostStretches = 8

// stretchesOf joins hours that follow one another. from is where the first one begins. nil: there are too many.
func stretchesOf(from int64, hours []uint32) (out []span) {
	for _, h := range hours {
		at := from + int64(h)*hour
		if n := len(out); n > 0 && out[n-1].to == at {
			out[n-1].to += hour
			continue
		}
		out = append(out, span{at, at + hour})
	}
	if len(out) > mostStretches {
		return nil
	}
	return out
}

// measured gives the coverage of each hour, by site and direction. An hour without a row is not there.
func (s *sight) measured(ctx context.Context, from, to int64) (map[siteHour]float64, error) {
	a := &args{}
	rows, err := rowsBy[struct {
		Site  uint32
		D     uint8
		H     int64
		Share float64
	}](ctx, s.q, "SELECT site, direction AS d, toInt64(toUnixTimestamp(toStartOfHour(time))) AS h, sum(toFloat64(share)) / 60 AS share FROM (SELECT site, direction, time, share FROM coverage_1m FINAL WHERE time >= "+
		a.seconds(from/1000)+" AND time < "+a.seconds(to/1000)+") GROUP BY site, d, h", a)
	out := make(map[siteHour]float64, len(rows))
	for _, r := range rows {
		out[siteHour{r.Site, model.Direction(r.D), r.H * 1000}] = r.Share
	}
	return out, err
}

// answered finds which part of the hosts that each one contacted sent something back, and on how many ports it contacted them: only the records know both. The selection says which ones it contacted. An
// answer counts as one wherever it was counted, whatever the selection leaves out.
func (s *sight) answered(ctx context.Context, fans []*fan) error {
	from := s.p.from / hour * hour
	hosts := []netip.Addr{}
	for _, f := range fans {
		hosts = append(hosts, f.X)
	}
	a := &args{}
	back := *s.qu
	back.terms, back.dir = s.qu.shared(), 0
	side := func(qu question, end, x, y, asks, reply, port string) string {
		qu.terms = append(slices.Clone(qu.terms), term{field: "host", end: end, addrs: hosts})
		b := s.builder(a, &qu, s.p.from, s.p.to)
		return b.records(span{s.p.from, s.p.to}, secondsOf(span{s.p.from, s.p.to}), shape{cells: hourly(s.p.from), more: []string{x + " AS x", y + " AS y", asks + " AS asks", reply + " AS reply", "toInt32(" + port + ") AS port"}})
	}
	mine := cmp.Or(s.builder(a, s.qu, s.p.from, s.p.to).mine(), "1")
	port := "if(" + and(began, mine, in("protocol", a.ids(portProtocols()))) + ", toInt32(dst_port), -1)"
	sql := "SELECT x, toInt64(c) AS c, toInt64(countIf(o)) AS n, toInt64(countIf(o AND i)) AS sent, toInt64(uniqExactArray(ps)) AS ports FROM (SELECT x, c, y, max(asks) AS o, max(reply) AS i, groupUniqArrayIf(port, port >= 0) AS ps FROM (" +
		side(*s.qu, "src", "src_addr", "dst_addr", "toUInt8("+began+")", "toUInt8(0)", port) + " UNION ALL " +
		side(back, "dst", "dst_addr", "src_addr", "toUInt8(0)", "toUInt8(initiator != 1 AND NOT "+refusal+")", "-1") + ") GROUP BY x, c, y) GROUP BY x, c"
	rows, err := rowsBy[*fan](ctx, s.q, sql, a)
	if err != nil {
		return err
	}
	seen := map[hostHour]*fan{}
	for _, r := range rows {
		seen[hostHour{r.X, from + r.C*hour}] = r
	}
	to := (s.p.to + hour - 1) / hour * hour
	measured, err := s.measured(ctx, from, to)
	if err != nil {
		return err
	}
	for _, f := range fans {
		at := f.at.UnixMilli()
		part := float64(min(at+hour, s.p.to)-max(at, s.p.from)) / float64(hour) // of the hour that is in the period
		r := seen[hostHour{f.X, at}]
		if r != nil {
			f.Ports = r.Ports
		}
		if r != nil && r.N > 0 && measured[siteHour{f.Site1, model.In, at}] >= model.Sound*part {
			f.answered = new(float64(r.Sent) / float64(r.N))
		}
	}
	return nil
}
