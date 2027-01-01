// Package servercount counts what flod does not know, from the stored flow records: the traffic of the enterprise servers (docs/DECISIONS.md, D-72),
// who talked to whom by the hour (D-80), and the outside of VPNs and partners (D-81). Each of the three is a kind (kinds.go): it has a rule that says
// which rows a record gives, tables of its own, and a state that says how far it is (internal/tally). contract/clickhouse/0505_servers.sql and
// 0506_pairs.sql have the tables, and say how a question joins them with the records. All else is here once, for all kinds.
//
// There are two ways, and a batch counts once in both:
//   - Tick counts the new batches, each minute (take.go). It reads each one once, for all kinds. It writes down which ones it takes before the first
//     insert. After a stop it takes the very same ones, and asks each partition whether it has them;
//   - a day again, from its records (day.go): the job of a kind when its rule changed, and a correction of stored flows. It fills tables beside
//     the real ones with the batches that Tick has counted, and puts each in place in one step: the fine table after each day, and the one by the
//     hour once, after the last day.
//
// Two locks keep them apart. batches is for whoever changes the real tables, and days for whoever fills the tables beside them. Who needs both
// takes days first. Nothing long runs with batches: no new batch counts in that time.
//
// One flo-worker runs. After a kill the next one first ends what the old one left at work in the flow database (settle).
package servercount

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/servers"
	"github.com/robert-patrick-texas/flo/internal/tunnels"
)

// Options say what a Counter works with.
type Options struct {
	Flows     func(context.Context) (*chpool.Pool, error)
	DB        *pgxpool.Pool // where the jobs are
	Servers   Servers
	Tunnels   func(context.Context) (*tunnels.Table, error) // by the newest settings. TunnelsOf has it
	Keep      func() chstore.Keep                           // Pairs and PairPercent of it: 0 days turn Host pairs off
	Collector control.Collector                             // nil: no flod is at work, and each batch is stored whole, as in the demo
	Clock     model.Clock

	poll time.Duration // between two looks at a flod that has much to do. 0: 10 seconds
	take uint64        // see mostRecords. A test takes fewer
	step func(string)  // a test stops the work before any statement that writes, and before a lock. It gets the statement, or the table of an insert
}

// Servers is what the counting needs of the settings. Package settings has it.
type Servers interface {
	Servers(context.Context) (*servers.Table, uint64, error)
	ServersCounted(ctx context.Context, by *servers.Table, since time.Time) error
	ServersCountedFrom(ctx context.Context, since time.Time) error
}

// TunnelsOf gives Options.Tunnels of a settings store. It asks for the newest settings: right after a start there are none yet, and that is not the same
// as no tunnel.
func TunnelsOf(s interface {
	Refresh(context.Context) error
	Current() *model.Settings
}) func(context.Context) (*tunnels.Table, error) {
	return func(ctx context.Context) (*tunnels.Table, error) {
		if err := s.Refresh(ctx); err != nil {
			return nil, err
		}
		return s.Current().Tunnels()
	}
}

// Every is how often flo-worker calls Tick.
const Every = time.Minute

// Counter counts for one flow database.
type Counter struct {
	o             Options
	kinds         []*kind
	batches, days *lock
}

// New makes a Counter.
func New(o Options) *Counter {
	if o.poll == 0 {
		o.poll = 10 * time.Second
	}
	if o.take == 0 {
		o.take = mostRecords
	}
	return &Counter{o: o, kinds: kindsOf(&o), batches: newLock("batches", o.step), days: newLock("days", o.step)}
}

// lock is a mutex that a stop does not wait for, with what its owner has at work in the flow database.
type lock struct {
	taken  chan struct{}
	begins string       // of the ID of each statement
	unsure bool         // one may still run whose answer was lost. With the lock
	step   func(string) // see Options
}

// newLock is not sure: a flo-worker that was killed may have left something.
func newLock(name string, step func(string)) *lock {
	return &lock{taken: make(chan struct{}, 1), begins: "flo-servers-" + name + "-", unsure: true, step: step}
}

// take waits for the lock, and ends what an earlier owner left at work.
func (l *lock) take(ctx context.Context, db *chpool.Pool) error {
	l.does("")
	select {
	case l.taken <- struct{}{}:
	case <-ctx.Done():
		return context.Cause(ctx)
	}
	return l.settle(ctx, db)
}

// try is take, but it does not wait for another owner.
func (l *lock) try(ctx context.Context, db *chpool.Pool) (bool, error) {
	select {
	case l.taken <- struct{}{}:
		return true, l.settle(ctx, db)
	default:
		return false, nil
	}
}

func (l *lock) settle(ctx context.Context, db *chpool.Pool) error {
	if l.unsure {
		if err := chstore.EndQueries(ctx, db, l.begins); err != nil {
			l.free()
			return err
		}
		l.unsure = false
	}
	return nil
}

func (l *lock) free() { <-l.taken }

// id is new each time: ClickHouse refuses a second query with the ID of one that runs.
func (l *lock) id(sql string) string {
	l.does(sql)
	return l.begins + rand.Text()
}

func (l *lock) does(what string) {
	if l.step != nil {
		l.step(what)
	}
}

// done remembers an error of the owner.
func (l *lock) done(err error) error {
	l.unsure = l.unsure || err != nil
	return err
}

// exec runs a statement that writes.
func (l *lock) exec(ctx context.Context, db *chpool.Pool, sql string) error {
	return db.Do(ctx, ch.Query{Body: sql, QueryID: l.id(sql), Settings: quiet})
}

// quiet lets the collector and the questions of people go first.
var quiet = []ch.Setting{ch.SettingInt("priority", 10), ch.SettingInt("max_threads", 4), ch.SettingInt("max_bytes_before_external_group_by", 4<<30), ch.SettingInt("max_table_size_to_drop", 0), ch.SettingInt("max_partition_size_to_drop", 0)}

// flod is what the collector says of itself.
type flod struct {
	*control.Status
	stored uint64   // all batches of this collector up to this one are stored whole
	gone   []uint32 // the collectors whose last batch is whole, because nobody has more of it. See ended
}

// ask gives nil when the collector does not answer: then it stores nothing now, or nobody knows.
func (c *Counter) ask(ctx context.Context) *flod {
	if c.o.Collector == nil {
		return nil
	}
	ctx, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	s, err := c.o.Collector.Status(ctx)
	if err != nil {
		return nil
	}
	out := &flod{Status: s}
	for i, f := range s.Spool.Databases {
		if i == 0 || f.Stored < out.stored {
			out.stored = f.Stored
		}
	}
	return out
}

// busy says that many flows wait for the flow database: they go first.
func (f *flod) busy() bool { return f != nil && f.Spool.Limit > 0 && f.Spool.Bytes > f.Spool.Limit/4 }

// whole says that a batch is stored whole. Batches are stored in their order. So only the newest one can be there in part, and flod knows of that one.
func (c *Counter) whole(f *flod, collector uint16, batch, newest uint64) bool {
	return batch < newest || c.o.Collector == nil || f != nil && (f.Collector == collector && batch <= f.stored || slices.Contains(f.gone, uint32(collector)))
}

// ended looks for collectors that measured nothing for a day before the last measure of the one that flod names now: node.collector has changed, or
// their server is gone. No later batch says then that their last one is whole. flod sends what waits of an old number before its own.
func (c *Counter) ended(ctx context.Context, db *chpool.Pool, f *flod) (err error) {
	if f != nil {
		now := c.o.Clock.Now().Unix()
		f.gone, err = chdb.Numbers(ctx, db, fmt.Sprintf(`SELECT toUInt32(collector) AS n FROM collector_1m WHERE time <= %d GROUP BY n
			HAVING max(time) + 86400 < (SELECT max(time) FROM collector_1m WHERE collector = %d AND time <= %d)`, now, f.Collector, now), quiet...)
	}
	return err
}

func where(collector uint16, above, upTo uint64) string {
	return fmt.Sprintf("collector = %d AND batch > %d AND batch <= %d", collector, above, upTo)
}
