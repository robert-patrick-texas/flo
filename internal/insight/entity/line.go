package entity

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	// framing is what a counter adds to each packet and a flow does not hold: the header of Ethernet and its check sum (R-10,
	// RFC 3635).
	framing = 14 + 4
	// quarter is the step of the 95th percentile, as of a circuit: means over 15 minutes.
	quarter = 15 * time.Minute
	// finest is the step of the counters (model.InterfaceCounters).
	finest = 5 * time.Minute
)

// Interface puts the five figures of an interface side by side (R-19): the rate of its circuit, the speed of its port, what it
// counted, the part of that which the flows explain, and the 95th percentile. circuit is nil when it has none.
func (p *Pages) Interface(ctx context.Context, v model.Viewer, x apitypes.Interface, circuit *apitypes.Circuit, f model.Focus) (*apitypes.InterfacePage, error) {
	now := p.Questions.Interface(uint32(x.Id))
	if now == nil {
		return nil, apitypes.NotPossible("The settings in force do not have this interface yet.", "Try again in a minute.")
	}
	whole := model.Focus{Time: f.Time, Selection: []model.Term{{Field: "interface", Values: []string{strconv.FormatInt(x.Id, 10)}}}}
	var bits, packets *model.Answer
	series := func(m apitypes.Measure, to **model.Answer) func(context.Context) error {
		return func(ctx context.Context) (err error) {
			*to, err = p.Questions.Query(ctx, v, ask(whole, model.Query{Kind: apitypes.QueryKindSeries, Measure: m, Step: int64(finest / time.Second)}))
			return err
		}
	}
	if err := together(ctx, series(apitypes.MeasureBitsPerSecond, &bits), series(apitypes.MeasurePacketsPerSecond, &packets)); err != nil {
		return nil, err
	}
	i := bits.Info
	part := finest
	if step := time.Duration(i.Step) * time.Second; step >= quarter {
		part = quarter
	}
	counted, err := p.counters(ctx, v, now, i.From, i.To, part)
	if err != nil {
		return nil, err
	}
	g := gridOf(bits)
	out := &apitypes.InterfacePage{Interface: x, Start: bits.Start, Step: i.Step, Starts: bits.Starts, Info: i, Errors: counted.errors, Drops: counted.drops, FromCounters: counted.known(),
		FlowIn: framed(bits.Total.PointsIn, packets.Total.PointsIn), FlowOut: framed(bits.Total.PointsOut, packets.Total.PointsOut), CounterIn: []*float64{}, CounterOut: []*float64{}}
	out.P95Step = int64(quarter / time.Second)
	if !out.FromCounters {
		out.P95Step = max(out.P95Step, i.Step)
	}
	seen := g.seen(bits)
	figures := func(rate *int64, counter []reading, flows []*float64) (apitypes.FiveFigures, []*float64) {
		points, seconds := g.means(counter)
		all, covered := grid{i.From, i.To}.means(counter)
		if share := min(1, covered[0]/i.To.Sub(i.From).Seconds()); all[0] != nil && (out.CounterShare == nil || share < *out.CounterShare) {
			out.CounterShare = &share
		}
		explained := g.explained(only(points, func(n int) bool { return seconds[n] > g[n+1].Sub(g[n]).Seconds()-1 }), only(flows, seen))
		five := apitypes.FiveFigures{CircuitRate: rate, PortSpeed: x.Speed, Measured: all[0], Explained: explained}
		if len(counter) > 0 || !out.FromCounters { // else the page would call a figure of the flows measured
			five.P95 = percentile95(p95Means(counter, g, flows))
		}
		return five, points
	}
	rates := [2]*int64{}
	if circuit != nil {
		out.Circuit, rates = *circuit, [2]*int64{model.OrNil(circuit.RateIn), model.OrNil(circuit.RateOut)}
	}
	var in, sent []*float64
	out.In, in = figures(rates[0], counted.in, out.FlowIn)
	out.Out, sent = figures(rates[1], counted.out, out.FlowOut)
	if out.FromCounters {
		out.CounterIn, out.CounterOut = in, sent
	}
	out.Note = note(out)
	return out, nil
}

// framed adds the framing to what the flows hold. A step without data stays one.
func framed(bits, packets []*float64) []*float64 {
	out := make([]*float64, len(bits))
	for i, b := range bits {
		if b != nil && i < len(packets) && packets[i] != nil {
			out[i] = new(*b + *packets[i]*framing*8)
		}
	}
	return out
}

// grid has the start of each step of a chart, and the end of the last one. A day in which the clocks change is not 24 hours long.
// The first and the last step are as long as their part of the period.
type grid []time.Time

func gridOf(a *model.Answer) grid {
	step := time.Duration(a.Info.Step) * time.Second
	g := grid(slices.Clone(a.Starts))
	for i := len(g); i < int(a.Points); i++ {
		g = append(g, a.Start.Add(time.Duration(i)*step))
	}
	if len(g) > 0 {
		g[0] = model.Later(g[0], a.Info.From)
		g = append(g, model.Earlier(g[len(g)-1].Add(step), a.Info.To))
	}
	return g
}

// means gives the rate of the counters in each step, in bit/s, and for how many of its seconds they know it. nil: no reading
// touches the step.
func (g grid) means(list []reading) (rates []*float64, seconds []float64) {
	if len(g) == 0 {
		return []*float64{}, nil
	}
	bytes := make([]float64, len(g)-1)
	rates, seconds = make([]*float64, len(g)-1), make([]float64, len(g)-1)
	at := 0
	for _, r := range list { // in the order of time
		for at < len(bytes) && !r.from.Before(g[at+1]) {
			at++
		}
		for i := at; i < len(bytes) && r.to.After(g[i]); i++ {
			part := model.Earlier(r.to, g[i+1]).Sub(model.Later(r.from, g[i])).Seconds() / r.to.Sub(r.from).Seconds()
			if part > 0 {
				bytes[i], seconds[i] = bytes[i]+r.bytes*part, seconds[i]+r.seconds*part
			}
		}
	}
	for i := range rates {
		if seconds[i] > 0 {
			rates[i] = new(bytes[i] * 8 / seconds[i])
		}
	}
	return rates, seconds
}

// seen says of each step whether the flows of it are whole. The rate of a step is that of the time in which the router reported:
// where it was silent for a part, nobody knows what passed then.
func (g grid) seen(a *model.Answer) func(int) bool {
	return func(i int) bool {
		if i >= len(a.Covered) || a.Covered[i] == nil || *a.Covered[i] < enough {
			return false
		}
		return !slices.ContainsFunc(a.Info.Coverage.Silent, func(s apitypes.Silence) bool {
			return s.From.Before(g[i+1]) && (s.To.IsZero() || s.To.After(g[i]))
		})
	}
}

// only keeps the points of which something holds. The others are not known.
func only(points []*float64, holds func(int) bool) []*float64 {
	out := make([]*float64, len(points))
	for i, p := range points {
		if p != nil && holds(i) {
			out[i] = p
		}
	}
	return out
}

// explained is the part of what was counted that the flows hold, over the steps that have both. Both must be whole: a rate over a
// part of a step says nothing of the rest, and a line is busiest just when readings get lost.
func (g grid) explained(counted, flows []*float64) *float64 {
	all, part := 0.0, 0.0
	for i := range counted {
		if counted[i] != nil && i < len(flows) && flows[i] != nil {
			length := g[i+1].Sub(g[i]).Seconds()
			all, part = all+*counted[i]*length, part+*flows[i]*length
		}
	}
	if all == 0 {
		return nil
	}
	return new(part / all)
}

// p95Means are the means over 15 minutes that the 95th percentile is taken from: of the counters, or without any of the flows.
// Where the chart of the flows has longer steps, those are the means.
func p95Means(counter []reading, g grid, flows []*float64) []*float64 {
	if len(g) == 0 {
		return nil
	}
	first := g[0].Truncate(quarter)
	if len(counter) > 0 {
		means, _ := steps(first, g[len(g)-1]).means(counter)
		return means
	}
	if g[1].Sub(g[0]) >= quarter {
		return flows
	}
	var list []reading
	for i, f := range flows {
		if f != nil {
			length := g[i+1].Sub(g[i]).Seconds()
			list = append(list, reading{g[i], g[i+1], length, *f / 8 * length})
		}
	}
	means, _ := steps(first, g[len(g)-1]).means(list)
	return means
}

func steps(from, to time.Time) grid {
	g := grid{from}
	for at := from; at.Before(to); {
		at = at.Add(quarter)
		g = append(g, at)
	}
	return g
}

// percentile95 leaves out the steps that are not known. nil: none is.
func percentile95(points []*float64) *float64 {
	var have []float64
	for _, p := range points {
		if p != nil {
			have = append(have, *p)
		}
	}
	if len(have) == 0 {
		return nil
	}
	slices.Sort(have)
	return &have[max(0, int(math.Ceil(0.95*float64(len(have))))-1)]
}

// Between these shares the flows and the counters agree: the rest is traffic that is no IP, and what the router sends itself. A step
// of which flo saw less than enough is not compared.
const (
	enough  = 0.9
	tooMuch = 1.1
)

// note says in words what the gap between the flows and the counters means.
func note(p *apitypes.InterfacePage) string {
	if !p.FromCounters {
		return "flo has no counters of this interface in this period, so nobody knows how much of its traffic the flows explain. flo reads the counters of each interface with a circuit, from vakr or by SNMP."
	}
	covered := ""
	if s := p.CounterShare; s != nil && *s < 0.995 {
		covered = " The counters cover " + format.Percent(*s) + " of this period, and the mean and the 95th percentile are of that part."
	}
	var said, low, high []string
	for _, d := range []struct {
		way   string
		share *float64
	}{{"in", p.In.Explained}, {"out", p.Out.Explained}} {
		if d.share == nil {
			continue
		}
		said = append(said, format.Percent(*d.share)+" "+d.way)
		if *d.share < enough {
			low = append(low, d.way)
		} else if *d.share > tooMuch {
			high = append(high, d.way)
		}
	}
	if len(said) == 0 {
		return "No step of the chart has all of its counters and all of its flows, so nobody knows how much the flows explain." + covered
	}
	text := "Of what the interface counted, the flows explain " + strings.Join(said, " and ") + ", with framing added."
	switch {
	case len(high) > 0:
		return text + " More than all: look for a router that meters twice, or for a number that belongs to another interface." + covered
	case len(low) > 0:
		return text + fmt.Sprintf(" A part of what goes %s is not in the flows: traffic that is no IP, or that the router does not meter.", strings.Join(low, " and ")) + covered
	}
	return text + " The rest is usual: traffic that is no IP, and what the router sends itself." + covered
}

// sumOf adds up a counter that can be unknown. nil: it always is.
func sumOf(list ...*int64) *int64 {
	var out *int64
	for _, n := range list {
		if n != nil {
			out = new(*n + *cmp.Or(out, new(int64)))
		}
	}
	return out
}
