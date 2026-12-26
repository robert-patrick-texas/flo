package exporter

import (
	"sync"

	"github.com/robert-patrick-texas/flo/internal/decode"
)

// queued is a packet on its way to a worker, or a wish that the worker meets in its turn.
type queued struct {
	data []byte
	at   int64  // ms
	port uint16 // that the router sent from

	save  chan<- routerState // give the state of the router as it is then
	renew *renewal           // begin again: another box sends from now on
}

// renewal is what is known of the new box.
type renewal struct{ templates []*decode.Template }

// queue holds the packets of one router until its worker reads them. After a restart the kernel gives in moments what
// came in seconds, so it has room for half of all that may wait. It takes memory only for what is in it.
type queue struct {
	limit int           // bytes
	more  chan struct{} // one signal is enough: the worker takes all at once

	mu     sync.Mutex
	list   []*queued
	used   int
	closed bool
}

func newQueue(limit int) *queue { return &queue{limit: limit, more: make(chan struct{}, 1)} }

// put adds a packet. It says no when the queue is full or closed. A wish has no size.
func (q *queue) put(x *queued) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	size := 0
	if x.data != nil {
		size = cost(len(x.data))
	}
	if q.closed || (size > 0 && q.used+size > q.limit) {
		return false
	}
	q.used += size
	q.list = append(q.list, x)
	q.signal()
	return true
}

func (q *queue) signal() {
	select {
	case q.more <- struct{}{}:
	default:
	}
}

// take gives all that waits, and whether that was the end. It uses the list before again.
func (q *queue) take(before []*queued) (list []*queued, end bool) {
	clear(before)
	if cap(before) > 4096 {
		before = nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	list, q.list = q.list, before[:0]
	return list, q.closed
}

// done makes room again, after a packet was read.
func (q *queue) done(x *queued) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.used -= cost(len(x.data))
}

func (q *queue) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
	q.signal()
}
