// Package chstore writes to the flow database, ClickHouse: the flow records and their summaries, each batch once, the
// measures of the routers, and the counters of interfaces. It also removes what is too old. The rules stand in
// contract/clickhouse/0001_flow.sql.
//
// How each batch is stored once: an insert holds the rows of one table and one partition, so it makes one part, and
// ClickHouse stores all of it or nothing. After any error the store asks each table and partition whether it has a row
// of this batch or a later one, and sends only what is missing. That is right only because the batches come in order,
// and because Begin waits for the inserts whose answer was lost.
package chstore

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/migrate"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spool"
)

// Options say where the database is, and what the store needs to know.
type Options struct {
	chdb.Options
	Name  string      // of the feed: it stands in flo spool status
	Keep  func() Keep // the options in force now
	Clock model.Clock
	// WithoutTables leaves the tables as they are. Only flod makes and changes those of the real network: flo-worker sets this.
	WithoutTables bool
}

// Rights are what the user of flod and flo-worker needs beside those on its own database. flo setup gives them, and so does each update.
var Rights = []string{"SELECT ON system.parts", "SELECT ON system.disks", "SELECT ON system.processes", "SELECT ON system.detached_parts"}

// ReaderRights are what the user of flo-api needs beside reading its own databases: the list of parts says what is new, in a fifth of the time that
// asking each table takes. ClickHouse shows him only the parts of tables that he may read. Without the right, every answer is the same and slower.
var ReaderRights = []string{"SELECT ON system.parts"}

// Keep says how many days each kind of data stays, and how much space the flow data may take: see Limit.
type Keep struct {
	Flows, Minutes, Hours, RangeHours, Health int
	Pairs                                     int // 0: Host pairs are turned off, and none stay
	PairPercent                               int // the most that Host pairs take of the disk
	DiskPercent                               int
	DiskFree, MaxSize                         uint64 // in bytes. 0: no such limit
	Beside                                    string // the other flow database of flo, whose data counts against MaxSize too
	Apart                                     int    // the percentage that this store stays below each limit: the demo, whose data goes before the real one
}

// KeepFrom reads the options retention.*.
func KeepFrom(c *config.Config) Keep {
	return Keep{Flows: c.Int("retention.flow_days"), Minutes: c.Int("retention.minute_days"), Hours: c.Int("retention.hour_days"),
		RangeHours: c.Int("retention.range_hour_days"), Health: c.Int("retention.health_days"), Pairs: c.Int("retention.pair_days"), PairPercent: c.Int("retention.pair_percent"), DiskPercent: c.Int("retention.disk_percent"),
		DiskFree: uint64(c.Size("retention.disk_free")), MaxSize: uint64(c.Size("retention.max_size")), Beside: c.Text("clickhouse.demo_database")}
}

// Store is a spool.Database and a model.CounterSink.
type Store struct {
	o Options

	mu   sync.Mutex
	pool *chpool.Pool // nil: the next call connects

	least uint64 // see leastShare
}

// New makes a store. It connects at the first call: flod collects also while the database is away.
func New(o Options) *Store {
	o.Conns = int32(len(tables)) + 4 // one for each table of a batch, and some for questions
	return &Store{o: o, least: leastShare}
}

func (s *Store) Name() string { return s.o.Name }

// Close ends the connections.
func (s *Store) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pool != nil {
		s.pool.Close()
		s.pool = nil
	}
}

// db gives the connections. The first time, it brings the tables to the form of this version.
func (s *Store) db(ctx context.Context) (*chpool.Pool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pool != nil {
		return s.pool, nil
	}
	pool, err := chdb.Open(ctx, s.o.Options)
	if err != nil {
		return nil, err
	}
	if !s.o.WithoutTables {
		_, err := migrate.ClickHouse(ctx, pool, contract.ClickHouse)
		if err == nil {
			err = chdb.Exec(ctx, pool, olderDays)
		}
		if err != nil {
			pool.Close()
			return nil, err
		}
	}
	s.pool = pool
	return pool, nil
}

func number(name string, n uint64) proto.Parameter {
	return proto.Parameter{Key: name, Value: "'" + strconv.FormatUint(n, 10) + "'"}
}

// counts hold how far flo-worker has counted a collector. A batch below that is never counted, so no new one may take such a number.
var counts = []string{"server_counted", "counted"}

// Highest gives the highest batch number of a collector in any table, if it is from or higher, else 0.
func (s *Store) Highest(ctx context.Context, collector uint16, from uint64) (uint64, error) {
	db, err := s.db(ctx)
	if err != nil {
		return 0, err
	}
	names := slices.Clone(counts)
	for _, t := range tables {
		names = append(names, t.name)
	}
	most := uint64(0)
	for _, name := range names {
		n, err := highest(ctx, db, name, collector, from)
		if err != nil {
			return 0, err
		}
		most = max(most, n)
	}
	return most, nil
}

// Has says whether the table of flow records has this batch or a later one.
func (s *Store) Has(ctx context.Context, collector uint16, batch uint64) (bool, error) {
	db, err := s.db(ctx)
	if err != nil {
		return false, err
	}
	return has(ctx, db, "flow", "1", collector, batch)
}

// Ends gives the highest batch number in each table. See spool.Database.
func (s *Store) Ends(ctx context.Context, collector uint16, from uint64) ([]uint64, error) {
	db, err := s.db(ctx)
	if err != nil {
		return nil, err
	}
	var out []uint64
	for _, t := range tables {
		if t.apart {
			continue
		}
		n, err := highest(ctx, db, t.name, collector, from)
		if err != nil {
			return nil, err
		}
		out = append(out, max(n, from-1))
	}
	return out, nil
}

func highest(ctx context.Context, db *chpool.Pool, table string, collector uint16, from uint64) (uint64, error) {
	n, err := chdb.Number(ctx, db, "SELECT toUInt64(max(batch)) AS n FROM "+table+" WHERE collector = {collector:UInt16} AND batch >= {from:UInt64}",
		number("collector", uint64(collector)), number("from", from))
	if err != nil {
		return 0, fmt.Errorf("the highest batch number of %s: %w", table, err)
	}
	return n, nil
}

// Lacks asks each partition of the summaries that gets rows of a batch, but for those that went early. The table of flow records has them:
// Has says so. See spool.Database.
func (s *Store) Lacks(ctx context.Context, b *spool.Batch) (bool, error) {
	db, err := s.db(ctx)
	if err != nil {
		return false, err
	}
	gone, err := s.removedParts(ctx, db)
	if err != nil {
		return false, err
	}
	for _, list := range pieces(b) {
		for _, p := range list {
			if p.table.name == "flow" || gone.parts[p.table.name][p.partition] {
				continue
			}
			if there, err := has(ctx, db, p.table.name, p.table.where(p.partition), b.Collector, b.Number); !there || err != nil {
				return err == nil, err
			}
		}
	}
	return false, nil
}

// Gone says whether all flows of a batch are of days that went early. See spool.Database.
func (s *Store) Gone(ctx context.Context, b *spool.Batch) (bool, error) {
	db, err := s.db(ctx)
	if err != nil {
		return false, err
	}
	gone, err := s.removedParts(ctx, db)
	stays := func(f model.Flow) bool {
		ms, _ := f.Span()
		return !gone.parts["flow"][named("flow").partition(uint32(ms/1000))]
	}
	return err == nil && len(b.Flows) > 0 && !slices.ContainsFunc(b.Flows, stays), err
}

// Whose says which flows have a batch number. See spool.Database.
func (s *Store) Whose(ctx context.Context, collector uint16, batch uint64, from, to int64) (mine, others bool, err error) {
	db, err := s.db(ctx)
	if err != nil {
		return false, false, err
	}
	const with = "SELECT count() AS n FROM flow WHERE collector = {collector:UInt16} AND batch = {batch:UInt64}"
	all, err := chdb.Number(ctx, db, with, number("collector", uint64(collector)), number("batch", batch))
	if err != nil {
		return false, false, err
	}
	if all == 0 { // days go in their order: with an older day, or this one, still there, it was never stored
		own, _, err := partitions(ctx, db, "")
		day := named("flow").partition(uint32(from / 1000))
		for p := range own["flow"] {
			if p <= day {
				return false, false, err
			}
		}
		return true, false, err
	}
	n, err := chdb.Number(ctx, db, with+" AND toUnixTimestamp64Milli(received) BETWEEN {from:UInt64} AND {to:UInt64}",
		number("collector", uint64(collector)), number("batch", batch), number("from", uint64(from)), number("to", uint64(to)))
	return n > 0, n == 0, err
}

func has(ctx context.Context, db *chpool.Pool, table, where string, collector uint16, batch uint64) (bool, error) {
	n, err := chdb.Number(ctx, db, "SELECT count() AS n FROM (SELECT 1 FROM "+table+" WHERE "+where+" AND collector = {collector:UInt16} AND batch >= {batch:UInt64} LIMIT 1)",
		number("collector", uint64(collector)), number("batch", batch))
	return n > 0, err
}

// queryName begins the ID of each insert of a collector, so that Begin finds those that still run.
func (s *Store) queryName(collector uint16) string {
	return fmt.Sprintf("flod-%s-%d-", s.o.Database, collector)
}

// Begin connects again, and waits until no insert of this collector runs any more. The old connections are gone, and
// the server may not have seen it yet: an insert that had all its rows still ends well, after a question that did not
// see them.
func (s *Store) Begin(ctx context.Context, collector uint16) error {
	s.Close()
	db, err := s.db(ctx)
	if err != nil {
		return err
	}
	return EndQueries(ctx, db, s.queryName(collector))
}

// EndQueries stops the queries of this user in this database whose ID begins with a name, and waits until none runs. Who has lost an answer calls it before it asks
// what is stored: a statement that still runs may end well after that.
func EndQueries(ctx context.Context, db *chpool.Pool, begins string) error {
	const mine = " WHERE startsWith(query_id, {name:String}) AND user = currentUser() AND current_database = currentDatabase()" // the demo has a database of its own
	name := proto.Parameter{Key: "name", Value: "'" + begins + "'"}
	for {
		if err := chdb.Exec(ctx, db, "KILL QUERY"+mine+" ASYNC FORMAT Null", name); err != nil {
			return fmt.Errorf("the inserts that still run cannot be stopped: %w", err)
		}
		n, err := chdb.Number(ctx, db, "SELECT count() AS n FROM system.processes"+mine, name)
		if err != nil {
			return err
		}
		if n == 0 {
			return nil
		}
		select {
		case <-time.After(100 * time.Millisecond):
		case <-ctx.Done():
			return fmt.Errorf("%d inserts still run in the flow database: %w", n, ctx.Err())
		}
	}
}
