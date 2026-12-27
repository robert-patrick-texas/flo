package exporter

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/robert-patrick-texas/flo/internal/decode"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	batchFlows = 2000 // a batch goes when it has so many. The last packet can bring more
	mostFlows  = 5000 // in one Put. Data that waited for its template comes all at once
	batchTime  = 200 * time.Millisecond
	maxDomains = 64
	maxEvents  = 200  // of one router, between two minutes
	maxNames   = 4096 // interfaces of one router
)

// Router is the work for one router. One goroutine reads all its packets, so its templates and its data stay together.
type Router struct {
	id    uint32
	in    *queue
	group *Group

	mu sync.Mutex // for all below, but batch
	membership
	decoder    decode.Decoder
	packet     decode.Packet
	domains    map[uint32]*domain
	copies     copies
	long       recent[longRecord] // of the flows that can go on
	waits      []*waiting
	waitBytes  int                       // with what each packet and set costs
	from       map[int64]map[uint32]bool // by minute: the sites that records came from
	ports      ports
	unmetered  map[int64]bool  // minutes in which traffic left that nothing counted. That stays so, whatever comes later
	useless    map[uint16]bool // templates that were reported as of no use
	interfaces map[uint32]decode.Interface
	news       []model.RouterInterface
	events     []model.RouterEvent
	silent     bool
	stopped    int64                        // the minute in which the flod before this one stopped, until it went out
	sent       map[int64]model.RouterMinute // while it has no domain

	batch []model.Flow
	tally []tally
}

// tally says to which minute the flows of a batch belong.
type tally struct {
	counts *counts
	flows  int
}

// newRouter makes a router that is accepted from a time in ms on.
func (g *Group) newRouter(id uint32, since int64) *Router {
	return &Router{id: id, membership: membership{since: since, parts: map[int64]model.RouterPart{}}, in: newQueue(g.budget.limit / 2), group: g, domains: map[uint32]*domain{},
		copies: newCopies(), long: newRecent[longRecord](longKept, mostLong), from: map[int64]map[uint32]bool{}, unmetered: map[int64]bool{}, useless: map[uint16]bool{}, interfaces: map[uint32]decode.Interface{},
		batch: make([]model.Flow, 0, batchFlows)}
}

// work reads packets until the queue is closed. Flows go on in batches: when one is full, or after a short time.
func (r *Router) work() {
	defer r.group.workers.Done()
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	var list []*queued
	for {
		select {
		case <-r.in.more:
			var end bool
			list, end = r.in.take(list)
			for _, q := range list {
				r.handle(q, timer)
			}
			if end {
				r.store()
				return
			}
		case <-timer.C:
			r.store()
		}
	}
}

func (r *Router) handle(q *queued, timer *time.Timer) {
	switch {
	case q.save != nil:
		r.store() // first: what the state counts as read must live through a kill
		q.save <- r.marshal()
		return
	case q.renew != nil:
		r.again(q.renew.templates)
		return
	}
	before := len(r.batch)
	r.read(q)
	if before == 0 && len(r.batch) > 0 {
		timer.Reset(batchTime)
	}
	if len(r.batch) >= batchFlows {
		r.store()
	}
	r.in.done(q)
	r.group.budget.give(q)
}

// store hands the batch to the spool. What it does not take is given up and counted.
func (r *Router) store() {
	if len(r.batch) == 0 {
		return
	}
	for from := 0; from < len(r.batch); from += mostFlows {
		to := min(from+mostFlows, len(r.batch))
		// The end of flod must not lose what it has read already, so this never stops half way.
		if err := r.group.Flows.Put(context.Background(), r.batch[from:to]); err != nil {
			r.refused(from, to)
			r.group.fault(faultStore, "flows are given up: "+err.Error())
		}
	}
	clear(r.batch)
	r.batch, r.tally = r.batch[:0], r.tally[:0]
}

// refused counts a part of the batch as not stored, each flow in its own minute.
func (r *Router) refused(from, to int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	at := 0
	for _, t := range r.tally {
		if n := min(to, at+t.flows) - max(from, at); n > 0 {
			t.counts.NotStored += uint64(n)
		}
		at += t.flows
	}
}

// read takes one packet.
func (r *Router) read(q *queued) {
	b, at := q.data, q.at
	r.mu.Lock()
	defer r.mu.Unlock()
	h, _, err := decode.ReadHeader(b)
	d, own := r.domain(&h, at, err != nil)
	c := d.at(at)
	c.Seen = true
	if err != nil {
		c.Broken += d.usual(len(b))
		r.group.strange(r.group.nameOf(r.id), h.Version)
		return
	}
	if r.copies.seen(b, at) {
		c.Copies++
		r.group.fault(faultCopies, "packets of the router "+r.group.nameOf(r.id)+" come twice, and flo counts each one once. A router sends a packet once: look for a mirror port, a device that copies flow packets, or a loop")
		return
	}
	s := new(stream)
	if own {
		s = d.stream(q.port, &h, at)
	}
	if s.restarts(&h, at-s.Last) { // before the packet is read: its templates can mean something else now
		r.restart(d, s, &h)
	}
	_ = r.decoder.Decode(b, at, &r.packet) // the header is good, so there is no other error
	p := &r.packet
	order := r.sequence(d, s, c, at)
	idle := at - d.Last
	d.quiet(idle)
	if d.Last = max(d.Last, at); idle >= 0 && idle <= longSilence {
		d.Pause += (float64(idle) - d.Pause) / 16
	}
	c.Packets++
	d.boots(c, &h)
	c.Clock = d.measureClock(at-p.Exported, at/minute, r.group.traffic != nil)
	r.checkClock(d, at)
	if n := len(p.Flows); n > 0 {
		d.Size += (float64(len(b))/float64(n) - d.Size) / 16
	}
	broken := d.usual(p.Broken)
	c.Broken += broken
	w, bytes := r.hold(d, s, at)
	if w == nil {
		d.count(len(p.Flows) + p.Lacks[decode.LackAddress])
	}
	c.Sampler = c.Sampler || p.Sampler
	if p.Version == decode.IPFIX && (broken > 0 || w != nil) {
		if order != late {
			s.note(w, broken, bytes)
		} else if w != nil {
			w.late = true
		}
	}
	r.learn(d, at)
	c.Sampling = max(c.Sampling, d.Sampling)
	news := p.News
	r.take(d, s, c, at)
	if news {
		r.readWaiting(d)
	}
}

// domain finds the domain of a packet. A sender could name thousands of them: what is too much goes to the first one.
// own is false then: its numbers have nothing to do with those of that domain, so nobody knows what is lost.
func (r *Router) domain(h *decode.Header, at int64, broken bool) (d *domain, own bool) {
	if d := r.domains[h.Domain]; d != nil && !broken {
		if d.Version != h.Version {
			d.Version, d.News, d.Streams, d.Mean = h.Version, true, nil, 0
		}
		return d, true
	}
	if len(r.domains) > 0 && (broken || len(r.domains) >= maxDomains) {
		first := uint32(1<<32 - 1)
		for id := range r.domains {
			first = min(first, id)
		}
		if !broken {
			r.group.fault(faultDomains, fmt.Sprintf("the router %s sends from more than %d source IDs (observation domains): flo counts the flows of all, and does not see what is lost from the others", r.group.nameOf(r.id), maxDomains))
		}
		return r.domains[first], false
	}
	d = newDomain(h.Domain, h.Version, at)
	r.domains[h.Domain] = d
	return d, true
}

// sequence gives the packet just read to the count of its stream, and books what is missing before it.
func (r *Router) sequence(d *domain, s *stream, c *counts, at int64) order {
	v9, first := d.Version == decode.V9, !s.On
	oldest := func(m int64) int64 {
		if m <= r.stopped { // it goes out late, with the minutes before it
			return max(m, r.stopped-kept+1, d.First/minute)
		}
		return max(m, at/minute-kept+1, d.First/minute)
	}
	v := s.see(&r.packet.Header, uint32(r.packet.Records), at-s.Last, at/minute)
	if v.exact && s.open != nil {
		s.open.correct(v, at)
	}
	if v.order == inOrder || v.order == restarted {
		s.open = nil
	}
	switch {
	case v.order == late:
		c.Late++
		d.unlose(v.filled, v.minute, v9)
	case v.order == restarted:
		r.event(d, at, model.EventRestart, "The router restarted, or its export did. Its interface numbers may have changed.")
		d.away(s.Last, at, oldest)
	case first && r.packet.Sequence < portNear: // it began again, and from another port
		d.away(d.Last, at, oldest)
	case v.lost > 0:
		d.lose(s.Last, at, v.lost, v9, oldest)
	}
	s.Last = max(s.Last, at)
	return v.order
}

// restart forgets what the router said before it started again. A template can mean something else since then: with the old
// one, 1,000 bytes became petabytes. So its data waits until the router sends the template. The time at which the router started
// holds no more either: it would put the flows hours into the past. Nor does its clock.
func (r *Router) restart(d *domain, s *stream, h *decode.Header) {
	clear(r.interfaces) // what it names from now on is news, also a number that it had once before
	d.Clocks = nil
	r.waits = slices.DeleteFunc(r.waits, func(w *waiting) bool {
		if w.domain == d {
			r.waitBytes -= w.cost
		}
		return w.domain == d
	})
	r.decoder.Templates.Restart(h, s.Next+onTheWay)
	r.decoder.Names.Forget(d.ID)
}

// take gives the records of the packet just read what they lack, and puts them in the batch.
func (r *Router) take(d *domain, s *stream, c *counts, at int64) {
	flows := r.packet.Flows
	clock, before, boot := d.Behind, len(r.batch), int64(0)
	if r.packet.Version == decode.V9 {
		boot = r.packet.Exported - int64(r.packet.Uptime)
	}
	for i := range flows {
		rec := &flows[i]
		if other, twice := r.copies.record(rec, d.ID, s.Port, boot, at); twice {
			r.twice(at, d, r.domains[other])
			continue
		}
		rec.Router, rec.Received, rec.Clock = r.id, at, clock
		r.goesOn(d, rec, boot, at)
		d.times.see(rec)
		shift, bad := rec.ShiftFor(clock, d.ClockOff)
		rec.ClockShift = shift
		if bad {
			c.BadTime++
		}
		r.batch = append(r.batch, model.Flow{})
		f := &r.batch[len(r.batch)-1]
		r.group.Enricher.Enrich(rec, f)
		r.look(d, c, f, at)
	}
	n := len(r.batch) - before
	if n < len(flows) {
		c.Copies++
	}
	r.records(d, c, n, at)
	if n == 0 {
		return
	}
	c.Tens[at%minute/10_000] += uint32(n)
	r.tally = append(r.tally, tally{c, n})
}

// twice reports a flow that came before. When it was from another domain, nothing is missing when one of the two ends soon after.
func (r *Router) twice(at int64, d, other *domain) {
	r.once(d, at, sentTwice, model.EventTwice, "The router sends the same flows twice, from two exporters or two monitors. flo counts each flow once: remove one of the two from the settings of the router.")
	if other != nil && other != d {
		d.Twice, other.Twice = at, at
	}
	r.group.fault(faultTwice, "the router "+r.group.nameOf(r.id)+" sends the same flows twice, from two exporters or two monitors: flo counts each flow once. Remove one of the two from its settings")
}

// look counts what a stored flow says about the router and its settings.
func (r *Router) look(d *domain, c *counts, f *model.Flow, at int64) {
	if f.Leaving {
		c.Extra++
		if !d.Egress {
			d.Egress, d.News = true, true
			r.event(d, at, model.EventEgress, "The router also reports traffic as it leaves. flo stores these records and counts none of them: meter arriving traffic only.")
		}
		r.ports.leave(f.InIf, f.InRole.Entry(), at)
	} else {
		if f.InRole == model.RoleNotSet {
			c.NotSet++
		}
		if f.InIf == 0 {
			c.NoInput++
		}
		r.ports.arrive(f.InIf, at)
	}
	r.port(d, f.InIf, at)
	r.port(d, f.OutIf, at)
	if site := f.SrcFacts.Site; site >= model.FirstNumber {
		from, to := f.Span()
		for m := max(from/minute, at/minute-kept+1); m <= min(to/minute, at/minute); m++ {
			if r.from[m] == nil {
				r.from[m] = map[uint32]bool{}
			}
			if !r.from[m][site] {
				r.from[m][site] = true
			}
		}
	}
}

// port reports an interface that the settings do not name, once.
func (r *Router) port(d *domain, index uint32, at int64) {
	p := r.group.plan.Load()
	if index == 0 || !r.ports.news(index, p.version, func() bool { return p.knows(r.id, index, at) }) {
		return
	}
	r.event(d, at, model.EventNewIndex, fmt.Sprintf("Flows name interface %d, and the settings do not have it. What arrives there is not counted until it has a role.", index))
}
