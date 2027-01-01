package query

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// This file reads what the package insight/capacity works with: what each interface with a circuit carried, step by step, from
// its counters or from the flows.

// CapacityStep is what one interface carried in one direction for some time.
type CapacityStep struct {
	Interface uint32
	Direction model.Direction
	From      int64   // seconds since 1970
	Seconds   float64 // how much of the step is known. It is never 0
	Bytes     float64
	Packets   float64 // of the flows alone: nobody reads how many a counter has
}

// CapacitySeen says how well a router told about its traffic: the part of the period, and how many records it sent and lost.
type CapacitySeen struct{ Share, Lost, Records float64 }

// CapacityMinutes is the step of the flows, as long as that of the counters.
const CapacityMinutes = 5 * time.Minute

// Zone is the time zone of flo.
func (q *Querier) Zone() *time.Location { return q.o.Zone() }

// Now is the time of flo.
func (q *Querier) Now() time.Time { return q.o.Clock.Now() }

// CapacityPeriod turns a time range into whole steps. It never ends after the newest full step, and nothing is left of a period of which
// no step is over.
func (q *Querier) CapacityPeriod(t model.TimeRange, step time.Duration) (from, to time.Time, err error) {
	newest := model.Settled(q.o.Clock.Now())
	if from, to, err = model.Resolve(t, newest, q.o.Zone()); err != nil {
		return from, to, err
	}
	if !from.Before(newest) {
		return from.UTC(), from.UTC(), nil
	}
	from, to = from.Truncate(step), to.Add(step-1).Truncate(step)
	if last := newest.Truncate(step); to.After(last) {
		to = last
	}
	return from.UTC(), to.UTC(), nil
}

// CapacityInfo is the head of an answer about a period. The caller adds the coverage.
func (q *Querier) CapacityInfo(ctx context.Context, from, to time.Time) (model.Info, error) {
	k, err := q.horizon(ctx)
	if err != nil {
		return model.Info{}, problemOf(ctx, err)
	}
	i := q.info(q.current(), &period{from: from.UnixMilli(), to: to.UnixMilli()}, k)
	i.Resolution, i.Step = apitypes.InfoResolutionN5Minutes, int64(CapacityMinutes.Seconds())
	return i, nil
}

// placeFields name where a circuit is. The other parts of a selection say nothing about a line as a whole.
var placeFields = []string{"site", "region", "site_kind", "router", "interface", "role", "circuit", "carrier"}

// CapacityCircuits gives the circuits that a selection names, and in words the parts of it that say nothing about a circuit.
func (q *Querier) CapacityCircuits(ctx context.Context, v model.Viewer, selection []model.Term, search string) (list []model.Circuit, unused []string, err error) {
	qu, err := q.question(ctx, v, model.Question{View: apitypes.QueryViewCounted}, selection, search)
	if err != nil {
		return nil, nil, err
	}
	var places []term
	for _, t := range qu.terms {
		switch {
		case slices.Contains(placeFields, t.field) && (t.end == "" || t.end == "near"):
			places = append(places, t)
		default:
			part := cmp.Or(titles[t.field], spoken(t.field))
			if t.end != "" {
				part = atEnd(t.end, spoken(t.field))
			}
			if !slices.Contains(unused, part) {
				unused = append(unused, part)
			}
		}
	}
	for _, c := range qu.ix.s.Circuits {
		if !slices.ContainsFunc(places, func(t term) bool { return qu.standsAt(&c, t) == t.not }) {
			list = append(list, c)
		}
	}
	return list, unused, nil
}

// standsAt says whether a circuit is at the place that a term names.
func (qu *question) standsAt(c *model.Circuit, t term) bool {
	ix, line := qu.ix, qu.ix.interfaces[c.Interface]
	if line == nil {
		line = &model.Interface{} // nobody has said yet where the circuit ends
	}
	switch t.field {
	case "router":
		return slices.Contains(t.ids, line.Router)
	case "interface":
		return slices.Contains(t.ids, c.Interface)
	case "role":
		return slices.Contains(t.ids, uint32(line.Role))
	case "circuit":
		return slices.Contains(t.ids, c.ID)
	case "carrier":
		return slices.Contains(t.ids, ix.carrier(c.Carrier))
	}
	return qu.sitesNamed(t)[ix.siteOfRouter(line.Router)]
}

// lineReader prepares the SELECT about some interfaces.
func (q *Querier) lineReader(interfaces []uint32, from, to time.Time, t *table) *builder {
	qu := &question{ix: q.current(), view: apitypes.QueryViewInterface, zone: q.o.Zone(), chosen: &chosen{interfaces: map[uint32]bool{}, routers: map[uint32]bool{}}}
	for _, id := range interfaces {
		if x := qu.ix.interfaces[id]; x != nil {
			qu.chosen.interfaces[id], qu.chosen.routers[x.Router] = true, true
		}
	}
	return &builder{q: qu, a: &args{}, t: t, p: &period{from: from.UnixMilli(), to: to.UnixMilli()}}
}

// LongestReading is how much time one reading of the counters covers at most: the package discover gives up after three steps, and
// snmp.counters_every is 15 minutes at most.
const LongestReading = 45 * time.Minute

// CapacityCounters gives what the counters of some interfaces say, those of one interface together, and the earliest first. step 0
// gives each reading as it is, also one that began before the period and ends in it. A longer step adds up the readings that begin
// in it.
func (q *Querier) CapacityCounters(ctx context.Context, v model.Viewer, interfaces []uint32, from, to time.Time, step time.Duration, each func(CapacityStep)) error {
	if step == 0 {
		from = from.Add(-LongestReading)
	}
	b := q.lineReader(interfaces, from, to, &table{name: "interface_counter"})
	if len(b.q.chosen.routers) == 0 {
		return nil
	}
	cell := b.a.number(max(1, int64(step.Seconds())))
	sql := "SELECT " + b.line() + " AS id, intDiv(toInt64(toUnixTimestamp(time)), " + cell + ") * " + cell + " AS t, " +
		"toFloat64(sumIf(seconds, in_bytes IS NOT NULL)) AS si, toFloat64(ifNull(sum(in_bytes), 0)) AS bi, toFloat64(sumIf(seconds, out_bytes IS NOT NULL)) AS so, toFloat64(ifNull(sum(out_bytes), 0)) AS bo " +
		"FROM interface_counter FINAL WHERE time >= " + b.a.seconds(from.Unix()) + " AND time < " + b.a.seconds(to.Unix()) + " AND " + b.chosen() + " GROUP BY id, t ORDER BY id, t"
	var id proto.ColUInt32
	var at proto.ColInt64
	var seconds, bytes [2]proto.ColFloat64
	return q.gated(ctx, v, 0, func(ctx context.Context) error {
		return q.ask(ctx, sql, b.a, proto.Results{{Name: "id", Data: &id}, {Name: "t", Data: &at}, {Name: "si", Data: &seconds[0]}, {Name: "bi", Data: &bytes[0]}, {Name: "so", Data: &seconds[1]}, {Name: "bo", Data: &bytes[1]}}, func(rows int) error {
			for i := range rows {
				for side, d := range []model.Direction{model.In, model.Out} {
					if s := seconds[side].Row(i); s > 0 {
						each(CapacityStep{Interface: id.Row(i), Direction: d, From: at.Row(i), Seconds: s, Bytes: bytes[side].Row(i)})
					}
				}
			}
			return nil
		})
	})
}

// CapacityFlows gives what the flows say that some interfaces carried, those of one interface together, in steps of CapacityMinutes or
// of an hour. A step in which the router reported and sent no flow has 0 bytes, and one in which it was silent is not there. seen
// has the routers. Its shares are parts of the whole period, and the time before the summary was kept is missing in them.
func (q *Querier) CapacityFlows(ctx context.Context, v model.Viewer, interfaces []uint32, from, to time.Time, step time.Duration, each func(CapacityStep)) (seen map[uint32]CapacitySeen, since time.Time, err error) {
	t := lines[1]
	if step == time.Hour {
		t = lines[0]
	}
	b := q.lineReader(interfaces, from, to, t)
	if len(b.q.chosen.routers) == 0 {
		return nil, from, nil
	}
	err = q.gated(ctx, v, 0, func(ctx context.Context) error {
		k, err := q.horizon(ctx)
		if err != nil {
			return err
		}
		f := &filler{step: int64(step.Seconds()), from: max(from.Unix(), ceil(k.since[t.name]/1000, int64(step.Seconds()))), ix: b.q.ix, each: each}
		since = time.Unix(f.from, 0).UTC()
		f.cells = max(0, int((to.Unix()-f.from)/f.step))
		if seen, err = q.reported(ctx, sorted(b.q.chosen.routers), to.Sub(from), to, f); err != nil || f.cells == 0 {
			return err
		}
		return q.carried(ctx, b, to, f)
	})
	return seen, since, err
}

// ceil is the next whole step.
func ceil(n, step int64) int64 { return (n + step - 1) / step * step }

// filler puts what an interface carried beside what its router reported.
type filler struct {
	from, step int64
	cells      int
	known      map[uint32]*[3][]float32 // by router and direction: the seconds of each step that a rate is over
	ix         *index
	each       func(CapacityStep)

	id             uint32
	bytes, packets [3][]float64 // by direction, for the interface id
}

// next hands over the interface before, and begins another one. 0: there is no other.
func (f *filler) next(id uint32) {
	if x := f.ix.interfaces[f.id]; x != nil {
		for _, d := range []model.Direction{model.In, model.Out} {
			known := f.known[x.Router]
			if known == nil {
				break
			}
			for i, s := range known[d] {
				if s > 0 {
					f.each(CapacityStep{f.id, d, f.from + int64(i)*f.step, float64(s), f.bytes[d][i], f.packets[d][i]})
				}
			}
		}
	}
	f.id = id
	for d := range f.bytes {
		if f.bytes[d] == nil {
			f.bytes[d], f.packets[d] = make([]float64, f.cells), make([]float64, f.cells)
		}
		clear(f.bytes[d])
		clear(f.packets[d])
	}
}

// reported reads in which minutes each router reported, from where the summary begins. A minute that it sent nothing about is not a
// minute without traffic. The shares are parts of all of the period.
func (q *Querier) reported(ctx context.Context, routers []uint32, all time.Duration, to time.Time, f *filler) (map[uint32]CapacitySeen, error) {
	a := &args{}
	sql := "SELECT router, intDiv(t, " + a.number(f.step) + ") * " + a.number(f.step) + " AS c, toFloat32(60 * countIf(share > 0)) AS known, sum(share) AS shares, toFloat64(sumIf(l, up)) AS lost, toFloat64(sumIf(r, up)) AS got FROM (" +
		"SELECT router, toInt64(toUnixTimestamp(time)) AS t, " + routerShare + " AS share, max(reporting) AS up, sum(records) AS r, sum(lost_records) AS l FROM router_1m FINAL WHERE time >= " + a.seconds(f.from) + " AND time < " + a.seconds(to.Unix()) + " AND router IN " + a.ids(routers) +
		" GROUP BY router, time) GROUP BY router, c"
	var router proto.ColUInt32
	var at proto.ColInt64
	var known proto.ColFloat32
	var shares, lost, got proto.ColFloat64
	type sums struct{ share, lost, got float64 }
	sum := map[uint32]*sums{}
	f.known = map[uint32]*[3][]float32{}
	err := q.ask(ctx, sql, a, proto.Results{{Name: "router", Data: &router}, {Name: "c", Data: &at}, {Name: "known", Data: &known}, {Name: "shares", Data: &shares}, {Name: "lost", Data: &lost}, {Name: "got", Data: &got}}, func(rows int) error {
		for i := range rows {
			id := router.Row(i)
			if sum[id] == nil {
				sum[id], f.known[id] = &sums{}, &[3][]float32{model.In: make([]float32, f.cells), model.Out: make([]float32, f.cells)}
			}
			x := sum[id]
			x.share, x.lost, x.got = x.share+shares.Row(i), x.lost+lost.Row(i), x.got+got.Row(i)
			if cell := (at.Row(i) - f.from) / f.step; cell < int64(f.cells) {
				f.known[id][model.In][cell], f.known[id][model.Out][cell] = known.Row(i), known.Row(i)
			}
		}
		return nil
	})
	seen := map[uint32]CapacitySeen{}
	for id, x := range sum {
		seen[id] = CapacitySeen{Share: x.share / all.Minutes(), Lost: x.lost, Records: x.got}
	}
	if err != nil {
		return nil, err
	}
	return seen, q.longerSteps(ctx, to, f)
}

// longerSteps adds the minutes that have traffic and no coverage, as bare does for a question: a step has their bytes, so it has their
// time too. A step without any coverage stays not known. Minutes that the summary keeps no more are not added.
func (q *Querier) longerSteps(ctx context.Context, to time.Time, f *filler) error {
	partly := map[uint32]bool{}
	for router, known := range f.known {
		partly[router] = slices.ContainsFunc(known[model.In], func(s float32) bool { return s > 0 && int64(s) < f.step })
	}
	maps.DeleteFunc(partly, func(_ uint32, is bool) bool { return !is })
	if len(partly) == 0 {
		return nil
	}
	a := &args{}
	when := "time >= " + a.seconds(f.from) + " AND time < " + a.seconds(to.Unix()) + " AND router IN " + a.ids(sorted(partly))
	sql := "SELECT router, direction AS d, intDiv(toInt64(toUnixTimestamp(time)), " + a.number(f.step) + ") * " + a.number(f.step) + " AS c, toFloat32(60 * uniqExact(time)) AS long FROM interface_1m WHERE " + when +
		" AND bytes > 0 AND (router, time) NOT IN (SELECT router, time FROM router_1m FINAL WHERE " + when + " GROUP BY router, time HAVING " + routerShare + " > 0) GROUP BY router, d, c"
	var router proto.ColUInt32
	var direction proto.ColUInt8
	var at proto.ColInt64
	var long proto.ColFloat32
	return q.ask(ctx, sql, a, proto.Results{{Name: "router", Data: &router}, {Name: "d", Data: &direction}, {Name: "c", Data: &at}, {Name: "long", Data: &long}}, func(rows int) error {
		for i := range rows {
			known, cell := f.known[router.Row(i)][direction.Row(i)], (at.Row(i)-f.from)/f.step
			if cell < int64(len(known)) && known[cell] > 0 {
				known[cell] += long.Row(i)
			}
		}
		return nil
	})
}

// carried reads the summary, and gives each interface to f, also those without any flow.
func (q *Querier) carried(ctx context.Context, b *builder, to time.Time, f *filler) error {
	cell := b.a.number(f.step)
	sql := "SELECT " + b.line() + " AS id, direction AS d, intDiv(toInt64(toUnixTimestamp(time)), " + cell + ") * " + cell + " AS t, toFloat64(sum(bytes)) AS b, toFloat64(sum(packets)) AS p FROM " + b.t.name +
		" WHERE time >= " + b.a.seconds(f.from) + " AND time < " + b.a.seconds(to.Unix()) + " AND " + b.chosen() + " GROUP BY id, d, t ORDER BY id"
	var id proto.ColUInt32
	var direction proto.ColUInt8
	var at proto.ColInt64
	var bytes, packets proto.ColFloat64
	idle := map[uint32]bool{}
	for x := range b.q.chosen.interfaces {
		idle[x] = true
	}
	f.next(0)
	err := q.ask(ctx, sql, b.a, proto.Results{{Name: "id", Data: &id}, {Name: "d", Data: &direction}, {Name: "t", Data: &at}, {Name: "b", Data: &bytes}, {Name: "p", Data: &packets}}, func(rows int) error {
		for i := range rows {
			if id.Row(i) != f.id {
				f.next(id.Row(i))
				delete(idle, f.id)
			}
			d, cell := direction.Row(i), (at.Row(i)-f.from)/f.step
			f.bytes[d][cell], f.packets[d][cell] = bytes.Row(i), packets.Row(i)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, x := range sorted(idle) {
		f.next(x)
	}
	f.next(0)
	return nil
}

// CapacityGaps says in words for how long of a period no collector ran. all: for the whole of it.
func (q *Querier) CapacityGaps(ctx context.Context, v model.Viewer, from, to time.Time) (notes []string, all bool, err error) {
	err = q.gated(ctx, v, 0, func(ctx context.Context) error {
		ran, before, err := q.ran(ctx, &period{from: from.UnixMilli(), to: to.UnixMilli()})
		notes, all = seen{before: before, off: to.Unix() - from.Unix() - ran - before}.notes(), ran == 0
		return err
	})
	return notes, all, err
}

// CapacitySilences names the routers among some that were silent in a period, the longest silence first.
func (q *Querier) CapacitySilences(ctx context.Context, v model.Viewer, routers []uint32, from, to time.Time) (out []apitypes.Silence, err error) {
	if len(routers) == 0 {
		return nil, nil
	}
	err = q.gated(ctx, v, 0, func(ctx context.Context) error {
		qu := &question{ix: q.current(), view: apitypes.QueryViewInterface, zone: q.o.Zone()}
		gone, err := q.gone(ctx, qu, covRows{routers: routers}, &period{from: from.UnixMilli(), to: to.UnixMilli()}, model.Settled(q.o.Clock.Now()).UnixMilli())
		out = gone.silent
		return err
	})
	return out, err
}
