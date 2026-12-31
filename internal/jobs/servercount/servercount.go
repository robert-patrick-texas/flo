// Package servercount counts the traffic of the enterprise servers (docs/DECISIONS.md, D-72). It reads the stored flow records, finds the server of
// each end with internal/servers, spreads the amounts with internal/spread, and writes server_5m and server_1h. flod knows nothing of it.
// contract/clickhouse/0505_servers.sql has the tables, and says how a question joins them with the records.
//
// There are two ways, and a batch counts once in both:
//   - Tick counts the new batches, each minute (take.go). It writes down which ones it takes before the first insert. After a stop it takes the very
//     same ones, and asks each partition whether it has them;
//   - a day again, from its records (day.go): the job count-servers when a server changed, and a correction of stored flows. It fills tables beside
//     the real ones with the batches that Tick has counted, and puts each in place in one step: server_5m after each day, and server_1h once, after
//     the last day.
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
)

// Options say what a Counter works with.
type Options struct {
	Flows     func(context.Context) (*chpool.Pool, error)
	DB        *pgxpool.Pool // where the jobs are
	Servers   Servers
	Collector control.Collector // nil: no flod is at work, and each batch is stored whole, as in the demo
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

// Every is how often flo-worker calls Tick.
const Every = time.Minute

// Counter counts for one flow database.
type Counter struct {
	o             Options
	batches, days *lock

	job   *rule // by which count-servers counts now, with the lock batches. New batches follow it too: else some would stay by others when a change is taken back
	noted bool  // the settings know that the stored days are counted. With the lock batches
}

// New makes a Counter.
func New(o Options) *Counter {
	if o.poll == 0 {
		o.poll = 10 * time.Second
	}
	if o.take == 0 {
		o.take = mostRecords
	}
	return &Counter{o: o, batches: newLock("batches", o.step), days: newLock("days", o.step)}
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

// rule is a table of the servers with its mark.
type rule struct {
	*servers.Table
	mark uint64
	none bool // there is no server, so no record needs to be read
}

func newRule(t *servers.Table) *rule { return &rule{t, t.Mark(), len(t.Servers()) == 0} }

// rule gives the servers to count by. The caller has the lock batches.
func (c *Counter) rule(ctx context.Context) (*rule, error) {
	if c.job != nil {
		return c.job, nil
	}
	t, _, err := c.o.Servers.Servers(ctx)
	if err != nil {
		return nil, err
	}
	return newRule(t), nil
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
