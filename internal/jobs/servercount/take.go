package servercount

import (
	"cmp"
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
	"github.com/robert-patrick-texas/flo/internal/tally"
)

// mostRecords is how many flow records one take has at most, but for a batch that has more itself: all of its rows must fit into the memory, as each
// partition gets them with one insert. Nearly each record can be a host pair of its own, and flo-worker has 8 GB for all that it does.
const mostRecords = 2_000_000

// mostBatches is how many new batches one look sees. The next look sees the rest.
const mostBatches = 100_000

// Tick counts the batches that are stored since the last call. It does nothing while many flows wait for the flow database, or while a day is put in
// place. It makes the job of a kind when its stored days are not counted by the rule of now.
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
	f := c.ask(ctx)
	if f.busy() {
		return nil
	}
	var looks []*look
	var errs []error // one kind does not stop the others
	for _, k := range c.kinds {
		x, err := c.look(ctx, db, k)
		if err == nil && x != nil {
			if err = c.hole(ctx, db, x); err == nil { // else it is not counted either: the next look would not find the hole again
				looks = append(looks, x)
			}
		}
		errs = append(errs, err)
	}
	errs = append(errs, c.news(ctx, db, looks, f))
	for _, x := range looks {
		errs = append(errs, c.want(ctx, db, x, f))
	}
	return errors.Join(errs...)
}

// hole looks for traffic that nobody counted and nobody can count any more: flo-worker was off, and the flow records of that time are gone. The kind
// is then counted from the end of that time on. Else it would show as no traffic.
func (c *Counter) hole(ctx context.Context, db *chpool.Pool, x *look) error {
	now, until := c.o.Clock.Now(), time.Time{}
	for _, s := range x.all {
		if s.Until > 0 {
			until = model.Earlier(until, time.Unix(int64(s.Until), 0))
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
	return x.later(ctx, db, since)
}

// news counts what is new of every collector.
func (c *Counter) news(ctx context.Context, db *chpool.Pool, looks []*look, f *flod) error {
	if len(looks) == 0 {
		return nil
	}
	known, err := chdb.Numbers(ctx, db, "SELECT DISTINCT toUInt32(collector) AS n FROM collector_1m", quiet...) // each one measures each minute, and the records have no quick answer
	if err != nil {
		return err
	}
	byCollector := map[uint16][]*line{}
	for _, x := range looks {
		for _, n := range known {
			if x.all[uint16(n)] == nil {
				x.all[uint16(n)] = &tally.State{Collector: uint16(n)}
			}
		}
		for n, s := range x.all {
			byCollector[n] = append(byCollector[n], &line{x, s})
		}
	}
	if err := c.ended(ctx, db, f); err != nil {
		return err
	}
	var errs []error
	for _, n := range slices.Sorted(maps.Keys(byCollector)) {
		var first, more []*line
		for _, l := range byCollector[n] {
			if l.New() {
				first = append(first, l)
			} else {
				more = append(more, l)
			}
		}
		errs = append(errs, c.start(ctx, db, n, first, f), c.follow(ctx, db, n, more, f))
	}
	return errors.Join(errs...)
}

// start begins with a collector that was never counted. Its newest whole batch is the start: what is older is for the job of the kind.
func (c *Counter) start(ctx context.Context, db *chpool.Pool, collector uint16, lines []*line, f *flod) error {
	if len(lines) == 0 {
		return nil
	}
	newest, err := chdb.Number(ctx, db, fmt.Sprintf("SELECT toUInt64(max(batch)) AS n FROM flow WHERE collector = %d", collector))
	if err != nil || newest == 0 {
		return err
	}
	if !c.whole(f, collector, newest, newest) {
		newest--
	}
	var errs []error
	for _, l := range lines {
		l.Batch, l.Taken = newest, newest
		errs = append(errs, c.write(ctx, db, l.kind, l.State))
	}
	return errors.Join(errs...)
}

// follow counts the new batches of a collector. A line that fails waits for the next look, and the others go on.
func (c *Counter) follow(ctx context.Context, db *chpool.Pool, collector uint16, lines []*line, f *flod) error {
	var errs []error
	lines = slices.DeleteFunc(lines, func(l *line) bool {
		err := c.finish(ctx, db, l)
		errs = append(errs, err)
		return err != nil
	})
	if len(lines) == 0 {
		return errors.Join(errs...)
	}
	now := c.o.Clock.Now() // before the question: what is stored after it is not counted yet
	counted := slices.MinFunc(lines, func(a, b *line) int { return cmp.Compare(a.Batch, b.Batch) }).Batch
	list, err := newBatches(ctx, db, collector, counted)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	n := len(list)
	if n > 0 && !c.whole(f, collector, list[n-1].number, list[n-1].number) {
		n--
	}
	for begin := 0; begin < n; {
		end, sum := begin+1, list[begin].records
		for end < n && sum+list[end].records <= c.o.take {
			sum += list[end].records
			end++
		}
		upTo := list[end-1].number
		errs = append(errs, c.count(ctx, db, lines, upTo))
		lines = slices.DeleteFunc(lines, func(l *line) bool { return l.Batch < upTo })
		begin = end
	}
	var last batch
	if len(list) > 0 {
		last = list[len(list)-1]
	}
	for _, l := range lines {
		switch {
		case l.Until == 0:
		case l.Batch >= last.number && len(list) < mostBatches:
			l.Until = uint32(now.Unix())
		case l.Batch <= last.number: // its last batch is not counted, or there can be more than one look sees
			l.Until = min(uint32(now.Unix()), last.stored)
		} // else another line is so far behind that this look does not see what is new for this one
		countedBy(l.State, l.by)
		errs = append(errs, c.write(ctx, db, l.kind, l.State))
	}
	return errors.Join(errs...)
}

// batch is one that is not counted yet.
type batch struct {
	number, records uint64
	stored          uint32
}

func newBatches(ctx context.Context, db *chpool.Pool, collector uint16, above uint64) (out []batch, err error) {
	var n, records proto.ColUInt64
	var stored proto.ColUInt32
	err = db.Do(ctx, ch.Query{
		Body: fmt.Sprintf("SELECT batch, count() AS records, toUnixTimestamp(min(stored)) AS since FROM flow WHERE collector = %d AND batch > %d GROUP BY batch ORDER BY batch LIMIT %d", collector, above, mostBatches), Settings: quiet,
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
func (c *Counter) finish(ctx context.Context, db *chpool.Pool, l *line) error {
	if l.Taken == l.Batch {
		return nil
	}
	return c.count(ctx, db, []*line{l}, l.Taken)
}

// count takes the batches of a collector up to one, for each line that has not counted them. It reads them once, and each line gets those above its own
// last one. A line that was stopped in the middle takes the same ones as before: see finish.
func (c *Counter) count(ctx context.Context, db *chpool.Pool, lines []*line, upTo uint64) error {
	var mine []*line
	var readers []reader
	above := upTo
	for _, l := range lines {
		if l.Batch < upTo {
			mine, readers, above = append(mine, l), append(readers, reader{l.by, l.Batch}), min(above, l.Batch)
		}
	}
	if len(mine) == 0 {
		return nil
	}
	sums, err := read(ctx, db, readers, where(mine[0].Collector, above, upTo), 0, 0, nil)
	if err != nil {
		return err
	}
	errs := make([]error, len(mine))
	var all sync.WaitGroup
	for i, l := range mine {
		all.Go(func() { errs[i] = c.put(ctx, db, l, sums[i], upTo) })
	}
	all.Wait()
	return errors.Join(errs...)
}

// put stores the rows of the batches up to one, and writes down before and after it what it does.
func (c *Counter) put(ctx context.Context, db *chpool.Pool, l *line, sums []sum, upTo uint64) error {
	var tables [][]chstore.Piece
	var oldest uint32
	if len(sums) > 0 {
		tables, oldest = sums[0].together(sums, l.Collector, upTo)
	}
	again := l.Taken > l.Batch
	countedBy(l.State, l.by)
	if len(tables) > 0 {
		if again { // what is there already can be by another rule
			oldest = min(oldest, l.Oldest)
		}
		l.Taken, l.Oldest = upTo, oldest
		if err := c.write(ctx, db, l.kind, l.State); err != nil {
			return err
		}
		if err := c.store(ctx, db, again, tables); err != nil {
			return err
		}
	}
	l.Batch, l.Taken, l.Oldest = upTo, upTo, 0
	return c.write(ctx, db, l.kind, l.State)
}

// store puts the pieces of each table one after the other, and the tables side by side.
func (c *Counter) store(ctx context.Context, db *chpool.Pool, ask bool, tables [][]chstore.Piece) error {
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

// want makes the job of a kind when the stored days are not counted by the rule of now, or when the flow database lost flows and has them
// again. One waits or runs at most. After one that failed or was stopped, flo waits for an hour.
func (c *Counter) want(ctx context.Context, db *chpool.Pool, x *look, f *flod) error {
	begun, stale := false, false
	for _, s := range x.all {
		begun, stale = begun || s.Version > 0, stale || s.Version > 0 && s.Rule != x.by.number
	}
	if !begun {
		return nil
	}
	if !stale && !x.noted { // the settings can come from a backup, and it has no flows: they do not know of a count that was done after it
		_, since, err := storedDays(ctx, db, c.o.Clock.Now())
		if err == nil {
			err = x.note(ctx, db, x.by, since, false)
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
		AND NOT EXISTS (SELECT FROM job WHERE kind = $1 AND state IN ('failed', 'cancelled') AND ended_at BETWEEN now() - interval '1 hour' AND now()) ON CONFLICT DO NOTHING`, x.job, stale, lost)
	if err != nil || stale || f == nil { // without an answer of flod nobody knows whether flows were lost
		return err
	}
	return c.mended(ctx, x.kind, lost)
}
