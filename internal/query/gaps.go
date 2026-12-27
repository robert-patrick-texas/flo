package query

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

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
	lost, err := remembered[struct{ Lost, Got uint64 }](ctx, q, r.version, "SELECT sum(l) AS Lost, sum(r) AS Got FROM ("+rows+") WHERE up", a)
	if err != nil {
		return nil, 0, err
	}
	share := 0.0
	for _, x := range lost {
		if all := x.Lost + x.Got; all > 0 {
			share = float64(x.Lost) / float64(all)
		}
	}
	list, err := remembered[struct {
		Router uint32
		A, Z   int64
	}](ctx, q, r.version, "SELECT router AS Router, min(t) AS A, max(t) + 60 AS Z FROM (SELECT router, t, t - 60 * row_number() OVER (PARTITION BY router ORDER BY t) AS g FROM ("+rows+
		") WHERE NOT up) GROUP BY router, g ORDER BY Z - A DESC, router, A LIMIT "+itoa(maxSilent), a)
	if err != nil {
		return nil, 0, err
	}
	var out []apitypes.Silence
	before := map[uint32]int{} // the routers that were silent as the period began: their place in out
	for _, x := range list {
		s := apitypes.Silence{Router: qu.ix.ref("router", x.Router), Site: qu.ix.ref("site", qu.ix.siteOfRouter(x.Router)), From: time.UnixMilli(x.A * 1000).UTC()}
		if x.A*1000 <= p.from {
			before[x.Router] = len(out)
		}
		if end := x.Z * 1000; end < now {
			s.To = time.UnixMilli(min(end, p.to)).UTC()
		}
		out = append(out, s)
	}
	if len(before) == 0 {
		return out, share, nil
	}
	return out, share, q.sinceWhen(ctx, r.version, p, before, out)
}

// farthest is how long before a period flo looks for the beginning of a silence.
const farthest = 31 * day

// sinceWhen sets the true beginning of each silence that began before the period.
func (q *Querier) sinceWhen(ctx context.Context, v version, p *period, place map[uint32]int, out []apitypes.Silence) error {
	a := &args{}
	rows := "SELECT router, toInt64(toUnixTimestamp(time)) AS t, max(reporting) AS up FROM router_1m FINAL WHERE time >= " + a.seconds((p.from-farthest)/1000) + " AND time < " + a.seconds(p.from/1000) + " AND router IN " + a.ids(slices.Sorted(maps.Keys(place))) + " GROUP BY router, time"
	list, err := remembered[struct {
		Router uint32
		Since  int64
	}](ctx, q, v, "SELECT router AS Router, if(max(up), maxIf(t, up) + 60, min(t)) AS Since FROM ("+rows+") GROUP BY router", a)
	for _, x := range list {
		s := &out[place[x.Router]]
		s.From = time.UnixMilli(min(x.Since*1000, s.From.UnixMilli())).UTC()
	}
	return err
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
	list, err := remembered[struct {
		Router uint32
		Ms     int64
	}](ctx, q, r.version, "SELECT router AS Router, toInt64(max(JSONExtractInt(state, 'active_ms'))) AS Ms FROM router_state FINAL WHERE router IN "+a.ids(routers)+" GROUP BY router HAVING Ms > "+a.number(now-p.to+onTime)+" ORDER BY Ms DESC, router", a)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	var names []string
	for _, x := range list {
		names = append(names, qu.ix.ref("router", x.Router).Name)
	}
	return []string{fmt.Sprintf("A long transfer shows up to %s late, because of the active timeout of %s. So the newest amounts are too low.", duration(list[0].Ms/1000), format.Some(names, few))}, nil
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
	list, err := remembered[struct {
		Site uint32
		None uint8
		A, Z int64
		Best float64
		All  uint64
	}](ctx, q, r.version, "SELECT site AS Site, toUInt8(none) AS None, min(t) AS A, max(t) + 60 AS Z, toFloat64(max(share)) AS Best, count() OVER (PARTITION BY none) AS All FROM ("+islands+
		") GROUP BY site, none, zero, g ORDER BY Z - A DESC, site, A LIMIT "+itoa(few)+" BY none", a)
	if err != nil {
		return nil, err
	}
	var notes, unmeasured []string
	gaps, silent := 0, 0
	for _, x := range list {
		code := qu.ix.ref("site", x.Site).Name
		if x.None == 1 {
			unmeasured, silent = append(unmeasured, code), int(x.All)
			continue
		}
		what := "is missing"
		if x.Best > 0 {
			what = "is missing in part"
		}
		gaps = int(x.All)
		notes = append(notes, fmt.Sprintf("What %s sent %s %s.", code, qu.between(max(x.A*1000, p.from), min(x.Z*1000, p.to)), what))
	}
	if gaps > few {
		notes = append(notes, fmt.Sprintf("There are %d more gaps like these.", gaps-few))
	}
	switch silent {
	case 0:
	case 1:
		notes = append(notes, "1 site sends, and no router of flo counts what it sends: "+unmeasured[0]+".")
	default:
		notes = append(notes, fmt.Sprintf("%d sites send, and no router of flo counts what they send: %s.", silent, format.SomeOf(unmeasured, silent)))
	}
	return notes, nil
}

// gapSites holds the gaps to the sites whose traffic can be in the answer. "": all.
func (qu *question) gapSites(a *args, r covRows) string {
	var any []string
	for _, d := range qu.directions() {
		switch near := r.sites[d].near; {
		case r.senders(d) != nil:
			any = append(any, in("site", a.ids(r.senders(d))))
		case d == model.In && near != nil:
			any = append(any, "site NOT IN "+a.ids(qu.ix.centers), in("site", a.ids(near)))
		default:
			return ""
		}
	}
	return or(any...)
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
