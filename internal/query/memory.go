package query

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/ClickHouse/ch-go/proto"
)

// memory keeps what the database said of coverage. All panels of a page ask for the same within a second, and so do people who look at
// the same page: the first one asks, and the others wait for that answer or find it here.
//
// It never gives an old answer. An answer counts only for the version of the tables that the question itself read a moment ago: see
// version. The text of the SQL and its values are the rest of the key, and they hold all else that an answer depends on: the period, the
// sites, the routers and the steps.
type memory struct {
	mu   sync.Mutex
	said map[string]*said
}

// said is one answer, or one that is on its way.
type said struct {
	done    chan struct{} // closed when rows and err are there
	rows    any           // a slice that nobody changes
	err     error
	since   time.Time
	waiting int
	stop    context.CancelFunc
}

const (
	maxSaid = 500 // answers of a few hundred short rows at most
	saidFor = time.Minute
)

// version names what the tables of coverage hold now. ClickHouse never changes a part: an insert, a correction, a rebuild, a removal and
// a merge all give parts with other names. So the same names mean the same rows. The database knows them without reading a row.
type version string

func (q *Querier) version(ctx context.Context) (version, error) {
	var parts []string
	for _, table := range []string{"coverage_1m", "router_1m", "collector_1m", "router_state"} {
		parts = append(parts, "SELECT '"+table+"' AS name, _part AS part, count() AS n FROM "+table+" GROUP BY part")
	}
	var all proto.ColStr
	var v version
	err := q.ask(ctx, "SELECT hex(sipHash128(arraySort(groupArray((name, part, n))))) AS v FROM ("+strings.Join(parts, " UNION ALL ")+")", &args{}, proto.Results{{Name: "v", Data: &all}}, func(int) error {
		v = version(all.Row(0))
		return nil
	})
	return v, err
}

// remembered runs a SELECT on the tables of coverage, as rowsBy does, or gives what it said for the same version. The rows belong to
// everybody: read them only. Without a version it asks at any rate.
func remembered[T any](ctx context.Context, q *Querier, v version, sql string, a *args) ([]T, error) {
	if v == "" {
		return rowsBy[T](ctx, q, sql, a)
	}
	key := string(v) + "\n" + sql
	for _, p := range a.list {
		key += "\n" + p.Value
	}
	x := q.memory.enter(ctx, key, q.o.Limits().Timeout, func(ctx context.Context) (any, error) { return rowsBy[T](ctx, q, sql, a) })
	defer q.memory.leave(key, x)
	select {
	case <-x.done:
		rows, _ := x.rows.([]T)
		return rows, x.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// enter gives the answer for a key, and asks for it when nobody did. The work goes on when the one who began it leaves, as long as
// somebody waits. A fault is told to those who wait, and is not kept.
func (m *memory) enter(ctx context.Context, key string, limit time.Duration, ask func(context.Context) (any, error)) *said {
	m.mu.Lock()
	defer m.mu.Unlock()
	if x := m.said[key]; x != nil && time.Since(x.since) < saidFor {
		x.waiting++
		return x
	}
	m.makeRoom()
	run, stop := context.WithTimeout(context.WithoutCancel(ctx), limit)
	x := &said{done: make(chan struct{}), since: time.Now(), waiting: 1, stop: stop}
	m.said[key] = x
	go func() {
		defer stop()
		rows, err := ask(run)
		m.mu.Lock()
		defer m.mu.Unlock()
		if x.rows, x.err = rows, err; err != nil {
			m.forget(key, x)
		}
		close(x.done)
	}()
	return x
}

// leave is called once by each who entered. When nobody waits any more, the work stops.
func (m *memory) leave(key string, x *said) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if x.waiting--; x.waiting > 0 {
		return
	}
	select {
	case <-x.done:
	default:
		x.stop()
		m.forget(key, x)
	}
}

func (m *memory) forget(key string, x *said) {
	if m.said[key] == x {
		delete(m.said, key)
	}
}

// makeRoom removes what is too old, and the oldest answer when there are too many.
func (m *memory) makeRoom() {
	if m.said == nil {
		m.said = map[string]*said{}
	}
	oldest := ""
	for key, x := range m.said {
		if time.Since(x.since) >= saidFor {
			delete(m.said, key)
		} else if oldest == "" || x.since.Before(m.said[oldest].since) {
			oldest = key
		}
	}
	if len(m.said) >= maxSaid {
		delete(m.said, oldest)
	}
}
