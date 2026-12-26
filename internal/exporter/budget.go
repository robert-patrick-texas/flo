package exporter

import "sync"

// maxQueued is how many bytes of packets may wait for all workers together. Above it nobody reads the socket: the kernel
// holds what comes, and counts what it must drop.
const maxQueued = 256 << 20

// usualSize is enough for a packet on a network of 1,500 bytes.
const usualSize = 2048

// queued is a packet on its way to a worker, or a wish for the state of the router as it is then.
type queued struct {
	data []byte
	at   int64 // ms
	save chan<- routerState
}

// budget limits the memory of waiting packets.
type budget struct {
	limit int
	pool  sync.Pool

	mu   sync.Mutex
	free sync.Cond
	used int
}

func newBudget(limit int) *budget {
	b := &budget{limit: limit, pool: sync.Pool{New: func() any { return &queued{data: make([]byte, usualSize)} }}}
	b.free.L = &b.mu
	return b
}

// take copies a packet. It waits while too many are on their way.
func (b *budget) take(data []byte, at int64) *queued {
	b.mu.Lock()
	for b.used > 0 && b.used+len(data) > b.limit {
		b.free.Wait()
	}
	b.used += len(data)
	b.mu.Unlock()
	q := b.pool.Get().(*queued)
	if cap(q.data) < len(data) {
		q.data = make([]byte, len(data))
	}
	q.data, q.at = q.data[:len(data)], at
	copy(q.data, data)
	return q
}

func (b *budget) give(q *queued) {
	b.mu.Lock()
	b.used -= len(q.data)
	b.mu.Unlock()
	b.free.Broadcast()
	if cap(q.data) == usualSize {
		b.pool.Put(q)
	}
}

// idle waits until every packet is done.
func (b *budget) idle() {
	b.mu.Lock()
	for b.used > 0 {
		b.free.Wait()
	}
	b.mu.Unlock()
}
