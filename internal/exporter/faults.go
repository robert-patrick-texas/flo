package exporter

import (
	"slices"
	"sync"
	"time"
)

// The faults that this package reports, worst first.
const (
	faultStore = iota // only for the log: the spool itself says that it refuses, and stops when it takes flows again
	faultQueue
	faultHealth
	faultUnsent
	faultClock
	faultSave
	faultFormat
	faultSenders
	faultDomains
	faultTwice
	faultCopies
	faultKinds
)

const faultLasts = 5 * time.Minute

// faults are what went wrong lately, for the status of flod. Each kind goes to the log once a minute at most.
type faults struct {
	mu   sync.Mutex
	list [faultKinds]struct {
		text         string
		last, logged time.Time
	}
}

func (g *Group) fault(kind int, text string) {
	g.faults.mu.Lock()
	defer g.faults.mu.Unlock()
	f := &g.faults.list[kind]
	f.text, f.last = text, time.Now()
	if time.Since(f.logged) > time.Minute {
		f.logged = f.last
		g.Log.Error(text)
	}
}

// Faults gives what went wrong in the last 5 minutes, in plain words.
func (g *Group) Faults() []string {
	g.faults.mu.Lock()
	defer g.faults.mu.Unlock()
	var out []string
	for _, f := range g.faults.list[faultStore+1:] {
		if f.text != "" && time.Since(f.last) < faultLasts {
			out = append(out, f.text)
		}
	}
	return slices.Clip(out)
}
