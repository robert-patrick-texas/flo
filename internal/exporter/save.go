package exporter

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"

	"github.com/robert-patrick-texas/flo/internal/decode"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// What lives through a restart: the counters of all routers in one small file, written every second or two, and for each
// router its templates and names, written when they change. After a clean stop the loss of a restart is known exactly.
// After a crash, what came since the last save counts as lost: too much, and never too little.
// A flod that was killed before its first save leaves nothing to compare with. The minute in which the next one starts then has
// no coverage at all.

const (
	countersFile = "counters.json"
	routersDir   = "routers"
	maxSaved     = 256 << 20
)

// savedGroup is the counters file.
type savedGroup struct {
	Minute  int64                  `json:"minute"` // when it was saved
	Begin   int64                  `json:"begin"`
	Done    int64                  `json:"done"` // the newest minute that went out
	Unsent  []model.Health         `json:"unsent"`
	Routers map[uint32]savedRouter `json:"routers"`
}

type savedRouter struct {
	Since   int64                      `json:"since_ms"`
	Address netip.Addr                 `json:"address"`
	Gone    bool                       `json:"gone"`
	Parts   map[int64]model.RouterPart `json:"parts"`
	Silent  bool                       `json:"silent"`
	Domains []*domain                  `json:"domains"`
	From    map[int64]map[uint32]bool  `json:"from"`
	Events  []model.RouterEvent        `json:"events"` // of the open minute
	Uses    map[uint32]*use            `json:"uses"`   // ports.uses
	Missed  map[int64]bool             `json:"unmetered"`
	Packets []uint64                   `json:"packets,omitempty"` // copies.packets, after a clean stop
}

// savedTemplates is the file of one router.
type savedTemplates struct {
	Templates []*decode.Template `json:"templates"`
	Names     decode.Names       `json:"names"`
}

func (g *Group) routerFile(id uint32) string {
	return filepath.Join(g.Directory, routersDir, fmt.Sprintf("%d.json", id))
}

// Save writes what a new flod needs. Call it every second or two; Close does it at the end.
func (g *Group) Save() error {
	g.mu.RLock()
	closed := g.closed
	g.mu.RUnlock()
	if closed {
		return nil // Close has written it, and nothing is measured any more
	}
	return g.save()
}

func (g *Group) save() error {
	if g.Directory == "" {
		return nil
	}
	g.ticking.Lock()
	defer g.ticking.Unlock()
	if err := os.MkdirAll(filepath.Join(g.Directory, routersDir), 0o750); err != nil {
		return g.notSaved(err)
	}
	s := struct {
		savedGroup
		Routers map[uint32]json.RawMessage `json:"routers"`
	}{savedGroup{Minute: g.Clock.Now().UnixMilli() / minute, Begin: g.begin.Load(), Done: g.done, Unsent: g.unsent}, map[uint32]json.RawMessage{}}
	var all error
	for _, r := range g.states() {
		if r.err == nil && r.templates != nil {
			if r.err = model.WriteFile(g.routerFile(r.id), r.templates, 0o640); r.err != nil {
				r.mu.Lock()
				r.decoder.Templates.Dirty = true
				r.mu.Unlock()
			}
		}
		s.Routers[r.id] = r.counters
		all = errors.Join(all, r.err)
	}
	if g.Flush != nil { // first: after a loss of power the counters must not know flows that are gone
		g.Flush()
	}
	data, err := json.Marshal(s)
	if err == nil {
		err = model.WriteFile(filepath.Join(g.Directory, countersFile), data, 0o640)
	}
	return g.notSaved(errors.Join(all, err))
}

// states asks every worker for the state of its router. Each one stores first what it has read: a state that counts flows
// which a kill then takes would hide their loss.
func (g *Group) states() []routerState {
	g.mu.RLock()
	answers, asked := make(chan routerState, len(g.routers)), 0
	var out []routerState
	for _, r := range g.routers {
		if g.closed { // the workers have ended
			out = append(out, r.marshal(true))
			continue
		}
		if r.in.put(&queued{save: answers}) {
			asked++
		}
	}
	g.mu.RUnlock()
	for range asked {
		out = append(out, <-answers)
	}
	return out
}

func (g *Group) notSaved(err error) error {
	if err != nil {
		g.fault(faultSave, "templates and counters cannot be saved, so a restart would lose flows: "+err.Error())
	}
	return err
}

// routerState is what is saved of one router. templates is nil when nothing changed.
type routerState struct {
	*Router
	counters, templates []byte
	err                 error
}

func (r *Router) marshal(last bool) (out routerState) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out.Router = r
	s := savedRouter{Since: r.since, Gone: r.gone, Parts: r.parts, Silent: r.silent, From: r.from, Events: r.events, Uses: r.ports.uses, Missed: r.unmetered}
	if last { // each time it would be too much
		s.Packets = r.copies.packets.hashes()
	}
	if m := r.group.plan.Load().routers[r.id]; m != nil {
		s.Address = model.PlainAddress(m.Address)
	}
	for _, d := range r.domains {
		s.Domains = append(s.Domains, d)
	}
	if out.counters, out.err = json.Marshal(s); out.err != nil {
		return out
	}
	if r.decoder.Templates.Dirty || r.decoder.Names.Dirty {
		out.templates, out.err = json.Marshal(savedTemplates{r.decoder.Templates.List(), r.decoder.Names})
		r.decoder.Templates.Dirty, r.decoder.Names.Dirty = false, false
	}
	return out
}

// loadCounters reads the counters file. Without it flod starts from nothing: it says so when the file is damaged.
func (g *Group) loadCounters() {
	if g.Directory == "" {
		return
	}
	if err := load(filepath.Join(g.Directory, countersFile), &g.before); err != nil {
		g.before = savedGroup{}
		g.Log.Warn("the counters of the last run cannot be read, so the loss of this restart is not known", "error", err)
	}
	if g.traffic != nil && g.before.Minute > 0 { // no packet has moved this clock yet: go on where the flod before stopped
		g.traffic.See(g.before.Minute * minute)
		g.started = g.before.Minute
	}
	if g.before.Minute > g.started {
		g.clockStepped(g.started - g.before.Minute)
		g.before = savedGroup{Unsent: g.before.Unsent}
	}
	g.unsent, g.before.Unsent = g.before.Unsent, nil
	if g.before.Minute >= g.started-1 { // no whole minute is missing between the two
		g.begin.Store(g.before.Begin)
		g.done = g.before.Done
	}
}

// loadRouter puts back what was saved of a router. The templates hold only for the box that sent before: a router that
// was not registered then, or had another address, may have others now.
func (g *Group) loadRouter(r *Router, address netip.Addr) {
	s, had := g.before.Routers[r.id]
	same := had && !s.Gone && (s.Address == address || !s.Address.IsValid())
	if had {
		since := r.since
		g.restore(r, &s)
		if !same {
			r.since, r.gone = since, false
			r.again(nil)
		}
	}
	if g.Directory == "" || g.used || (!same && g.before.Routers != nil) {
		r.decoder.Templates.Dirty = true // the file of the box before must not wait for the next start
		return
	}
	var t savedTemplates
	if err := load(g.routerFile(r.id), &t); err != nil {
		g.Log.Warn("the templates of a router cannot be read, so its flows wait until it sends them again", "router", r.id, "error", err)
		return
	}
	r.decoder.Templates.Load(t.Templates)
	r.decoder.Names = t.Names
}

// loadGone puts back the routers that the settings no longer have. Their last minutes still count.
func (g *Group) loadGone() {
	for id, s := range g.before.Routers {
		r := g.newRouter(id, 0)
		g.restore(r, &s)
		if !s.Gone { // it was taken out while flod was down
			last := int64(0)
			for m := range r.parts {
				last = max(last, m)
			}
			for m := last + 1; last > 0 && m <= g.before.Minute; m++ {
				r.parts[m] = model.RouterPart{Site: r.parts[last].Site}
			}
			r.gone = true
		}
		g.start(r)
	}
}

func (g *Group) restore(r *Router, s *savedRouter) {
	r.since, r.gone, r.silent, r.events, r.ports.uses, r.stopped = s.Since, s.Gone, s.Silent, s.Events, s.Uses, g.before.Minute
	if s.Parts != nil {
		r.parts = s.Parts
	}
	if s.From != nil {
		r.from = s.From
	}
	if s.Missed != nil {
		r.unmetered = s.Missed
	}
	for _, h := range s.Packets {
		r.copies.packets.keep(h, struct{}{})
	}
	for _, d := range s.Domains {
		if d != nil {
			d.News = true
			r.domains[d.ID] = d
		}
	}
	delete(g.before.Routers, r.id)
}

func load(path string, into any) error {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Size() > maxSaved {
		return fmt.Errorf("%s is too large to be right", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, into)
}
