package query

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/insight/path"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// doubts is SQL for the steps in which a router may have seen more than flo has: router and c. It was silent for a part of the step.
// Or its active timeout is so long that a transfer of that time can still be missing. Or it is one of blind, which never report all
// that arrives.
func (q *Querier) doubts(a *args, routers, blind []uint32, p *period, c cells) string {
	these, count := " AND router IN "+a.ids(routers), "toUInt32("+a.number(c.count(p.to))+")"
	now := model.Settled(q.o.Clock.Now()).UnixMilli()
	silent := "SELECT router, toInt64(toUnixTimestamp(time)) AS t FROM router_1m FINAL WHERE " + p.minutes(a) + these + " GROUP BY router, time HAVING NOT max(reporting)"
	late := "SELECT router, toInt64(max(JSONExtractInt(state, 'active_ms'))) AS ms, greatest(intDiv(" + a.number(now) + " - ms, 1000), " + a.number(p.from/1000) + ") AS t FROM " + RouterStates + " WHERE live" + these +
		" GROUP BY router HAVING ms > " + a.number(onTime) + " AND t < " + a.number(p.to/1000)
	return "SELECT DISTINCT router, c FROM (SELECT router, " + c.number(a, "t") + " AS c FROM (" + silent + ")" +
		" UNION ALL SELECT router, arrayJoin(range(" + c.number(a, "t") + ", " + count + ")) AS c FROM (" + late + ")" +
		" UNION ALL SELECT arrayJoin(" + a.ids(blind) + ") AS router, arrayJoin(range(" + count + ")) AS c)"
}

// part cuts the period into steps of time.
func (t *trail) part() {
	if t.whole = t.p.filled(); t.p.from >= t.p.to {
		return
	}
	t.cells = cut(t.whole, 0, 0, maxSteps, t.qu.zone)
	for d := range t.steps {
		for range t.cells.count(t.whole.to) {
			t.steps[d] = append(t.steps[d], path.Step{Seen: map[uint32]path.Seen{}})
		}
	}
}

// doubt reads how complete the answer is, and in which steps of time a router may have seen more than it said.
func (t *trail) doubt(ctx context.Context) error {
	routers, blind, err := t.cover(ctx)
	if err != nil || t.cells.step == 0 || len(t.ways[model.In].Hops)+len(t.ways[model.Out].Hops) == 0 {
		return err
	}
	a := &args{}
	var cell, router proto.ColUInt32
	return t.q.ask(ctx, t.q.doubts(a, routers, blind, t.whole, t.cells), a, proto.Results{{Name: "router", Data: &router}, {Name: "c", Data: &cell}}, func(count int) error {
		for i := range count {
			for _, list := range t.steps {
				if at := int(cell.Row(i)); at < len(list) {
					list[at].Silent = append(list[at].Silent, router.Row(i))
				}
			}
		}
		return nil
	})
}

// walk reads what each router saw in each step of time.
func (t *trail) walk(ctx context.Context) error {
	if t.cells.step == 0 {
		return nil
	}
	a := &args{}
	var way proto.ColUInt8
	var cell, router proto.ColUInt32
	from := t.qu.passed(a, t.whole, shape{cells: t.cells, more: []string{"greatest(from_ms, c_lo) AS s", "least(to_ms, c_hi) AS e", "cityHash64(src_addr, dst_addr, src_port, dst_port, protocol) AS talk"}}, t.place)
	var bytes proto.ColUInt64
	var first, last proto.ColInt64
	talks := new(proto.ColUInt64).Array()
	return t.q.ask(ctx, "SELECT d, c, router, sum(b) AS bytes_all, min(s) AS begun, max(e) AS ended, groupUniqArray("+itoa(path.Enough)+")(talk) AS talks FROM "+from+" AND b > 0 GROUP BY d, c, router", a, proto.Results{{Name: "d", Data: &way}, {Name: "c", Data: &cell}, {Name: "router", Data: &router},
		{Name: "bytes_all", Data: &bytes}, {Name: "begun", Data: &first}, {Name: "ended", Data: &last}, {Name: "talks", Data: talks}}, func(count int) error {
		for i := range count {
			if list, at := t.steps[way.Row(i)], int(cell.Row(i)); at < len(list) {
				list[at].Seen[router.Row(i)] = path.Seen{Bytes: bytes.Row(i), First: first.Row(i), Last: last.Row(i), Talks: talks.Row(i)}
			}
		}
		return nil
	})
}

// changes names the moments when a route changed.
func (t *trail) changes() []apitypes.PathChange {
	out := []apitypes.PathChange{}
	for d, word := range map[model.Direction]apitypes.PathChangeDirection{model.In: apitypes.PathChangeDirectionIn, model.Out: apitypes.PathChangeDirectionOut} {
		for _, x := range path.Changes(t.steps[d]) {
			out = append(out, apitypes.PathChange{At: time.UnixMilli(x.At).UTC(), Direction: word, From: t.inPlace(x.From, d), To: t.inPlace(x.To, d)})
		}
	}
	slices.SortFunc(out, func(a, b apitypes.PathChange) int {
		return cmp.Or(a.At.Compare(b.At), -cmp.Compare(a.Direction, b.Direction))
	})
	if over := len(out) - maxChanges; over > 0 {
		t.p.cov.note("The routes changed " + itoa(len(out)) + " times. The list has the last " + itoa(maxChanges) + ".")
		out = out[over:]
	}
	return out
}

// inPlace names routers in the order of the way.
func (t *trail) inPlace(routers []uint32, d model.Direction) []apitypes.Ref {
	place := func(id uint32) int {
		at := slices.IndexFunc(t.ways[d].Hops, func(h path.Hop) bool { return h.Router == id })
		if at < 0 {
			return path.MaxHops
		}
		return at
	}
	return t.qu.ix.routersBy(place, routers)
}

// routersAt names routers, as many as a way shows.
// routersBy puts them in the order of their places.
func (ix *index) routersBy(place func(id uint32) int, ids []uint32) []apitypes.Ref {
	ids = slices.Clone(ids)
	slices.SortStableFunc(ids, func(a, b uint32) int { return cmp.Compare(place(a), place(b)) })
	return ix.routersAt(ids)
}

func (ix *index) routersAt(ids []uint32) []apitypes.Ref {
	out := []apitypes.Ref{}
	for _, id := range ids[:min(len(ids), path.MaxHops)] {
		out = append(out, ix.ref("router", id))
	}
	return out
}
