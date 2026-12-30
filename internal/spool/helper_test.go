package spool

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/spread/madeup"
)

var ten = time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)

// memory is a flow database that remembers which batches it got. It behaves like package chstore: with ask it stores
// only what it does not have, and without ask it stores all, also twice.
type memory struct {
	mu       sync.Mutex
	flows    map[uint64]int   // by batch
	sums     map[uint64]int   // the same, of a summary
	came     map[uint64]int64 // when its first flow arrived
	health   int
	measures []model.Health
	order    []uint64
	away     bool
	fail     func(batch uint64) (before, after error) // after: it is stored, and the answer is lost
	slow     chan struct{}                            // not nil: each insert waits for a value
	disk     Disk
	untidy   error  // of each clean-up
	gone     uint64 // the days of the batches up to this one went early
}

var errAway = errors.New("the flow database does not answer")

func newMemory() *memory {
	return &memory{flows: map[uint64]int{}, sums: map[uint64]int{}, came: map[uint64]int64{}}
}

func (m *memory) Name() string { return "main" }

func (m *memory) set(change func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	change()
}

func (m *memory) highest() (n uint64) {
	for b := range m.flows {
		n = max(n, b)
	}
	return n
}

func (m *memory) Highest(_ context.Context, _ uint16, from uint64) (uint64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.away {
		return 0, errAway
	}
	if n := m.highest(); n >= from {
		return n, nil
	}
	return 0, nil
}

func (m *memory) Begin(context.Context, uint16) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.away {
		return errAway
	}
	return nil
}

func (m *memory) Has(_ context.Context, _ uint16, batch uint64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.highest()
	return h > 0 && h >= batch, nil
}

func (m *memory) Ends(_ context.Context, _ uint16, from uint64) ([]uint64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	last := from - 1
	for b := range m.sums {
		last = max(last, b)
	}
	return []uint64{max(from-1, m.highest()), last}, nil
}

func (m *memory) Lacks(_ context.Context, b *Batch) (bool, error) {
	ends, err := m.Ends(context.Background(), 0, 1)
	return len(b.Flows) > 0 && ends[1] < b.Number && b.Number > m.gone, err // it looks at the summary alone
}

func (m *memory) Gone(_ context.Context, b *Batch) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(b.Flows) > 0 && b.Number <= m.gone, nil
}

func (m *memory) Whose(_ context.Context, _ uint16, batch uint64, from, to int64) (mine, others bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	at := m.came[batch]
	there, inside := m.flows[batch] > 0, at >= from && at <= to
	return there && inside, there && !inside, nil
}

func (m *memory) Prepare(b *Batch) func(context.Context, bool) error {
	return func(ctx context.Context, ask bool) error {
		if m.slow != nil {
			select {
			case <-m.slow:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.away {
			return errAway
		}
		var after error
		if m.fail != nil {
			var before error
			if before, after = m.fail(b.Number); before != nil {
				return before
			}
		}
		if len(b.Flows) > 0 && (!ask || m.highest() < b.Number) {
			m.flows[b.Number] += len(b.Flows)
			m.came[b.Number] = b.Flows[0].Received
			m.order = append(m.order, b.Number)
		}
		if last := slices.Max(append(slices.Collect(maps.Keys(m.sums)), 0)); len(b.Flows) > 0 && (!ask || last < b.Number) {
			m.sums[b.Number] += len(b.Flows)
		}
		m.health += len(b.Health)
		m.measures = append(m.measures, b.Health...)
		return after
	}
}

func (m *memory) Tidy(context.Context) (Disk, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.disk, m.untidy
}

func (m *memory) stored() (n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, flows := range m.flows {
		n += flows
	}
	return n
}

func options(dir string, limits Limits, dbs ...Database) Options {
	clock := new(model.TestClock)
	clock.Set(ten)
	return Options{Directory: dir, Collector: 1, Databases: dbs, Settings: fake.Settings{}, Clock: clock, Log: slog.New(slog.DiscardHandler), Limits: func() Limits { return limits }}
}

func open(t *testing.T, o Options) *Spool {
	t.Helper()
	s, err := Open(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// run feeds the databases until stop is called. stop waits for the end.
func run(t *testing.T, s *Spool) (stop func()) {
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error)
	go func() { done <- s.Run(ctx) }()
	return func() {
		t.Helper()
		cancel()
		if err := <-done; err != nil {
			t.Errorf("the spool did not end well: %v", err)
		}
	}
}

// kill ends a spool as SIGKILL does: nothing is closed or written, and only the lock is gone.
func kill(s *Spool) { _ = s.lock.Close() }

func put(t *testing.T, s *Spool, seed uint64, n int) {
	t.Helper()
	if err := s.Put(t.Context(), madeup.Flows(seed, n, ten)); err != nil {
		t.Fatal(err)
	}
}

// onDisk is the size of all batches in the folder.
func onDisk(t *testing.T, s *Spool) (bytes int64) {
	t.Helper()
	for _, pattern := range []string{"*.batch", "*.open"} {
		files, err := filepath.Glob(filepath.Join(s.o.Directory, pattern))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			info, err := os.Stat(f)
			if err != nil {
				t.Fatal(err)
			}
			bytes += info.Size()
		}
	}
	return bytes
}
