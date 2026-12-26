package exporter

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/robert-patrick-texas/flo/internal/decode"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// What lives through a restart: the counters of all routers in one small file, written every second or two, and for each
// router its templates and names, written when they change. After a clean stop the loss of a restart is known exactly.
// After a crash, what came since the last save counts as lost: too much, and never too little.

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
	Routers map[uint32]savedRouter `json:"routers"`
}

type savedRouter struct {
	Since   int64                     `json:"since"`
	Silent  bool                      `json:"silent"`
	Domains []*domain                 `json:"domains"`
	From    map[int64]map[uint32]bool `json:"from"`
	Events  []model.RouterEvent       `json:"events"` // of the open minute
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
	}{savedGroup{Minute: g.Clock.Now().UnixMilli() / minute, Begin: g.begin.Load(), Done: g.done}, map[uint32]json.RawMessage{}}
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
			out = append(out, r.marshal())
			continue
		}
		r.in <- &queued{save: answers}
		asked++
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

func (r *Router) marshal() (out routerState) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out.Router = r
	s := savedRouter{Since: r.since, Silent: r.silent, From: r.from, Events: r.events}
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
	if g.before.Minute > g.started { // the clock of the server went back, or a test begins again
		g.before = savedGroup{}
	}
	if g.before.Minute == g.started {
		g.begin.Store(g.before.Begin)
		g.done = g.before.Done
	}
}

// loadRouter puts back what was saved of a router.
func (g *Group) loadRouter(r *Router) {
	if s, ok := g.before.Routers[r.id]; ok {
		r.since, r.silent, r.events = s.Since, s.Silent, s.Events
		if s.From != nil {
			r.from = s.From
		}
		for _, d := range s.Domains {
			if d != nil {
				d.News = true
				r.domains[d.ID] = d
			}
		}
		delete(g.before.Routers, r.id)
	}
	if g.Directory == "" {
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
