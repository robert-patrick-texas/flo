// Package tunnels answers the page VPN and partners: does the encrypted traffic outside the firewall carry what comes out of it inside
// (docs/DECISIONS.md, D-81)? The inside of a connection comes from the totals of the enterprise, and the outside of its tunnels from the tables that
// flo-worker fills. The two are the same traffic, so nobody ever adds them.
//
// tunnels.go puts the answer together, counted.go says for which time, read.go and inside.go ask, judge.go says whether the two fit, findings.go what flo
// sees in the tunnels, and words.go says it.
package tunnels

import (
	"context"
	"math"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/tunnels"
)

// Page answers for the settings in force.
type Page struct {
	Questions *query.Querier
	Settings  model.SettingsSource

	ownTime time.Duration // for the questions of each connection. 0: three quarters of query.timeout. A test gives less

	mu     sync.Mutex
	made   *tunnels.Table  // with mu
	madeOf *model.Settings // the settings that it was made from. With mu
}

// tableOf gives the table of the tunnels. All requests share one for each version of the settings: with a long provider list it takes a second to make, and
// 150 MB.
func (p *Page) tableOf(now *model.Settings) (*tunnels.Table, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.madeOf != now {
		t, err := now.Tunnels()
		if err != nil {
			return nil, err
		}
		p.made, p.madeOf = t, now
	}
	return p.made, nil
}

// enough is the share of a period that a router must have measured, or flo does not judge by it. It is the share below which flo calls a change not sure
// (D-61).
const enough = 0.99

// mostAtOnce is how many of its questions one answer has in line at a time.
const mostAtOnce = 4

// report is what one answer is made from.
type report struct {
	*Page
	v        model.Viewer
	now      *model.Settings
	table    *tunnels.Table
	list     []model.Connection
	points   bool // for the one connection that the question names
	period   period
	counting bool
	until    time.Time  // the outside is counted up to here. The zero time: not at all yet
	whole    time.Time  // the table of the period has everything from here on
	stored   time.Time  // the oldest flow record that is still there
	mu       sync.Mutex // for info
	info     model.Info
	starts   []time.Time // of the points
	step     time.Duration

	inside    []insideOf             // by the place in list
	outside   map[uint32]*traffic    // by tunnel
	steps     map[uint32][]stepOf    // by tunnel, for those with others beside them
	fine      map[uint32][]stepOf    // the same for the points
	first     map[uint32]time.Time   // by tunnel: when it carried its first packet of all
	last      map[uint32]time.Time   // by tunnel
	seen      map[uint32]float64     // the share of the period that each router measured, for those that this page needs
	dayOf     map[uint32]float64     // the same for the day before the end of the period
	runs      map[uint32][]query.Run // the times behind seen
	elsewhere map[uint32][]arrival   // by site: where a pool comes in too
}

// Compare says of each connection whether its outside carries its inside, those to look at first. With a connection it is about that one, with its points.
func (p *Page) Compare(ctx context.Context, v model.Viewer, in apitypes.ConnectionsCompare) (*apitypes.ConnectionsCompared, error) {
	r := &report{Page: p, v: v, now: p.Settings.Current(), points: in.Connection != 0}
	r.list = slices.Clone(r.now.Connections)
	if in.Connection != 0 {
		r.list = slices.DeleteFunc(r.list, func(c model.Connection) bool { return int64(c.ID) != in.Connection })
		if len(r.list) == 0 {
			return nil, apitypes.NotFound("connection")
		}
	}
	var err error
	if r.table, err = p.tableOf(r.now); err != nil {
		return nil, err
	}
	if err := r.choosePeriod(ctx, in.Time); err != nil {
		return nil, err
	}
	if err := r.Questions.Within(ctx, r.read); err != nil {
		return nil, err
	}
	out := &apitypes.ConnectionsCompared{Items: []apitypes.ConnectionCompared{}, Total: int64(len(r.list)), Counting: r.counting, Limits: r.now.Limits().List(limitKeys...), Info: r.info}
	if !r.until.IsZero() {
		out.CountedTo = &r.until
	}
	if len(r.starts) > 0 {
		out.Start, out.Step = r.starts[0], int64(r.step.Seconds())
	}
	for i := range r.list {
		x, err := r.compared(ctx, i)
		if err != nil {
			return nil, err
		}
		if needsLook(x) {
			out.Look++
		}
		out.Items = append(out.Items, *x)
	}
	slices.SortStableFunc(out.Items, func(a, b apitypes.ConnectionCompared) int { return calm(&a) - calm(&b) })
	return out, nil
}

// needsLook says whether somebody should look at a connection. Time that is not counted yet needs only patience.
func needsLook(x *apitypes.ConnectionCompared) bool {
	return x.Fit != "fits" && x.Fit != "not-counted" || len(x.Findings) > 0
}

func calm(x *apitypes.ConnectionCompared) int {
	if needsLook(x) {
		return 0
	}
	return 1
}

// compared puts one connection together.
func (r *report) compared(ctx context.Context, i int) (*apitypes.ConnectionCompared, error) {
	c := &r.list[i]
	x := &apitypes.ConnectionCompared{Connection: apitypes.Ref{Kind: "connection", Id: strconv.Itoa(int(c.ID)), Name: c.Name}, Kind: apitypes.ConnectionKind(c.Kind),
		Wraps: []apitypes.TunnelWrap{}, Findings: []apitypes.TunnelFinding{}, Tunnels: []apitypes.TunnelCompared{}}
	in := r.inside[i]
	if in.known {
		x.Inside, x.Addresses = bothWays(in.ways), in.addresses
	}
	if r.points {
		x.Points = in.points
	}
	all := r.sum(c)
	s := said{r: r, c: c, x: x, in: in, out: all}
	if s.unknown() {
		return x, nil
	}
	v := judge(r.now.Limits(), in.both(), all.wraps, len(c.Tunnels), r.period.seconds())
	if unsure, err := s.unsure(ctx, v); unsure || err != nil {
		return x, err
	}
	x.Outside, x.Wraps = bothWays(all.ways), wrapsOf(all.wraps)
	x.Expected = &struct {
		High float64 `json:"high"`
		Low  float64 `json:"low"`
	}{math.Round(v.high), math.Round(v.low)}
	if p := in.both().packets; p > 0 {
		x.Added = new((all.both().bytes - in.both().bytes) / p)
	}
	s.judged(v)
	for _, t := range c.Tunnels {
		x.Tunnels = append(x.Tunnels, r.tunnel(t.ID, all))
	}
	x.Findings = append(x.Findings, r.findings(c)...)
	return x, nil
}

// tunnel gives one tunnel with its shares of the outside of its connection.
func (r *report) tunnel(id uint32, all *traffic) apitypes.TunnelCompared {
	one := r.outside[id]
	share := func(d model.Direction) *float64 {
		if all.ways[d].bytes == 0 {
			return nil
		}
		return new(one.ways[d].bytes / all.ways[d].bytes)
	}
	out := apitypes.TunnelCompared{Tunnel: int64(id), Outside: bothWays(one.ways), ShareIn: share(model.In), ShareOut: share(model.Out), Last: r.lastOf(id)}
	if r.points {
		out.Points = r.pointsOf(id)
	}
	return out
}

func (r *report) lastOf(tunnel uint32) *time.Time {
	if at, ok := r.last[tunnel]; ok {
		return &at
	}
	return nil
}

// sum is the outside of a connection: that of its tunnels, because a packet can go out by one and come back by another.
func (r *report) sum(c *model.Connection) *traffic {
	all := &traffic{wraps: map[tunnels.Wrap]amount{}}
	for _, t := range c.Tunnels {
		one := r.outside[t.ID]
		if one == nil {
			one = &traffic{}
			r.outside[t.ID] = one
		}
		for d := range one.ways {
			all.ways[d] = all.ways[d].plus(one.ways[d])
		}
		for wrap, a := range one.wraps {
			all.wraps[wrap] = all.wraps[wrap].plus(a)
		}
	}
	return all
}

func bothWays(w ways) apitypes.BothWays {
	return apitypes.BothWays{In: new(w[model.In].bytes), Out: new(w[model.Out].bytes), PacketsIn: new(w[model.In].packets), PacketsOut: new(w[model.Out].packets)}
}

func wrapsOf(all map[tunnels.Wrap]amount) []apitypes.TunnelWrap {
	out, sum := []apitypes.TunnelWrap{}, 0.0
	for _, a := range all {
		sum += a.bytes
	}
	for _, w := range tunnels.Wraps {
		if a := all[w]; a.bytes > 0 {
			out = append(out, apitypes.TunnelWrap{Wrap: apitypes.TunnelWrapWrap(w.String()), Bytes: a.bytes, Packets: a.packets, Share: a.bytes / sum})
		}
	}
	slices.SortStableFunc(out, func(a, b apitypes.TunnelWrap) int { return int(math.Copysign(1, b.Bytes-a.Bytes)) })
	return out
}
