package exporter

import (
	"fmt"
	"maps"
	"time"
)

// checkClock notices that the clock of the server went back or ahead. After a small step back the measures go on when the clock
// has caught up, and correct the minutes that came twice. After a larger one they go on now, as if every router was accepted
// now: else no total would have a coverage until the clock has the old time again. They also do so after a step ahead: nobody
// measured the minutes in between, and what an earlier flod said of them stays. Tick comes every second.
func (g *Group) checkClock(now int64) {
	open := now / minute
	ahead := open - g.newest
	if ahead > -kept && (ahead <= silent || g.traffic != nil) {
		g.newest = max(g.newest, open)
		return
	}
	g.newest, g.done = open, open-1
	g.begin.Store(open)
	clear(g.coverage)
	for _, r := range g.sorted() {
		r.step(now, ahead*minute)
	}
	g.clockStepped(ahead)
}

func (g *Group) clockStepped(ahead int64) {
	word := "ahead"
	if ahead < 0 {
		word = "back"
	}
	g.fault(faultClock, fmt.Sprintf("the clock of this server went %s by %s, so flows from before have a wrong time: look at its time service (NTP)", word, time.Duration(max(ahead, -ahead))*time.Minute))
}

// step moves every time that a later one is measured against. After a step back it forgets the minutes that come again. What the
// router says of its interfaces goes out again: the last time had a wrong one.
func (r *Router) step(now, by int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	open := now / minute
	r.since, r.stopped, r.ports.uses = now, 0, nil
	clear(r.interfaces)
	dropFrom(r.parts, open)
	dropFrom(r.from, open)
	dropFrom(r.unmetered, open)
	dropFrom(r.sent, open)
	for _, w := range r.waits {
		w.at = min(w.at, now)
	}
	for _, d := range r.domains {
		d.First, d.Last, d.Told = min(d.First, now), min(d.Last+by, now), 0
		d.Clocks, d.Jump = nil, 0 // it was not that of the router
		dropFrom(d.Minutes, open)
		dropFrom(d.sent, open)
		for _, s := range d.Streams {
			s.Last = min(s.Last+by, now)
		}
	}
}

func dropFrom[V any](m map[int64]V, first int64) {
	maps.DeleteFunc(m, func(k int64, _ V) bool { return k >= first })
}
