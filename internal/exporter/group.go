// Package exporter follows the routers that send flows. Each registered router has a worker of its own, which reads its
// packets, hands the flows on, and measures what came, what is missing and what is wrong with it. Once a minute the
// measures go out, with the coverage of each site.
package exporter

import (
	"cmp"
	"log/slog"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/robert-patrick-texas/flo/internal/capture"
	"github.com/robert-patrick-texas/flo/internal/decode"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Limits are the options that can change while flod runs.
type Limits struct {
	TemplateWait time.Duration // how long data waits for its template
	Senders      int           // how many unknown senders are remembered
}

// Config is what a Group needs. All of it is required but Collector and Flush.
type Config struct {
	Directory string // for templates and counters. They live through a restart. Empty: nothing is kept
	Clock     model.Clock
	Log       *slog.Logger
	Enricher  model.Enricher
	Flows     model.FlowSink
	Health    model.HealthSink
	Collector func(*model.CollectorMinute) // adds what others measure: the sockets, the host, the spool
	Flush     func()                       // brings what Flows and Health took to the disk
	Limits
}

// heldFor is how long after its start flod still reads what the kernel held before. An older packet that comes later means
// that the clock of the server went back: the minutes that went out already stay as they are.
const heldFor = time.Minute

// Group is all routers, and the senders that wait to be one.
type Group struct {
	Config
	traffic *model.TrafficClock // nil on a real server
	started int64               // minute
	opened  time.Time           // by the real clock
	budget  *budget
	senders *senders
	workers sync.WaitGroup
	plan    atomic.Pointer[plan]
	begin   atomic.Int64 // the first minute that this flod, or the one right before it, measured
	waited  struct{ flows, packets, bytes atomic.Uint64 }
	wait    atomic.Int64 // Limits.TemplateWait in ms

	receiving sync.Mutex // one packet at a time, with the clock of the traffic only

	mu      sync.RWMutex
	routers map[uint32]*Router
	closed  bool
	saved   atomic.Bool // after Close: what a new flod needs is on disk
	used    bool        // the first settings are in force

	ticking  sync.Mutex // for the rest
	done     int64      // the newest minute that went out
	newest   int64      // the newest minute that Tick or the flod before saw
	before   savedGroup // of the flod before this one
	coverage map[coverageKey]model.CoverageMinute
	unsent   []model.Health

	faults faults
}

// New makes a group without routers. Use gives it some.
func New(c Config) *Group {
	g := &Group{Config: c, budget: newBudget(maxQueued), senders: newSenders(c.Senders), routers: map[uint32]*Router{}, coverage: map[coverageKey]model.CoverageMinute{}}
	g.traffic, _ = c.Clock.(*model.TrafficClock)
	g.opened = time.Now()
	g.wait.Store(c.TemplateWait.Milliseconds())
	g.plan.Store(newPlan(new(model.Settings)))
	g.started = c.Clock.Now().UnixMilli() / minute
	g.begin.Store(g.started)
	g.done = g.started - 1
	g.loadCounters()
	g.newest = max(g.started, g.done+1)
	return g
}

// SetLimits takes new options.
func (g *Group) SetLimits(l Limits) {
	g.senders.setLimit(l.Senders)
	g.wait.Store(l.TemplateWait.Milliseconds())
}

// Use takes new settings: it starts work for new routers and ends it for those that are gone. A router with a new address
// is another box: it begins again. The Enricher must have these settings already.
func (g *Group) Use(s *model.Settings) {
	p := newPlan(s)
	now := g.Clock.Now().UnixMilli()
	g.ticking.Lock()
	defer g.ticking.Unlock()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return
	}
	old := g.plan.Load()
	g.plan.Store(p)
	for id, r := range g.routers {
		if was, is := old.routers[id], p.routers[id]; was != nil && (is == nil || model.PlainAddress(is.Address) != model.PlainAddress(was.Address)) {
			r.leave(old, now)
		}
	}
	for id, m := range p.routers {
		r := g.routers[id]
		if r != nil && !r.gone {
			continue
		}
		// What the box said while it waited in the list is newer than all that flo kept.
		fresh := g.senders.accept(model.PlainAddress(m.Address))
		if r != nil {
			r.enter(now)
			r.in.put(&queued{renew: &renewal{fresh}})
			continue
		}
		r = g.newRouter(id, now)
		g.loadRouter(r, model.PlainAddress(m.Address))
		if len(fresh) > 0 {
			r.decoder.Templates.Load(fresh)
			r.decoder.Templates.Dirty = true
		}
		g.start(r)
	}
	g.loadGone()
	g.used = true
}

func (g *Group) start(r *Router) {
	g.routers[r.id] = r
	g.workers.Add(1)
	go r.work()
}

// bury ends the work for routers that are gone, once their minutes cannot change any more.
func (g *Group) bury() {
	g.mu.Lock()
	defer g.mu.Unlock()
	for id, r := range g.routers {
		if !g.closed && r.over() {
			r.in.close()
			delete(g.routers, id)
		}
	}
}

// nameOf gives the name of a router for a message.
func (g *Group) nameOf(id uint32) string {
	if r := g.plan.Load().routers[id]; r != nil {
		return r.Name
	}
	return "that was taken out"
}

// Receive takes one packet as it arrived. The packet is copied.
func (g *Group) Receive(d capture.Datagram) {
	from := model.PlainAddress(d.From.Addr())
	at := d.At.UnixMilli()
	p := g.plan.Load()
	_, known := p.senders[from]
	if g.traffic != nil {
		g.receiving.Lock()
		defer g.receiving.Unlock()
		at = g.trafficTime(d.Data, known)
	}
	if !known {
		g.unknown(from, d.Data, at, p.ignored[from])
		return
	}
	if m := at / minute; m < g.begin.Load() && time.Since(g.opened) < heldFor {
		g.beginAt(m)
	}
	q := g.budget.take(d.Data, at, d.From.Port())
	g.mu.RLock()
	defer g.mu.RUnlock()
	r := g.routers[g.plan.Load().senders[from]] // the settings can have changed since
	if r == nil || g.closed {
		g.budget.give(q)
		return
	}
	if !r.in.put(q) { // the sequence numbers will show the loss
		g.budget.give(q)
		g.fault(faultQueue, "a router sends faster than flo can read it, and packets of it are dropped: "+g.nameOf(r.id))
	}
}

// unknown takes a packet of a sender that is not registered.
func (g *Group) unknown(from netip.Addr, b []byte, at int64, hidden bool) {
	switch version, full := g.senders.see(from, b, at, hidden); {
	case full:
		g.fault(faultSenders, "the list of senders that wait is full, so new routers are missing from it: raise collector.waiting_senders, or ignore the senders that do not belong here")
	case version != 0:
		g.strange(from.String(), version)
	}
}

// strange reports a sender that uses another format.
func (g *Group) strange(who string, version uint16) {
	if version == 5 {
		g.fault(faultFormat, who+" sends NetFlow version 5, which flo does not read: set it to version 9 or to IPFIX")
		return
	}
	g.fault(faultFormat, who+" sends packets that are neither NetFlow version 9 nor IPFIX: look at what it exports")
}

// addWaited counts flows that could be read only after their template came.
func (g *Group) addWaited(flows []model.Record) {
	for i := range flows {
		g.waited.packets.Add(flows[i].Packets)
		g.waited.bytes.Add(flows[i].Bytes)
	}
	g.waited.flows.Add(uint64(len(flows)))
}

// Waited gives all flows that came before their template. A program that does not wait for it lacks them.
func (g *Group) Waited() model.Amount {
	return model.Amount{Flows: g.waited.flows.Load(), Packets: g.waited.packets.Load(), Bytes: g.waited.bytes.Load()}
}

// trafficTime moves the clock of a test to the export time of a packet. Before a new minute begins, the minute before is
// finished: so a day that is sent in minutes gives the same numbers each time.
func (g *Group) trafficTime(b []byte, known bool) int64 {
	h, _, err := decode.ReadHeader(b)
	if now := g.traffic.Now().UnixMilli(); err != nil || !known || h.Exported <= now {
		return now
	} else if h.Exported/minute > now/minute {
		g.budget.idle()
		if now == 0 { // the first packet: the time before it was never measured
			g.ticking.Lock()
			g.started = h.Exported / minute
			g.done = g.started - 1
			g.begin.Store(g.started)
			g.ticking.Unlock()
			g.mu.RLock()
			for _, r := range g.routers {
				r.mu.Lock()
				r.since = max(r.since, g.started*minute)
				r.mu.Unlock()
			}
			g.mu.RUnlock()
		}
	}
	g.traffic.See(h.Exported)
	g.Tick()
	return g.traffic.Now().UnixMilli()
}

// beginAt moves the begin of the measures back: the kernel held packets while flod was down.
func (g *Group) beginAt(m int64) {
	g.ticking.Lock()
	defer g.ticking.Unlock()
	if g.begin.Load() > g.started {
		return // the clock went ahead since
	}
	if g.before.Begin > 0 && m <= g.before.Minute+1 {
		m = min(m, g.before.Begin) // the flod before stopped then, so there is no gap
	}
	if m < g.begin.Load() {
		g.begin.Store(m)
		g.done = min(g.done, max(m-1, g.before.Done))
	}
}

// Close ends the work after the last packet: every flow is with the spool, and all that a new flod needs is on disk. When that
// could not be written, call it again: it tries to write it once more.
func (g *Group) Close() error {
	g.mu.Lock()
	if !g.closed {
		g.closed = true
		for _, r := range g.routers {
			r.in.close()
		}
	}
	g.mu.Unlock()
	g.workers.Wait()
	if g.saved.Load() {
		return nil
	}
	err := g.save()
	g.saved.Store(err == nil)
	return err
}

// Settle waits until every packet that was received is counted.
func (g *Group) Settle() { g.budget.idle() }

// sorted gives the routers by number.
func (g *Group) sorted() []*Router {
	g.mu.RLock()
	defer g.mu.RUnlock()
	out := make([]*Router, 0, len(g.routers))
	for _, r := range g.routers {
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b *Router) int { return cmp.Compare(a.id, b.id) })
	return out
}

// Router gives the number of a registered router by its address or its name.
func (g *Group) Router(word string) (address netip.Addr, ok bool) {
	for a, id := range g.plan.Load().senders {
		if r := g.plan.Load().routers[id]; r != nil && (r.Name == word || a.String() == word) {
			return a, true
		}
	}
	return netip.Addr{}, false
}
