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
	queueLength = 4096 // packets that wait for the worker of one router
	batchFlows  = 2000 // a batch goes when it has so many. The last packet can bring more
	mostFlows   = 5000 // in one Put. Data that waited for its template comes all at once
	batchTime   = 200 * time.Millisecond
	maxDomains  = 64
	maxEvents   = 200  // of one router, between two minutes
	maxNames    = 4096 // interfaces of one router
)

// Router is the work for one router. One goroutine reads all its packets, so its templates and its data stay together.
type Router struct {
	id    uint32
	since int64 // the first minute in which it was accepted
	in    chan *queued
	group *Group

	mu         sync.Mutex // for all below, but batch
	decoder    decode.Decoder
	packet     decode.Packet
	domains    map[uint32]*domain
	copies     copies
	waits      []*waiting
	waitBytes  int
	from       map[int64]map[uint32]bool // by minute: the sites that records came from
	ports      ports
	interfaces map[uint32]decode.Interface
	news       []model.RouterInterface
	events     []model.RouterEvent
	silent     bool
	sent       map[int64]model.RouterMinute // while it has no domain

	batch []model.Flow
	tally []tally
}

// tally says to which minute the flows of a batch belong.
type tally struct {
	counts *counts
	flows  int
}

func (g *Group) newRouter(id uint32, since int64) *Router {
	return &Router{id: id, since: since, in: make(chan *queued, queueLength), group: g, domains: map[uint32]*domain{}, copies: newCopies(),
		from: map[int64]map[uint32]bool{}, interfaces: map[uint32]decode.Interface{}, batch: make([]model.Flow, 0, batchFlows)}
}

// work reads packets until the queue is closed. Flows go on in batches: when one is full, or after a short time.
func (r *Router) work() {
	defer r.group.workers.Done()
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		select {
		case q, ok := <-r.in:
			if !ok {
				r.store()
				return
			}
			if q.save != nil {
				r.store() // first: what the state counts as read must live through a kill
				q.save <- r.marshal()
				continue
			}
			before := len(r.batch)
			r.read(q.data, q.at)
			if before == 0 && len(r.batch) > 0 {
				timer.Reset(batchTime)
			}
			if len(r.batch) >= batchFlows {
				r.store()
			}
			r.group.budget.give(q)
		case <-timer.C:
			r.store()
		}
	}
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

// read takes one packet that came at a time in ms.
func (r *Router) read(b []byte, at int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h, _, err := decode.ReadHeader(b)
	d := r.domain(&h, at, err != nil)
	c := d.at(at)
	c.Seen = true
	if err != nil {
		c.Broken += d.usual(len(b))
		return
	}
	if r.copies.seen(b) {
		c.Copies++
		return
	}
	idle := at - d.Last
	before := d.Last
	_ = r.decoder.Decode(b, at, &r.packet) // the header is good, so there is no other error
	p := &r.packet
	r.sequence(d, c, uint32(p.Records), before, at, idle)
	if d.Last = max(d.Last, at); idle >= 0 && idle <= longSilence {
		d.Pause += (float64(idle) - d.Pause) / 16
	}
	c.Packets++
	c.Clock = d.measureClock(at - p.Exported)
	r.checkClock(d, at)
	d.Sequence.count(len(p.Flows))
	if n := len(p.Flows); n > 0 {
		d.Size += (float64(len(b))/float64(n) - d.Size) / 16
	}
	broken := d.usual(p.Broken)
	c.Broken += broken
	w, bytes := r.hold(d, at)
	if p.Version == decode.IPFIX && (broken > 0 || w != nil) {
		d.open, d.Sequence.broken = w, uint32(broken)
		if w != nil {
			d.Sequence.waits, d.Sequence.most = uint32(w.records), uint32(broken)+uint32(bytes/8)
		}
	}
	r.learn(d, at)
	c.Sampling = max(c.Sampling, d.Sampling)
	news := p.News
	r.take(d, c, at)
	if news {
		r.readWaiting(d)
	}
}

// domain finds the domain of a packet. A sender could name thousands of them: what is too much goes to the first one.
func (r *Router) domain(h *decode.Header, at int64, broken bool) *domain {
	if d := r.domains[h.Domain]; d != nil && !broken {
		if d.Version != h.Version {
			d.Version, d.News, d.Sequence = h.Version, true, sequence{}
		}
		return d
	}
	if len(r.domains) > 0 && (broken || len(r.domains) >= maxDomains) {
		first := uint32(1<<32 - 1)
		for id := range r.domains {
			first = min(first, id)
		}
		return r.domains[first]
	}
	d := newDomain(h.Domain, h.Version, at)
	r.domains[h.Domain] = d
	return d
}

func (r *Router) sequence(d *domain, c *counts, records uint32, before, at, idle int64) {
	v9 := d.Version == decode.V9
	v := d.Sequence.see(&r.packet.Header, records, idle, at/minute)
	if v.exact && d.open != nil {
		d.open.correct(uint64(v.waited))
	}
	if v.order != late {
		d.open = nil
	}
	switch {
	case v.order == late:
		c.Late++
		d.unlose(v, v9)
	case v.order == restarted:
		r.event(d, at, model.EventRestart, "The router restarted, or its export did. Its interface numbers may have changed.")
	case v.lost > 0:
		d.lose(before, at, v.lost, v9, max(at/minute-kept+1, d.First/minute))
	}
}

// take gives the records of the packet just read what they lack, and puts them in the batch.
func (r *Router) take(d *domain, c *counts, at int64) {
	flows := r.packet.Flows
	if len(flows) == 0 {
		return
	}
	clock := d.clock()
	c.Records += uint64(len(flows))
	c.Tens[at%minute/10_000] += uint32(len(flows))
	for i := range flows {
		rec := &flows[i]
		rec.Router, rec.Received = r.id, at
		d.times.see(rec)
		shift, bad := rec.ShiftFor(clock)
		rec.ClockShift = shift
		if bad {
			c.BadTime++
		}
		r.batch = append(r.batch, model.Flow{})
		f := &r.batch[len(r.batch)-1]
		r.group.Enricher.Enrich(rec, f)
		r.look(d, c, f, at)
	}
	r.tally = append(r.tally, tally{c, len(flows)})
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

// learn takes in templates and option data.
func (r *Router) learn(d *domain, at int64) {
	p := &r.packet
	d.News = d.News || p.News
	for _, c := range p.Changes {
		r.event(d, at, model.EventTemplate, describe(c))
	}
	for _, k := range p.Learned.Kinds {
		if !slices.Contains(d.Options, k) {
			d.Options, d.News = append(d.Options, k), true
			slices.Sort(d.Options)
		}
	}
	for _, i := range p.Learned.Interfaces {
		if old, had := r.interfaces[i.Index]; old == i || (!had && len(r.interfaces) >= maxNames) {
			continue
		}
		r.interfaces[i.Index] = i
		if len(r.news) < 2*maxNames {
			r.news = append(r.news, model.RouterInterface{Time: at / 1000, Router: r.id, Index: i.Index, Name: i.Name, Description: i.Description})
		}
	}
	samplers := p.Learned.Samplers
	if p.Rate > 0 {
		samplers = append(samplers, decode.Sampler{ID: 1<<64 - 1, Rate: p.Rate}) // what the flow records say
	}
	for _, s := range samplers {
		if rate, changed := d.sampler(s.ID, s.Rate); changed {
			d.News = true
			if rate > 1 {
				r.event(d, at, model.EventSampled, fmt.Sprintf("The router reports one packet in %d. Every total that it touches is incomplete: turn sampling off.", rate))
			}
		}
	}
}

func (r *Router) event(d *domain, at int64, kind model.EventKind, detail string) {
	if len(r.events) < maxEvents {
		r.events = append(r.events, model.RouterEvent{Time: at / 1000, Router: r.id, Domain: d.ID, Kind: kind, Detail: detail})
	}
}

// checkClock reports a clock that is wrong by more than flo lets pass, once.
func (r *Router) checkClock(d *domain, at int64) {
	const wrong = 60_000 // as in model.Record.ShiftFor
	ms := d.clock()
	off := ms > wrong || ms < -wrong
	if off && !d.ClockOff {
		word, by := "behind", time.Duration(ms)*time.Millisecond
		if ms < 0 {
			word, by = "ahead", -by
		}
		r.event(d, at, model.EventClock, fmt.Sprintf("The clock of the router is %s %s. flo corrects the times of its flows: set NTP on the router.", by.Round(time.Second), word))
	}
	d.ClockOff = off
}
