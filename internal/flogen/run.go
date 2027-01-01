package flogen

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/truth"
)

// Run plays a scenario from its first second to its last.
type Run struct {
	Scenario *Scenario
	Network  *Network

	// Loopback gives the routers addresses in 127.0.0.0/8, so that this host can send as each of them. Set it before Prepare.
	Loopback bool
	// OnPacket takes each packet in the order of time. Nil: no packets are made. Each has a Data of its own, so it may keep them.
	OnPacket func(Packet) error
	// OnFlow takes what flo must store for each record, by the plan of the network: no fault is in it. Nil: not wanted.
	OnFlow func(*model.Flow) error
	// Leave says which records OnFlow does not get. Where a tunnel wraps a packet, it sees the packet inside. So both sides of the tunnel stay, or both go.
	Leave func(*model.Flow) bool

	Records uint64 // flow records sent so far, each one once and without the ones dropped on purpose
	book    *truth.Book
	due     map[int64][]pending // by the second in which they are sent
	last    int64               // the last second with something due
}

// pending is the next record of one router for one leg.
type pending struct {
	leg      *Leg
	hop      int
	from, to int64 // ms, by the time of this router
}

// Prepare builds the network of a scenario and its settings.
func (r *Run) Prepare() error {
	s := r.Scenario
	r.Network = NewNetwork(s.Network)
	if err := r.Network.applySettings(s); err != nil {
		return err
	}
	r.Network.publish(r.Loopback, s.From, s.Faults)
	return nil
}

// tail is how long the routers go on with templates after the end, so that no silence reaches into the scenario.
const tail = 60

// Play makes the traffic and gives the truth. Call Prepare first.
func (r *Run) Play(ctx context.Context) (*model.Truth, error) {
	s := r.Scenario
	from, to := s.From.Unix(), s.to().Unix()
	r.book, r.due, r.last = truth.NewBook(s.Name, s.Seed, s.From, s.to()), map[int64][]pending{}, to+tail
	give := func(p Packet) error {
		if !p.Copy {
			r.Records += uint64(p.Records)
		}
		if r.OnPacket == nil {
			return nil
		}
		return r.OnPacket(p)
	}
	for _, x := range r.Network.Routers {
		x.exp = newExporter(x, s, give)
	}
	if err := r.named(from); err != nil {
		return nil, err
	}
	random := newMaker(r.Network, s)
	for sec := from; sec <= r.last; sec++ {
		if sec%64 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if sec < to {
			random.second(sec, r.leg)
		}
		if err := r.second(sec, from); err != nil {
			return nil, err
		}
	}
	return r.finish()
}

// named takes the flows that the scenario file names.
func (r *Run) named(from int64) error {
	last := lastEnd(r.Scenario)
	for i := range r.Scenario.Flows {
		talks, err := r.Network.talks(&r.Scenario.Flows[i], from*1000, last)
		if err != nil {
			return fmt.Errorf("flow %d: %w", i+1, err)
		}
		for _, t := range talks {
			for _, l := range r.Network.legs(t, last) {
				r.leg(l)
			}
		}
	}
	return nil
}

func (r *Run) leg(l *Leg) {
	r.book.Add(l.flow())
	for i := range l.Hops {
		c := l.Hops[i].clock(i)
		start := l.Start + c.Delay
		r.wait(pending{leg: l, hop: i, from: start, to: c.Next(start, l.End+c.Delay)})
	}
}

// wait puts a record in the second in which its router sends it: at once when the active timeout or a restart ends it, or
// TCP does, and else when nothing came for the inactive timeout.
func (r *Run) wait(p pending) {
	h := &p.leg.Hops[p.hop]
	router, at := h.In.r, p.to
	if p.to == p.leg.End+h.clock(p.hop).Delay && p.leg.Protocol != tcp {
		at += router.idle
		for _, restart := range router.clock.Restarts {
			if p.to <= restart {
				at = min(at, restart)
			}
		}
	}
	sec := (at + 999) / 1000
	r.last = max(r.last, sec)
	r.due[sec] = append(r.due[sec], p)
}

// second sends all that is due.
func (r *Run) second(sec, from int64) error {
	for i, x := range r.Network.Routers {
		if err := x.exp.begin(sec, sec-from, (sec-from)%60 == int64(i%60)); err != nil {
			return err
		}
	}
	for i := 0; i < len(r.due[sec]); i++ {
		if err := r.record(sec, r.due[sec][i]); err != nil {
			return err
		}
	}
	delete(r.due, sec)
	for _, x := range r.Network.Routers {
		if err := x.exp.end(sec); err != nil {
			return err
		}
	}
	return nil
}

func (r *Run) record(sec int64, p pending) error {
	l, h := p.leg, &p.leg.Hops[p.hop]
	c := h.clock(p.hop)
	start, end := l.Start+c.Delay, l.End+c.Delay
	a := model.Amount{Flows: 1, Packets: truth.Part(l.Packets, p.from-start, p.to-start, end-start)}
	a.Bytes = truth.Part(l.Bytes, p.from-start, p.to-start, end-start)
	if h.Outer {
		a.Bytes += h.header.adds * a.Packets
	}
	if r.OnFlow != nil {
		f := l.stored(h, a, p.from, p.to, sec*1000)
		f.Domain = h.In.r.exp.stream(h).domain
		if r.Leave == nil || !r.Leave(l.inside(h, f)) {
			if err := r.OnFlow(f); err != nil {
				return err
			}
		}
	}
	if err := h.In.r.exp.add(sec, l, h, a, p.from, p.to, p.to < end && !slices.Contains(c.Restarts, p.to)); err != nil {
		return err
	}
	if p.to < end {
		p.from, p.to = p.to, c.Next(p.to, end)
		r.wait(p)
	}
	return nil
}

// begin sends the templates that are due, before any flow of the second.
func (x *exporter) begin(sec, since int64, turn bool) error {
	late := false
	for _, f := range x.faults {
		switch f.Kind {
		case "template-late":
			late = since < 30
			turn = turn || since == 30
		case "template-change":
			if since == f.From {
				x.changed, turn = true, true
			}
		case "restart":
			if since == f.From+1 {
				turn = true
			}
		}
	}
	if (turn || since == 0) && !late {
		return x.templates(sec, true)
	}
	return nil
}

// end sends the packets that are not full, and then restarts the router if its time has come.
func (x *exporter) end(sec int64) error {
	for _, s := range x.streams {
		for f := range s.body {
			if err := x.flush(sec, s, f); err != nil {
				return err
			}
		}
	}
	for _, f := range x.faults {
		if f.Kind == "restart" && f.From == sec-x.from {
			x.restart(sec, f.Renumber)
		}
	}
	return nil
}

// finish sends what is late, and closes the books.
func (r *Run) finish() (*model.Truth, error) {
	t := r.book.Truth(r.Scenario.Hosts)
	for _, x := range r.Network.Routers {
		for _, s := range x.exp.streams {
			if err := x.exp.release(r.last, s); err != nil {
				return nil, err
			}
		}
	}
	if r.Scenario.Clock == "traffic" {
		if err := r.lastWord(); err != nil {
			return nil, err
		}
	}
	for _, x := range r.Network.Routers {
		for _, s := range x.exp.streams {
			t.Sent = append(t.Sent, s.sent)
		}
	}
	t.Expect = r.expect()
	return t, nil
}

// lastWord sends one more packet, 4 minutes later and with a template only, so that a collector whose clock follows the
// traffic closes the last minutes. It comes from a router without a fault, when there is one.
func (r *Run) lastWord() error {
	from := r.Network.Routers[0]
	for _, x := range r.Network.Routers {
		if !slices.ContainsFunc(r.Scenario.Faults, func(f Fault) bool { return f.Router == x.Name }) {
			from = x
			break
		}
	}
	return from.exp.templates(r.last+int64((4*time.Minute).Seconds()), false)
}
