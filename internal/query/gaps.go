package query

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// maxSilent is how many silences an answer names, the longest first.
const maxSilent = 200

// maxUnsaid is how many gaps of all routers flo looks at for what is missing before them, the largest first.
const maxUnsaid = 10_000

// gone is what did not arrive from the routers of an answer.
type gone struct {
	timeouts map[uint32]timeouts
	silent   []apitypes.Silence // when one of them sent nothing
	lost     float64            // the share of records that were lost on the way from the others
	unsaid   []unsaidTime
}

// unsaidTime is the time before a gap of a router whose long transfers were to be reported in the gap: see reach.
type unsaidTime struct {
	span
	router uint32
	part   float64 // of the records, how many the gap took
}

// gone reads what did not arrive from the routers whose traffic belongs in the answer.
func (q *Querier) gone(ctx context.Context, qu *question, r covRows, p *period, now int64) (out gone, err error) {
	routers := qu.countedBy(r)
	if out.timeouts, err = q.timeouts(ctx, routers); err != nil || len(routers) == 0 {
		return out, err
	}
	a, wide := &args{}, *p // a gap soon after the period took something from it
	for _, t := range out.timeouts {
		wide.to = max(wide.to, min(p.to+reach(t), now))
	}
	last, end := a.number((p.to+999)/1000), a.number((wide.to+999)/1000)
	rows := "SELECT router, toInt64(toUnixTimestamp(time)) AS t, max(reporting) AS up, sum(records) AS r, sum(lost_records) AS l, if(up, 1 - sum(lost_records + no_template + broken + not_stored) / greatest(1, sum(records + lost_records + no_template + broken)), 0) AS share FROM router_1m FINAL WHERE " +
		wide.minutes(a) + " AND router IN " + a.ids(routers) + " GROUP BY router, time"
	// a and z are the first and the last minute of each silence of a router. g has the last minute of each time that is whole, and every minute
	// that is not: with all minutes of all routers in it, this would take twice as long. cuts are the first minutes of each gap after a whole minute: a
	// silence, a loss or no row at all. A router without any has a row too: the sums are in every row.
	each := "SELECT router, sumIf(l, up AND t < " + last + ") AS lost, sumIf(r, up AND t < " + last + ") AS got, arraySort(groupArrayIf(t, NOT up AND t < " + last + ")) AS s, arrayFilter((x, i) -> i = 1 OR s[i - 1] != x - 60, s, arrayEnumerate(s)) AS a, " +
		"arrayFilter((x, i) -> i = length(s) OR s[i + 1] != x + 60, s, arrayEnumerate(s)) AS z, arraySort(groupArrayIf(t, share >= 1)) AS w, " +
		"arraySort(arrayConcat(arrayMap(x -> (x, toFloat64(1)), arrayFilter((x, i) -> i = length(w) OR w[i + 1] != x + 60, w, arrayEnumerate(w))), groupArrayIf((t, toFloat64(share)), share < 1))) AS g, " +
		"arrayFilter(x -> x.3 > 0, arrayMap((x, i) -> (x.1 + 60, toInt64(-60), if(x.2 < 1 OR x.1 + 60 >= " + end + ", 0, 1 - if(g[i + 1].1 = x.1 + 60, g[i + 1].2, 0))), g, arrayEnumerate(g))) AS cuts FROM (" + rows + ") GROUP BY router"
	var id proto.ColUInt32
	var from, to proto.ColInt64
	var part proto.ColFloat64
	var lost, got proto.ColUInt64
	before := map[uint32]int{} // the routers that were silent as the period began: their place in out
	err = q.ask(ctx, "SELECT router, run.1 AS a, run.2 + 60 AS z, toFloat64(run.3) AS part, lost_all, got_all FROM (SELECT router, arrayConcat(arrayMap((x, y) -> (x, y, toFloat64(0)), a, z), cuts) AS runs, sum(lost) OVER () AS lost_all, sum(got) OVER () AS got_all FROM ("+each+
		")) LEFT ARRAY JOIN runs AS run ORDER BY a > 0 DESC, part DESC, z - a DESC, router, a LIMIT "+itoa(maxUnsaid)+" BY z = 0", a, proto.Results{{Name: "router", Data: &id}, {Name: "a", Data: &from}, {Name: "z", Data: &to}, {Name: "part", Data: &part}, {Name: "lost_all", Data: &lost}, {Name: "got_all", Data: &got}}, func(n int) error {
		if all := lost.Row(0) + got.Row(0); all > 0 {
			out.lost = float64(lost.Row(0)) / float64(all)
		}
		for i := range n {
			at := from.Row(i) * 1000
			if to.Row(i) == 0 {
				if x := (span{max(at-reach(out.timeouts[id.Row(i)]), p.from), min(at, p.to)}); x.from < x.to {
					out.unsaid = append(out.unsaid, unsaidTime{x, id.Row(i), part.Row(i)})
				}
				continue
			}
			if at == 0 || len(out.silent) == maxSilent {
				continue
			}
			s := apitypes.Silence{Router: qu.ix.ref("router", id.Row(i)), Site: qu.ix.ref("site", qu.ix.siteOfRouter(id.Row(i))), From: time.UnixMilli(at).UTC()}
			if at <= p.from {
				before[id.Row(i)] = len(out.silent)
			}
			if end := to.Row(i) * 1000; end < now {
				s.To = time.UnixMilli(min(end, p.to)).UTC()
			}
			out.silent = append(out.silent, s)
		}
		return nil
	})
	if err != nil || len(before) == 0 {
		return out, err
	}
	return out, q.sinceWhen(ctx, p, before, out.silent)
}

// before notes the times whose long transfers can be missing in part: the first of them, and how many more there are.
func (g *gone) before(qu *question) []string {
	names := map[span][]string{}
	for _, x := range g.unsaid {
		names[x.span] = append(names[x.span], qu.ix.ref("router", x.router).Name)
	}
	if len(names) == 0 {
		return nil
	}
	first := slices.MinFunc(slices.Collect(maps.Keys(names)), func(a, b span) int { return cmp.Or(cmp.Compare(a.from, b.from), cmp.Compare(a.to, b.to)) })
	slices.Sort(names[first])
	note := fmt.Sprintf("Long transfers of %s %s can be missing in part: their reports were due in a gap.", format.Some(names[first], few), qu.between(first.from, first.to))
	if more := int64(len(names) - 1); more > 0 {
		note += " So it is before " + format.Plural(more, "more gap") + "."
	}
	return []string{note}
}

// farthest is how long before a period flo looks for the beginning of a silence.
const farthest = 31 * day

// sinceWhen sets the true beginning of each silence that began before the period.
func (q *Querier) sinceWhen(ctx context.Context, p *period, place map[uint32]int, out []apitypes.Silence) error {
	a := &args{}
	var id proto.ColUInt32
	var since proto.ColInt64
	rows := "SELECT router, toInt64(toUnixTimestamp(time)) AS t, max(reporting) AS up FROM router_1m FINAL WHERE time >= " + a.seconds((p.from-farthest)/1000) + " AND time < " + a.seconds(p.from/1000) + " AND router IN " + a.ids(slices.Collect(maps.Keys(place))) + " GROUP BY router, time"
	return q.ask(ctx, "SELECT router, if(max(up), maxIf(t, up) + 60, min(t)) AS since FROM ("+rows+") GROUP BY router", a, proto.Results{{Name: "router", Data: &id}, {Name: "since", Data: &since}}, func(n int) error {
		for i := range n {
			s := &out[place[id.Row(i)]]
			s.From = time.UnixMilli(min(since.Row(i)*1000, s.From.UnixMilli())).UTC()
		}
		return nil
	})
}

// countedBy gives the routers that the rows of coverage stand for.
func (qu *question) countedBy(r covRows) []uint32 {
	if r.routers != nil {
		return r.routers
	}
	sites, lines := map[uint32]bool{}, qu.ownLines(r)
	for _, d := range qu.directions() {
		list := r.senders(d)
		switch {
		case list != nil:
		case d == model.In && r.sites[d].near != nil && !r.centers:
			list = qu.ix.inlets
		default: // any site can have sent it, and every field site sends to a data center
			return qu.ix.countingRouters(nil)
		}
		for _, id := range list {
			sites[id] = true
		}
	}
	list := append(qu.ix.countingRouters(sites), lines...)
	slices.Sort(list)
	return slices.Compact(list)
}

// ownLines gives the routers of the lines that the near sites have to the Internet themselves: what they get comes in there too,
// and not only by a data center.
func (qu *question) ownLines(r covRows) []uint32 {
	if r.routers != nil || !slices.Contains(qu.directions(), model.In) || r.senders(model.In) != nil {
		return nil
	}
	found := map[uint32]bool{}
	for i := range qu.ix.s.Interfaces {
		x := &qu.ix.s.Interfaces[i]
		if at := qu.ix.routers[x.Router]; x.Role == model.RoleFirewall && at != nil && !at.Retired && slices.Contains(r.sites[model.In].near, at.Site) && !slices.Contains(qu.ix.inlets, at.Site) {
			found[x.Router] = true
		}
	}
	return sorted(found)
}

// lineGaps names what the near sites did not get counted while the router of a line of their own was silent.
func (qu *question) lineGaps(r covRows, p *period, silent []apitypes.Silence) (notes []string) {
	lines := qu.ownLines(r)
	for _, s := range silent {
		if id := numbersIn(s.Router.Id); slices.Contains(lines, id) && len(notes) < few {
			to := p.to
			if !s.To.IsZero() {
				to = s.To.UnixMilli()
			}
			notes = append(notes, fmt.Sprintf("What %s got from the Internet by %s %s is missing.", s.Site.Name, s.Router.Name, qu.between(max(s.From.UnixMilli(), p.from), to)))
		}
	}
	return notes
}

// onTime is the longest active timeout that model.Settled allows for: 60 seconds, which can show as a little more.
const onTime = minute * 3 / 2

// reach is how long before a gap a router began what it did not report: the active timeout, and the inactive one too, because a transfer
// that ends just before the first waits for the second. One that flo does not know, or that is shorter, counts as the guide sets it: 60
// and 15 seconds.
//
// A router that names the start of the whole flow in each record waits for the next full minute after the timeout.
func reach(t timeouts) int64 {
	if t.repeats {
		t.active = max(minute, t.active) + minute
	}
	return max(minute, t.active) + max(15_000, t.idle)
}

// timeouts are those of a router, in ms. 0: not known.
type timeouts struct {
	active, idle int64
	repeats      bool
}

// timeouts gives those of each of these routers.
func (q *Querier) timeouts(ctx context.Context, routers []uint32) (map[uint32]timeouts, error) {
	out := map[uint32]timeouts{}
	if len(routers) == 0 {
		return out, nil
	}
	for _, id := range routers {
		out[id] = timeouts{}
	}
	a := &args{}
	var id proto.ColUInt32
	var active, inactive proto.ColInt64
	var repeats proto.ColUInt8
	return out, q.ask(ctx, "SELECT router, toInt64(max(JSONExtractInt(state, 'active_ms'))) AS active, toInt64(max(JSONExtractInt(state, 'idle_ms'))) AS inactive, max(JSONExtractBool(state, 'repeats')) AS repeats FROM "+RouterStates+" WHERE live AND router IN "+a.ids(routers)+" GROUP BY router ORDER BY router",
		a, proto.Results{{Name: "router", Data: &id}, {Name: "active", Data: &active}, {Name: "inactive", Data: &inactive}, {Name: "repeats", Data: &repeats}}, func(n int) error {
			for i := range n {
				out[id.Row(i)] = timeouts{active.Row(i), inactive.Row(i), repeats.Row(i) == 1}
			}
			return nil
		})
}

// late notes the routers that report a long transfer so seldom that the end of the period still lacks a part of it.
func (g *gone) late(qu *question, p *period, now int64) []string {
	var names []string
	routers := slices.SortedFunc(maps.Keys(g.timeouts), func(a, b uint32) int {
		return cmp.Or(cmp.Compare(g.timeouts[b].active, g.timeouts[a].active), cmp.Compare(a, b))
	})
	for _, id := range routers {
		if now-p.to <= longest && g.timeouts[id].active > now-p.to+onTime {
			names = append(names, qu.ix.ref("router", id).Name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return []string{fmt.Sprintf("A long transfer shows up to %s late, because of the active timeout of %s. So the newest amounts are too low.", duration(g.timeouts[routers[0]].active/1000), format.Some(names, few))}
}

// gaps names the field sites whose own traffic is missing in part. What they sent to the near sites is missing too, and
// the rows of the near sites do not say so. A far site that is named has its rows in the share.
func (q *Querier) gaps(ctx context.Context, qu *question, r covRows, p *period) ([]string, error) {
	if r.routers != nil {
		return nil, nil
	}
	a := &args{}
	// A site that no router counts in all of the period has one row in the result. The others have one for each gap.
	islands := "SELECT site, share, site NOT IN (SELECT site FROM coverage_1m WHERE " + p.minutes(a) + " AND direction = 2 AND expected > 0) AS none, share = 0 AS zero, toInt64(toUnixTimestamp(time)) AS t, " +
		"if(none, 0, t - 60 * row_number() OVER (PARTITION BY site, none, zero ORDER BY time)) AS g FROM coverage_1m FINAL WHERE " + and(p.minutes(a), "direction = 2 AND share < 1", qu.gapSites(a, r))
	var site proto.ColUInt32
	var from, to proto.ColInt64
	var best proto.ColFloat64
	var none proto.ColUInt8
	var all proto.ColUInt64
	var notes, unmeasured []string
	gaps, silent := 0, 0
	err := q.ask(ctx, "SELECT site, toUInt8(none) AS none, min(t) AS a, max(t) + 60 AS z, toFloat64(max(share)) AS best, count() OVER (PARTITION BY none) AS all FROM ("+islands+
		") GROUP BY site, none, zero, g ORDER BY z - a DESC, site, a LIMIT "+itoa(few)+" BY none",
		a, proto.Results{{Name: "site", Data: &site}, {Name: "none", Data: &none}, {Name: "a", Data: &from}, {Name: "z", Data: &to}, {Name: "best", Data: &best}, {Name: "all", Data: &all}}, func(n int) error {
			for i := range n {
				code := qu.ix.ref("site", site.Row(i)).Name
				if none.Row(i) == 1 {
					unmeasured, silent = append(unmeasured, code), int(all.Row(i))
					continue
				}
				what := "is missing"
				if best.Row(i) > 0 {
					what = "is missing in part"
				}
				gaps = int(all.Row(i))
				notes = append(notes, fmt.Sprintf("What %s sent %s %s.", code, qu.between(max(from.Row(i)*1000, p.from), min(to.Row(i)*1000, p.to)), what))
			}
			return nil
		})
	switch more := gaps - few; {
	case more == 1:
		notes = append(notes, "There is 1 more gap like these.")
	case more > 1:
		notes = append(notes, fmt.Sprintf("There are %d more gaps like these.", more))
	}
	switch silent {
	case 0:
	case 1:
		notes = append(notes, "1 site sends, and no router of flo counts what it sends: "+unmeasured[0]+".")
	default:
		notes = append(notes, fmt.Sprintf("%d sites send, and no router of flo counts what they send: %s.", silent, format.SomeOf(unmeasured, silent)))
	}
	return notes, err
}

// gapSites holds the gaps to the sites whose traffic can be in the answer. "": all. For each field site it is the same text, so flo reads
// the gaps once for all of them.
func (qu *question) gapSites(a *args, r covRows) string {
	var sites []uint32
	fields := false // every site but the centers
	for _, d := range qu.directions() {
		switch near := r.sites[d].near; {
		case r.senders(d) != nil:
			sites = append(sites, r.senders(d)...)
		case d == model.In && near != nil:
			fields, sites = true, append(sites, near...)
		default:
			return ""
		}
	}
	slices.Sort(sites)
	sites = slices.Compact(sites)
	if !fields {
		return in("site", a.ids(sites))
	}
	sites = slices.DeleteFunc(sites, func(id uint32) bool { return !slices.Contains(qu.ix.inlets, id) })
	if len(sites) == 0 {
		return "site NOT IN " + a.ids(qu.ix.inlets)
	}
	return or("site NOT IN "+a.ids(qu.ix.inlets), in("site", a.ids(sites)))
}

// between writes two moments in the time zone of flo.
func (qu *question) between(from, to int64) string {
	a, z := time.UnixMilli(from).In(qu.zone), time.UnixMilli(to).In(qu.zone)
	end := "15:04"
	if a.Format(time.DateOnly) != z.Format(time.DateOnly) {
		end = "January 2, 15:04"
	}
	return "from " + a.Format("January 2, 15:04") + " to " + z.Format(end)
}

// RouterStates are the rows of router_state. live: the router still sends from that source. One that is set up anew can send from another source ID or
// to another collector, and nothing deletes the old row. A router that is silent as a whole keeps what flo knows of it.
const RouterStates = `(SELECT router, state, last + 3600 >= max(last) OVER (PARTITION BY router) AS live
	FROM (SELECT router, state, parseDateTimeBestEffortOrZero(JSONExtractString(state, 'last'), 'UTC') AS last FROM router_state FINAL))`
