package servercount

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/spread"
)

// mostRecords is how many flow records one take has at most, but for a batch that has more itself: all of its rows must fit into the memory, as each
// partition gets them with one insert.
const mostRecords = 4_000_000

// mostBatches is how many new batches one look sees. The next look sees the rest.
const mostBatches = 100_000

// Tick counts the batches that are stored since the last call. It does nothing while many flows wait for the flow database, or while a day is put in
// place. It makes the job count-servers when the stored days are not counted by the servers of now.
func (c *Counter) Tick(ctx context.Context) error {
	db, err := c.o.Flows(ctx)
	if err != nil {
		return err
	}
	if mine, err := c.batches.try(ctx, db); !mine || err != nil {
		return err
	}
	defer c.batches.free()
	return c.batches.done(c.tick(ctx, db))
}

func (c *Counter) tick(ctx context.Context, db *chpool.Pool) error {
	all, err := states(ctx, db)
	if ch.IsErr(err, proto.ErrUnknownTable) {
		return nil // only flod makes tables: it has not begun since the update
	}
	f := c.ask(ctx)
	if err != nil || f.busy() {
		return err
	}
	by, err := c.rule(ctx)
	if err != nil {
		return err
	}
	if err := c.hole(ctx, db, all); err != nil {
		return err
	}
	if err := c.news(ctx, db, all, by, f); err != nil {
		return err
	}
	return c.want(ctx, db, all, by, f)
}

// hole looks for traffic that nobody counted and nobody can count any more: flo-worker was off, and the flow records of that time are gone. The servers
// are then counted from the end of that time on. Else it would show as no traffic.
func (c *Counter) hole(ctx context.Context, db *chpool.Pool, all map[uint16]*state) error {
	now, until := c.o.Clock.Now(), time.Time{}
	for _, s := range all {
		if s.until > 0 {
			until = model.Earlier(until, time.Unix(int64(s.until), 0))
		}
	}
	if until.IsZero() || now.Sub(until) <= query.LateAfter {
		return nil
	}
	_, since, err := storedDays(ctx, db, now)
	if err != nil || !until.Before(since) {
		return err
	}
	n, err := chdb.Number(ctx, db, fmt.Sprintf("SELECT count() AS n FROM (SELECT 1 FROM site_pair_1h WHERE time >= %d AND time < %d LIMIT 1)", until.Truncate(time.Hour).Unix(), since.Unix()))
	if err != nil || n == 0 {
		return err
	}
	return c.o.Servers.ServersCountedFrom(ctx, since)
}

// news counts what is new of every collector.
func (c *Counter) news(ctx context.Context, db *chpool.Pool, all map[uint16]*state, by *rule, f *flod) error {
	known, err := chdb.Numbers(ctx, db, "SELECT DISTINCT toUInt32(collector) AS n FROM collector_1m", quiet...) // each one measures each minute, and the records have no quick answer
	if err != nil {
		return err
	}
	for _, n := range known {
		if all[uint16(n)] == nil {
			all[uint16(n)] = &state{collector: uint16(n)}
		}
	}
	if err := c.ended(ctx, db, f); err != nil {
		return err
	}
	var errs []error
	for _, n := range slices.Sorted(maps.Keys(all)) {
		s := all[n]
		if s.version == 0 {
			err = c.start(ctx, db, s, f)
		} else {
			err = c.follow(ctx, db, s, by, f)
		}
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// start begins with a collector that was never counted. Its newest whole batch is the start: what is older is for the job count-servers.
func (c *Counter) start(ctx context.Context, db *chpool.Pool, s *state, f *flod) error {
	newest, err := chdb.Number(ctx, db, fmt.Sprintf("SELECT toUInt64(max(batch)) AS n FROM flow WHERE collector = %d", s.collector))
	if err != nil || newest == 0 {
		return err
	}
	s.batch = newest
	if !c.whole(f, s.collector, newest, newest) {
		s.batch--
	}
	s.taken = s.batch
	return c.write(ctx, db, s)
}

// follow counts the new batches of a collector.
func (c *Counter) follow(ctx context.Context, db *chpool.Pool, s *state, by *rule, f *flod) error {
	if err := c.finish(ctx, db, s, by); err != nil {
		return err
	}
	now := c.o.Clock.Now() // before the question: what is stored after it is not counted yet
	list, err := newBatches(ctx, db, s)
	if err != nil {
		return err
	}
	n := len(list)
	if n > 0 && !c.whole(f, s.collector, list[n-1].number, list[n-1].number) {
		n--
	}
	for begin := 0; begin < n; {
		end, sum := begin+1, list[begin].records
		for end < n && sum+list[end].records <= c.o.take {
			sum += list[end].records
			end++
		}
		if err := c.count(ctx, db, s, by, list[end-1].number); err != nil {
			return err
		}
		begin = end
	}
	if s.until != 0 {
		s.until = uint32(now.Unix())
		if n < len(list) || n == mostBatches { // its last batch is not counted, or there can be more than one look sees
			s.until = min(s.until, list[len(list)-1].stored)
		}
	}
	s.countedBy(by)
	return c.write(ctx, db, s)
}

// batch is one that is not counted yet.
type batch struct {
	number, records uint64
	stored          uint32
}

func newBatches(ctx context.Context, db *chpool.Pool, s *state) (out []batch, err error) {
	var n, records proto.ColUInt64
	var stored proto.ColUInt32
	err = db.Do(ctx, ch.Query{
		Body: fmt.Sprintf("SELECT batch, count() AS records, toUnixTimestamp(min(stored)) AS since FROM flow WHERE collector = %d AND batch > %d GROUP BY batch ORDER BY batch LIMIT %d", s.collector, s.batch, mostBatches), Settings: quiet,
		Result: proto.Results{{Name: "batch", Data: &n}, {Name: "records", Data: &records}, {Name: "since", Data: &stored}},
		OnResult: func(context.Context, proto.Block) error {
			for i := range n {
				out = append(out, batch{n[i], records[i], stored[i]})
			}
			return nil
		}})
	if err != nil {
		return nil, fmt.Errorf("the flow database does not say which batches are new: %w", err)
	}
	return out, nil
}

// finish ends what was stopped in the middle, with the very same batches. Whoever makes a day again calls it first: else a partition would have some
// of these batches, and nobody could tell which.
func (c *Counter) finish(ctx context.Context, db *chpool.Pool, s *state, by *rule) error {
	if s.taken == s.batch {
		return nil
	}
	return c.count(ctx, db, s, by, s.taken)
}

// count takes the batches from the last one that is counted up to another one.
func (c *Counter) count(ctx context.Context, db *chpool.Pool, s *state, by *rule, upTo uint64) error {
	sums, err := read(ctx, db, by, where(s.collector, s.batch, upTo), 0, 0, nil)
	if err != nil {
		return err
	}
	var fine, byHour []spread.Row[spread.Server]
	if len(sums) > 0 {
		fine, byHour = spread.ServerRows(sums...)
	}
	again := s.taken > s.batch
	s.countedBy(by)
	if len(fine) > 0 {
		oldest := slices.MinFunc(fine, func(a, b spread.Row[spread.Server]) int { return int(a.Key.Time) - int(b.Key.Time) }).Key.Time
		if again { // what is there already can be by other servers
			oldest = min(oldest, s.oldest)
		}
		s.taken, s.oldest = upTo, oldest
		if err := c.write(ctx, db, s); err != nil {
			return err
		}
		if err := c.store(ctx, db, again, chstore.ServerPieces("server_5m", fine, s.collector, upTo), chstore.ServerPieces("server_1h", byHour, s.collector, upTo)); err != nil {
			return err
		}
	}
	s.batch, s.taken, s.oldest = upTo, upTo, 0
	return c.write(ctx, db, s)
}

// store puts the pieces of each table one after the other, and the tables side by side.
func (c *Counter) store(ctx context.Context, db *chpool.Pool, ask bool, tables ...[]chstore.ServerPiece) error {
	errs := make([]error, len(tables))
	var all sync.WaitGroup
	for i, pieces := range tables {
		all.Go(func() {
			for _, p := range pieces {
				if errs[i] == nil {
					errs[i] = p.Store(ctx, db, p.Table(), c.batches.id(p.Table()), ask)
				}
			}
		})
	}
	all.Wait()
	return errors.Join(errs...)
}

// want makes the job count-servers when the stored days are not counted by the servers of now, or when the flow database lost flows and has them
// again. One waits or runs at most. After one that failed or was stopped, flo waits for an hour.
func (c *Counter) want(ctx context.Context, db *chpool.Pool, all map[uint16]*state, by *rule, f *flod) error {
	begun, stale := false, false
	for _, s := range all {
		begun, stale = begun || s.version > 0, stale || s.version > 0 && s.servers != by.mark
	}
	if !begun {
		return nil
	}
	if !stale && !c.noted { // the settings can come from a backup, and it has no flows: they do not know of a count that was done after it
		_, since, err := storedDays(ctx, db, c.o.Clock.Now())
		if err == nil {
			err = c.note(ctx, by, since)
		}
		if err != nil {
			return err
		}
	}
	var lost *time.Time
	if f != nil && f.Spool.Again != nil {
		lost = &f.Spool.Again.At
	}
	_, err := c.o.DB.Exec(ctx, `INSERT INTO job (kind, unique_key) SELECT $1, $1 WHERE ($2 OR $3::timestamptz IS NOT NULL AND NOT EXISTS (SELECT FROM job WHERE kind = $1 AND started_at > $3 AND state = 'done'))
		AND NOT EXISTS (SELECT FROM job WHERE kind = $1 AND state IN ('failed', 'cancelled') AND ended_at BETWEEN now() - interval '1 hour' AND now()) ON CONFLICT DO NOTHING`, Kind, stale, lost)
	return err
}
