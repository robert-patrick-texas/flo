package exporter

import "sync"

// maxQueued is how many bytes of packets may wait for all workers together. Above it nobody reads the socket: the kernel
// holds what comes, and counts what it must drop. One router may take half of it.
const maxQueued = 256 << 20

// usualSize is enough for a packet on a network of 1,500 bytes.
const usualSize = 2048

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

// cost is the memory that a packet takes: a small one has a whole buffer too.
func cost(length int) int { return max(length, usualSize) }

// take copies a packet. It waits while too many are on their way.
func (b *budget) take(data []byte, at int64, port uint16) *queued {
	size := cost(len(data))
	b.mu.Lock()
	for b.used > 0 && b.used+size > b.limit {
		b.free.Wait()
	}
	b.used += size
	b.mu.Unlock()
	q := b.pool.Get().(*queued)
	if cap(q.data) < len(data) {
		q.data = make([]byte, len(data))
	}
	q.data, q.at, q.port = q.data[:len(data)], at, port
	copy(q.data, data)
	return q
}

func (b *budget) give(q *queued) {
	b.mu.Lock()
	b.used -= cost(len(q.data))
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
