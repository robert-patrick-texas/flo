package api

import (
	"sync"
	"time"
)

// recent remembers what came in the past while, and no more than most of them.
type recent[K comparable] struct {
	now   func() time.Time
	while time.Duration
	most  int
	mu    sync.Mutex
	last  map[K]time.Time
}

func newRecent[K comparable](now func() time.Time, while time.Duration, most int) *recent[K] {
	return &recent[K]{now: now, while: while, most: most, last: map[K]time.Time{}}
}

func (r *recent[K]) holds(key K) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	at, ok := r.last[key]
	return ok && r.now().Sub(at) < r.while
}

// fresh says that a key did not come in that while, and remembers it.
func (r *recent[K]) fresh(key K) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	if at, ok := r.last[key]; ok && now.Sub(at) < r.while {
		return false
	}
	if len(r.last) >= r.most {
		clear(r.last) // a few come twice then
	}
	r.last[key] = now
	return true
}

// again says that a key came in the last while before now, and begins that time again.
func (r *recent[K]) again(key K, while time.Duration) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	at, ok := r.last[key]
	if !ok && len(r.last) >= r.most {
		clear(r.last)
	}
	r.last[key] = now
	return ok && now.Sub(at) < while
}

func (r *recent[K]) forget(key K) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.last, key)
}
