package servercount

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/jobs/rebuild"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Kind is the kind of the job that counts all stored days again by the servers of the moment in which it begins. Tick makes it.
const Kind = "count-servers"

// Longest is how long it may take: many days of many flows.
const Longest = rebuild.Longest

// Kinds gives the job.
func (c *Counter) Kinds() map[string]model.JobFunc { return map[string]model.JobFunc{Kind: c.run} }

// run does the job. What is away now may be back later. What the flow database refuses, such as for a lack of memory, is tried three times.
func (c *Counter) run(ctx context.Context, _ []byte, progress func(float64)) (any, error) {
	out, err := c.stored(ctx, progress)
	if err = jobs.IfAway(err); errors.As(err, new(*ch.Exception)) {
		err = jobs.Again(err, 10*time.Minute)
	}
	return out, err
}

// stored counts the stored days, the newest one first. A job that stops half way begins again from its start.
func (c *Counter) stored(ctx context.Context, progress func(float64)) (out jobs.Result, err error) {
	db, err := c.o.Flows(ctx)
	if err != nil {
		return out, jobs.Away(err, time.Minute)
	}
	err = c.alone(ctx, db, func() error {
		out, err = c.all(ctx, db, progress)
		return err
	})
	return out, err
}

func (c *Counter) all(ctx context.Context, db *chpool.Pool, progress func(float64)) (out jobs.Result, err error) {
	by, all, err := c.begin(ctx, db, true)
	if err != nil {
		return out, err
	}
	defer func() {
		c.batches.taken <- struct{}{}
		c.job = nil
		c.batches.free()
	}()
	if len(all) == 0 { // Tick makes the job again when it has seen the first batches
		return jobs.Result{Summary: "No flow record is stored yet, or flo-worker has not looked. The count then begins by itself."}, nil
	}
	list, _, err := storedDays(ctx, db, c.o.Clock.Now())
	if err != nil {
		return out, err
	}
	made, err := c.again(ctx, db, by, list, func(done int) error {
		progress(float64(done) / float64(len(list)))
		return c.calm(ctx, db)
	})
	if err != nil {
		return out, err
	}
	since := c.o.Clock.Now()
	if n := len(made); n > 0 { // the oldest days can have lost their records while the job ran
		since = made[n-1].From
	}
	if err := c.end(ctx, db, by, all, since); err != nil {
		return out, err
	}
	return jobs.Result{Summary: fmt.Sprintf("The traffic of %s is counted, in %s of flow records.", format.Plural(len(by.Servers()), "server"), format.Plural(len(made), "day"))}, nil
}

// storedDays gives the days that still have all of their flow records, the oldest first, and the moment from which on they are whole. It is now when
// there is none.
func storedDays(ctx context.Context, db *chpool.Pool, now time.Time) ([]rebuild.Day, time.Time, error) {
	parts, err := chdb.Numbers(ctx, db, "SELECT DISTINCT toUInt32OrZero(partition) AS n FROM system.parts WHERE database = currentDatabase() AND active AND table = 'flow' ORDER BY n", quiet...)
	if err != nil || len(parts) == 0 {
		return nil, now, err
	}
	list, err := rebuild.Days(ctx, db, dayOf(parts[0]), dayOf(parts[len(parts)-1]).AddDate(0, 0, 1))
	if err != nil || len(list) == 0 {
		return nil, now, err
	}
	return list, list[0].From, nil
}

// note tells the settings that the stored days are counted by these servers. The caller has the lock batches.
func (c *Counter) note(ctx context.Context, by *rule, since time.Time) error {
	err := c.o.Servers.ServersCounted(ctx, by.Table, since)
	c.noted = c.noted || err == nil
	return err
}

func dayOf(partition uint32) time.Time {
	return time.Date(int(partition/10_000), time.Month(partition/100%100), int(partition%100), 0, 0, 0, 0, time.UTC)
}

// end notes that the stored days are counted by these servers. A collector that came while the job ran is not in all: its days are still to be counted.
func (c *Counter) end(ctx context.Context, db *chpool.Pool, by *rule, all map[uint16]*state, since time.Time) error {
	if err := c.batches.take(ctx, db); err != nil {
		return err
	}
	defer c.batches.free()
	now, err := states(ctx, db)
	if err != nil {
		return err
	}
	// First the settings: after a stop between the two, the job runs again.
	if err := c.note(ctx, by, since); err != nil {
		return err
	}
	for n := range all {
		s := now[n]
		if s == nil {
			continue
		}
		if s.until == 0 { // the first time
			at := c.o.Clock.Now()
			list, err := newBatches(ctx, db, s)
			if err != nil {
				return err
			}
			s.until = uint32(at.Unix())
			if len(list) > 0 {
				s.until = min(s.until, list[0].stored)
			}
		}
		s.servers = by.mark
		if err := c.batches.done(c.write(ctx, db, s)); err != nil {
			return err
		}
	}
	return nil
}

// calm waits while many flows wait for the flow database, and while flod sends flows again that the database lost: a day would lack them, and their
// batches count as counted.
func (c *Counter) calm(ctx context.Context, db *chpool.Pool) error {
	for {
		f := c.ask(ctx)
		all, err := states(ctx, db)
		if err != nil {
			return err
		}
		if f == nil || !f.busy() && (all[f.Collector] == nil || all[f.Collector].batch <= f.stored) {
			return nil
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(c.o.poll):
		}
	}
}

// Failed says in words that the stored days are not counted by the servers of now, because the last job failed or has to wait, such as for space on the
// disk. Or it says nothing. Everybody reads it, so it does not have the error.
func Failed(ctx context.Context, db *pgxpool.Pool) (string, error) {
	var waits, failed bool
	err := db.QueryRow(ctx, "SELECT EXISTS (SELECT FROM job WHERE kind = $1 AND state = 'waiting' AND error IS NOT NULL), EXISTS (SELECT FROM job j WHERE j.kind = $1 AND "+jobs.Unmended+")", Kind).Scan(&waits, &failed)
	if err != nil || !waits && !failed {
		return "", err
	}
	what := "flo could not count"
	if waits {
		what = "flo has to wait before it can count"
	}
	return what + " the stored days by the enterprise servers as they are now, so their older traffic can be wrong. It tries again by itself. The page Admin, Jobs says why (" + Kind + ").", nil
}
