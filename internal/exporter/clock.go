package exporter

import (
	"fmt"
	"maps"
	"time"
)

// checkClock notices that the clock of the server went back. After a small step the measures go on when the clock has
// caught up, and correct the minutes that came twice. After a larger one they go on now, as if every router was accepted
// now: else no total would have a coverage until the clock has the old time again.
func (g *Group) checkClock(now int64) {
	open := now / minute
	back := g.newest - open
	if back < kept {
		g.newest = max(g.newest, open)
		return
	}
	g.newest, g.done = open, open-1
	g.begin.Store(open)
	clear(g.coverage)
	for _, r := range g.sorted() {
		r.back(now)
	}
	g.clockWentBack(back)
}

func (g *Group) clockWentBack(minutes int64) {
	g.fault(faultClock, fmt.Sprintf("the clock of this server went back by %s, so flows from before have a wrong time: look at its time service (NTP)", time.Duration(minutes)*time.Minute))
}

// back forgets the minutes that come again, and every time that is still to come.
func (r *Router) back(now int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	open := now / minute
	r.since, r.stopped, r.ports.uses = now, 0, nil
	dropFrom(r.parts, open)
	dropFrom(r.from, open)
	dropFrom(r.unmetered, open)
	dropFrom(r.sent, open)
	for _, w := range r.waits {
		w.at = min(w.at, now)
	}
	for _, d := range r.domains {
		d.First, d.Last, d.Told = min(d.First, now), min(d.Last, now), 0
		dropFrom(d.Minutes, open)
		dropFrom(d.sent, open)
		for _, s := range d.Streams {
			s.Last = min(s.Last, now)
		}
	}
}

func dropFrom[V any](m map[int64]V, first int64) {
	maps.DeleteFunc(m, func(k int64, _ V) bool { return k >= first })
}
