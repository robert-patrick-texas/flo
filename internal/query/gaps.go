package query

import (
	"context"
	"fmt"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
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
	rows := "SELECT router, toInt64(toUnixTimestamp(time)) AS t, max(reporting) AS up, sum(records) AS r, sum(lost_records) AS l FROM router_1m FINAL WHERE time >= " + a.seconds(p.from/60000*60) +
		" AND time < " + a.seconds((p.to+999)/1000) + " AND router IN " + a.ids(routers) + " GROUP BY router, time"
	var lost, got proto.ColUInt64
	share := 0.0
	err := q.ask(ctx, "SELECT sum(l) AS lost, sum(r) AS got FROM ("+rows+") WHERE up", a, proto.Results{{Name: "lost", Data: &lost}, {Name: "got", Data: &got}}, func(int) error {
		if all := lost.Row(0) + got.Row(0); all > 0 {
			share = float64(lost.Row(0)) / float64(all)
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	var id proto.ColUInt32
	var from, to proto.ColInt64
	var out []apitypes.Silence
	err = q.ask(ctx, "SELECT router, min(t) AS a, max(t) + 60 AS z FROM (SELECT router, t, t - 60 * row_number() OVER (PARTITION BY router ORDER BY t) AS g FROM ("+rows+
		") WHERE NOT up) GROUP BY router, g ORDER BY z - a DESC, router, a LIMIT "+itoa(maxSilent), a, proto.Results{{Name: "router", Data: &id}, {Name: "a", Data: &from}, {Name: "z", Data: &to}}, func(n int) error {
		for i := range n {
			s := apitypes.Silence{Router: qu.ix.ref("router", id.Row(i)), Site: qu.ix.ref("site", qu.ix.siteOfRouter(id.Row(i))), From: time.UnixMilli(max(from.Row(i)*1000, p.from)).UTC()}
			if end := to.Row(i) * 1000; end < now {
				s.To = time.UnixMilli(min(end, p.to)).UTC()
			}
			out = append(out, s)
		}
		return nil
	})
	return out, share, err
}

// countedBy gives the routers that the rows of coverage stand for.
func (qu *question) countedBy(r covRows) []uint32 {
	if r.routers != nil {
		return r.routers
	}
	if r.near == nil && r.far == nil {
		return qu.ix.countingRouters(nil)
	}
	sites := map[uint32]bool{}
	add := func(list []uint32) {
		for _, id := range list {
			sites[id] = true
		}
	}
	for _, d := range qu.directions() {
		switch {
		case d == model.Out && r.near == nil, d == model.In && r.far == nil && r.near == nil:
			return qu.ix.countingRouters(nil)
		case d == model.Out:
			add(r.near)
		case r.far != nil:
			add(r.far)
		default:
			add(qu.ix.centers)
			if r.centers {
				return qu.ix.countingRouters(nil) // every field site sends to a data center
			}
		}
	}
	return qu.ix.countingRouters(sites)
}

// gaps names the field sites whose own traffic is missing in part. What they sent to the near sites is missing too, and
// the rows of the near sites do not say so. A far site that is named has its rows in the share.
func (q *Querier) gaps(ctx context.Context, qu *question, r covRows, p *period) ([]string, error) {
	if r.routers != nil {
		return nil, nil
	}
	a := &args{}
	where := "time >= " + a.seconds(p.from/60000*60) + " AND time < " + a.seconds((p.to+999)/1000) + " AND direction = 2 AND share < 1"
	switch {
	case qu.dir == model.Out && r.near != nil:
		where += " AND " + in("site", a.ids(r.near))
	case qu.dir != model.Out && r.far != nil:
		where += " AND " + in("site", a.ids(append(r.far, r.near...)))
	case r.near != nil:
		where += " AND (site NOT IN " + a.ids(qu.ix.centers) + " OR " + in("site", a.ids(r.near)) + ")"
	}
	var site proto.ColUInt32
	var from, to proto.ColInt64
	var worst proto.ColFloat64
	var none proto.ColUInt8
	var notes, unmeasured []string
	more := 0
	err := q.ask(ctx, "SELECT site, none, min(t) AS a, max(t) + 60 AS z, toFloat64(max(share)) AS best FROM (SELECT site, share, toUInt8(expected = 0) AS none, toInt64(toUnixTimestamp(time)) AS t, "+
		"t - 60 * row_number() OVER (PARTITION BY site, expected = 0, share = 0 ORDER BY time) AS g, share = 0 AS zero FROM coverage_1m FINAL WHERE "+where+") GROUP BY site, none, zero, g ORDER BY z - a DESC, site, a LIMIT 1000",
		a, proto.Results{{Name: "site", Data: &site}, {Name: "none", Data: &none}, {Name: "a", Data: &from}, {Name: "z", Data: &to}, {Name: "best", Data: &worst}}, func(n int) error {
			for i := range n {
				code := qu.ix.ref("site", site.Row(i)).Name
				if none.Row(i) == 1 {
					unmeasured = appendNew(unmeasured, code)
					continue
				}
				if len(notes) == 3 {
					more++
					continue
				}
				what := "is missing"
				if worst.Row(i) > 0 {
					what = "is missing in part"
				}
				notes = append(notes, fmt.Sprintf("What %s sent %s %s.", code, qu.between(max(from.Row(i)*1000, p.from), min(to.Row(i)*1000, p.to)), what))
			}
			return nil
		})
	if more > 0 {
		notes = append(notes, fmt.Sprintf("There are %d more gaps like these.", more))
	}
	switch len(unmeasured) {
	case 0:
	case 1:
		notes = append(notes, "1 site sends, and no router of flo counts what it sends: "+unmeasured[0]+".")
	default:
		notes = append(notes, fmt.Sprintf("%d sites send, and no router of flo counts what they send: %s.", len(unmeasured), some(unmeasured)))
	}
	return notes, err
}

func appendNew(list []string, s string) []string {
	for _, x := range list {
		if x == s {
			return list
		}
	}
	return append(list, s)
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
