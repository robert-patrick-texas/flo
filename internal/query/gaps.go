package query

import (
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

// silent lists the times in which a router whose traffic belongs in the answer sent nothing, and the share of records
// that were lost on the way from the others.
func (q *Querier) silent(ctx context.Context, qu *question, r covRows, p *period, now int64) ([]apitypes.Silence, float64, error) {
	routers := qu.countedBy(r)
	if len(routers) == 0 {
		return nil, 0, nil
	}
	a := &args{}
	rows := "SELECT router, toInt64(toUnixTimestamp(time)) AS t, max(reporting) AS up, sum(records) AS r, sum(lost_records) AS l FROM router_1m FINAL WHERE " + p.minutes(a) + " AND router IN " + a.ids(routers) + " GROUP BY router, time"
	// a and z are the first and the last minute of each silence of a router. One without any has a row too: the sums are in every row.
	each := "SELECT router, sumIf(l, up) AS lost, sumIf(r, up) AS got, arraySort(groupArrayIf(t, NOT up)) AS s, arrayFilter((x, i) -> i = 1 OR s[i - 1] != x - 60, s, arrayEnumerate(s)) AS a, " +
		"arrayFilter((x, i) -> i = length(s) OR s[i + 1] != x + 60, s, arrayEnumerate(s)) AS z FROM (" + rows + ") GROUP BY router"
	var id proto.ColUInt32
	var from, to proto.ColInt64
	var lost, got proto.ColUInt64
	share := 0.0
	var out []apitypes.Silence
	before := map[uint32]int{} // the routers that were silent as the period began: their place in out
	err := q.ask(ctx, "SELECT router, run.1 AS a, run.2 + 60 AS z, lost_all, got_all FROM (SELECT router, arrayZip(a, z) AS runs, sum(lost) OVER () AS lost_all, sum(got) OVER () AS got_all FROM ("+each+
		")) LEFT ARRAY JOIN runs AS run ORDER BY a > 0 DESC, z - a DESC, router, a LIMIT "+itoa(maxSilent), a, proto.Results{{Name: "router", Data: &id}, {Name: "a", Data: &from}, {Name: "z", Data: &to}, {Name: "lost_all", Data: &lost}, {Name: "got_all", Data: &got}}, func(n int) error {
		if all := lost.Row(0) + got.Row(0); all > 0 {
			share = float64(lost.Row(0)) / float64(all)
		}
		for i := range n {
			if from.Row(i) == 0 {
				continue
			}
			s := apitypes.Silence{Router: qu.ix.ref("router", id.Row(i)), Site: qu.ix.ref("site", qu.ix.siteOfRouter(id.Row(i))), From: time.UnixMilli(from.Row(i) * 1000).UTC()}
			if from.Row(i)*1000 <= p.from {
				before[id.Row(i)] = len(out)
			}
			if end := to.Row(i) * 1000; end < now {
				s.To = time.UnixMilli(min(end, p.to)).UTC()
			}
			out = append(out, s)
		}
		return nil
	})
	if err != nil || len(before) == 0 {
		return out, share, err
	}
	return out, share, q.sinceWhen(ctx, p, before, out)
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
			list = qu.ix.centers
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
		if at := qu.ix.routers[x.Router]; x.Role == model.RoleFirewall && at != nil && !at.Retired && slices.Contains(r.sites[model.In].near, at.Site) && !slices.Contains(qu.ix.centers, at.Site) {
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

// late notes the routers that report a long transfer so seldom that the end of the period still lacks a part of it.
func (q *Querier) late(ctx context.Context, qu *question, r covRows, p *period, now int64) ([]string, error) {
	routers := qu.countedBy(r)
	if len(routers) == 0 || now-p.to > longest {
		return nil, nil
	}
	a := &args{}
	var id proto.ColUInt32
	var ms proto.ColInt64
	var names, notes []string
	err := q.ask(ctx, "SELECT router, toInt64(max(JSONExtractInt(state, 'active_ms'))) AS ms FROM router_state FINAL WHERE router IN "+a.ids(routers)+" GROUP BY router HAVING ms > "+a.number(now-p.to+onTime)+" ORDER BY ms DESC, router",
		a, proto.Results{{Name: "router", Data: &id}, {Name: "ms", Data: &ms}}, func(n int) error {
			for i := range n {
				names = append(names, qu.ix.ref("router", id.Row(i)).Name)
			}
			if notes == nil {
				notes = []string{fmt.Sprintf("A long transfer shows up to %s late, because of the active timeout of ", duration(ms.Row(0)/1000))}
			}
			return nil
		})
	if len(notes) > 0 {
		notes[0] += format.Some(names, few) + ". So the newest amounts are too low."
	}
	return notes, err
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
	sites = slices.DeleteFunc(sites, func(id uint32) bool { return !slices.Contains(qu.ix.centers, id) })
	if len(sites) == 0 {
		return "site NOT IN " + a.ids(qu.ix.centers)
	}
	return or("site NOT IN "+a.ids(qu.ix.centers), in("site", a.ids(sites)))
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
