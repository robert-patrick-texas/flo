package tunnels

import (
	"context"
	"slices"
	"sync/atomic"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/tunnels"
)

// period is what both sides are asked for: whole steps of the table with the outside.
type period struct {
	from, to time.Time
	table    string        // tunnel_5m or tunnel_1h
	of       time.Duration // its step
}

func (p period) seconds() float64 { return p.to.Sub(p.from).Seconds() }

const (
	short     = 5 * time.Minute
	longFrom  = 3 * 24 * time.Hour // a longer period is read by the hour, as in every other question
	mostSteps = 600                // points of one line
	fewSteps  = 288                // steps in which flo looks for the moment of a change: 5 minutes for a day
)

var niceSteps = []time.Duration{short, 15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour}

// stepFor gives the smallest nice step that cuts a period into so many pieces at most.
func (p period) stepFor(most int) time.Duration {
	for _, s := range niceSteps {
		if s >= p.of && p.to.Sub(p.from) < time.Duration(most)*s {
			return s
		}
	}
	return niceSteps[len(niceSteps)-1]
}

func (r *report) head(ctx context.Context) (err error) {
	r.info, err = r.Questions.CapacityInfo(ctx, r.period.from, r.period.to)
	if r.period.of == time.Hour {
		r.info.Resolution = apitypes.InfoResolutionHour
	}
	r.info.Step = int64(r.period.of.Seconds())
	r.info.Coverage = apitypes.Coverage{Status: apitypes.CoverageStatusNone, Silent: []apitypes.Silence{}, Notes: []string{}} // until a question about the inside says more
	return err
}

// insideOf is what came out of a connection and went into it.
type insideOf struct {
	ways
	known     bool
	why       string // when it is not known
	coverage  apitypes.Coverage
	addresses *int64
	points    apitypes.WaysOverTime
}

// traffic is what one tunnel, or all of a connection, carried outside.
type traffic struct {
	ways
	wraps map[tunnels.Wrap]amount
}

// tooLong is why flo does not know an inside whose question did not end in time.
const tooLong = "That took too long."

// read asks for everything, mostAtOnce questions side by side, and each one waits in line like that of any page. Those about all connections come first. Up to
// three more for each connection follow, and they have three quarters of the time: where it ends, the connections that are left are not measured, and the page stands.
func (r *report) read(ctx context.Context) error {
	r.inside, r.outside = make([]insideOf, len(r.list)), map[uint32]*traffic{}
	if len(r.list) == 0 || !r.period.from.Before(r.period.to) {
		return nil
	}
	work := []func(context.Context) error{r.readSites, r.readRouters}
	if !r.counting {
		work = append(work, r.readOutside, r.readEnds, r.readSteps, r.readElsewhere)
	}
	own := r.ownTime
	if end, ok := ctx.Deadline(); ok && own == 0 {
		own = time.Until(end) * 3 / 4
	}
	until := time.Now().Add(own)
	for _, ask := range r.ownQuestions() {
		work = append(work, func(ctx context.Context) error {
			mine, end := context.WithDeadline(ctx, until)
			defer end()
			if mine.Err() == nil {
				if err := ask(mine); mine.Err() == nil {
					return err
				}
			}
			return ctx.Err() // nil: only the time of these questions is over
		})
	}
	var next atomic.Int64
	inTurn := func(ctx context.Context) error {
		for i := next.Add(1) - 1; i < int64(len(work)); i = next.Add(1) - 1 {
			if err := work[i](ctx); err != nil {
				return err
			}
		}
		return nil
	}
	return query.Together(ctx, slices.Repeat([]func(context.Context) error{inTurn}, mostAtOnce)...)
}

// numbers are all tunnels of the answer. alone leaves out those that have none beside them.
func (r *report) numbers(alone bool) (out []uint32) {
	for _, c := range r.list {
		if alone || len(c.Tunnels) > 1 {
			for _, t := range c.Tunnels {
				out = append(out, t.ID)
			}
		}
	}
	return out
}

func (r *report) during(a *query.Args) string {
	return "time >= " + a.Moment(r.period.from) + " AND time < " + a.Moment(r.period.to)
}

func (r *report) readOutside(ctx context.Context) error {
	type row struct {
		Tunnel         uint32
		Direction      uint8
		Wrap           uint8
		Bytes, Packets float64
	}
	a := new(query.Args)
	rows, err := query.Rows[row](ctx, r.Questions, r.v, "SELECT tunnel, direction, wrap, toFloat64(sum(bytes)) AS bytes, toFloat64(sum(packets)) AS packets FROM "+r.period.table+" WHERE tunnel IN "+a.Numbers(r.numbers(true))+" AND "+r.during(a)+
		" GROUP BY tunnel, direction, wrap", a)
	for _, x := range rows {
		t := r.outside[x.Tunnel]
		if t == nil {
			t = &traffic{wraps: map[tunnels.Wrap]amount{}}
			r.outside[x.Tunnel] = t
		}
		one := amount{x.Bytes, x.Packets}
		t.ways[x.Direction] = t.ways[x.Direction].plus(one)
		t.wraps[tunnels.Wrap(x.Wrap)] = t.wraps[tunnels.Wrap(x.Wrap)].plus(one)
	}
	return err
}

// readEnds finds the first step in which each tunnel ever carried a packet, and the last one before the end of the period.
func (r *report) readEnds(ctx context.Context) error {
	type row struct {
		Tunnel    uint32
		Began, At int64
	}
	a := new(query.Args)
	ids, end := a.Numbers(r.numbers(true)), a.Moment(r.period.to)
	of := func(table string) string {
		return "SELECT tunnel, toInt64(toUnixTimestamp(min(time))) AS began, toInt64(toUnixTimestamp(maxIf(time, time < " + end + "))) AS at FROM " + table + " WHERE tunnel IN " + ids + " GROUP BY tunnel"
	}
	rows, err := query.Rows[row](ctx, r.Questions, r.v, "SELECT tunnel, min(began) AS began, max(at) AS at FROM ("+of("tunnel_5m")+" UNION ALL "+of("tunnel_1h")+") GROUP BY tunnel", a)
	r.first, r.last = make(map[uint32]time.Time, len(rows)), make(map[uint32]time.Time, len(rows))
	for _, x := range rows {
		r.first[x.Tunnel] = time.Unix(x.Began, 0).UTC()
		if x.At > 0 {
			r.last[x.Tunnel] = time.Unix(x.At, 0).UTC()
		}
	}
	return err
}

// stepOf is what a tunnel carried in one step, by direction.
type stepOf struct {
	at    time.Time
	bytes [3]float64
}

// readSteps reads the tunnels over time that have others beside them, to find the moment of a change. A step is never longer than the newest hour, by which
// flo judges what happens now.
func (r *report) readSteps(ctx context.Context) (err error) {
	r.steps, err = r.stepsOf(ctx, r.numbers(false), min(r.period.stepFor(fewSteps), newest))
	return err
}

func (r *report) stepsOf(ctx context.Context, ids []uint32, step time.Duration) (map[uint32][]stepOf, error) {
	out := map[uint32][]stepOf{}
	if len(ids) == 0 {
		return out, nil
	}
	type row struct {
		Tunnel uint32
		At     int64
		I, O   float64
	}
	a := new(query.Args)
	from, seconds := a.Number(r.period.from.Unix()), a.Number(int64(step.Seconds()))
	rows, err := query.Rows[row](ctx, r.Questions, r.v, "SELECT tunnel, "+from+" + intDiv(toInt64(toUnixTimestamp(time)) - "+from+", "+seconds+") * "+seconds+" AS at, toFloat64(sumIf(bytes, direction = 1)) AS i, toFloat64(sumIf(bytes, direction = 2)) AS o FROM "+
		r.period.table+" WHERE tunnel IN "+a.Numbers(ids)+" AND "+r.during(a)+" GROUP BY tunnel, at ORDER BY tunnel, at", a)
	for _, x := range rows {
		out[x.Tunnel] = append(out[x.Tunnel], stepOf{time.Unix(x.At, 0).UTC(), [3]float64{model.In: x.I, model.Out: x.O}})
	}
	return out, err
}

// readPoints reads the connection that the question names over time. The inside says where its points begin, and the outside of each tunnel follows.
func (r *report) readPoints(ctx context.Context, x *insideOf, term model.Term, ours bool) error {
	a, err := r.Questions.Query(ctx, r.v, model.Query{View: apitypes.QueryViewCounted, Kind: apitypes.QueryKindSeries, Measure: apitypes.MeasureBitsPerSecond, Step: int64(r.period.stepFor(mostSteps).Seconds()), Time: r.when(), Selection: []model.Term{term}})
	if query.Unavailable(ctx, err) != "" {
		return nil
	}
	if err != nil {
		return err
	}
	if !r.counting { // first, because without it each tunnel would have points of 0
		if r.fine, err = r.stepsOf(ctx, r.numbers(true), r.period.of); err != nil {
			return err
		}
	}
	x.points = apitypes.WaysOverTime{In: a.Total.PointsIn, Out: a.Total.PointsOut}
	if ours {
		x.points.In, x.points.Out = x.points.Out, x.points.In
	}
	r.step, r.starts = time.Duration(a.Info.Step)*time.Second, a.Starts
	for i := len(r.starts); i < len(a.Total.PointsIn); i++ {
		r.starts = append(r.starts, a.Start.Add(time.Duration(i)*r.step))
	}
	return nil
}

// pointsOf are the bits a second of one tunnel. A step in which a router outside was silent is not known.
func (r *report) pointsOf(tunnel uint32) apitypes.WaysOverTime {
	out := apitypes.WaysOverTime{In: []*float64{}, Out: []*float64{}}
	routers, rest := r.outsideOf(&r.list[0]), r.fine[tunnel]
	for i, from := range r.starts {
		to := r.period.to
		if i+1 < len(r.starts) {
			to = r.starts[i+1]
		}
		if from.Before(r.period.from) {
			from = r.period.from
		}
		var sum [3]float64
		for ; len(rest) > 0 && rest[0].at.Before(to); rest = rest[1:] {
			sum[model.In], sum[model.Out] = sum[model.In]+rest[0].bytes[model.In], sum[model.Out]+rest[0].bytes[model.Out]
		}
		if slices.ContainsFunc(routers, func(id uint32) bool { return shareOf(r.runs[id], from, to) < enough }) {
			out.In, out.Out = append(out.In, nil), append(out.Out, nil)
			continue
		}
		bits := 8 / to.Sub(from).Seconds()
		out.In, out.Out = append(out.In, new(sum[model.In]*bits)), append(out.Out, new(sum[model.Out]*bits))
	}
	return out
}
