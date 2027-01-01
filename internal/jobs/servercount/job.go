package servercount

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/jobs/rebuild"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/tally"
)

// Longest is how long it may take: many days of many flows.
const Longest = rebuild.Longest

// Kinds gives the jobs.
func (c *Counter) Kinds() map[string]model.JobFunc {
	out := map[string]model.JobFunc{}
	for _, k := range c.kinds {
		out[k.job] = func(ctx context.Context, _ []byte, progress func(float64)) (any, error) {
			return c.run(ctx, k, progress)
		}
	}
	return out
}

// run does a job. What is away now may be back later. What the flow database refuses, such as for a lack of memory, is tried three times.
func (c *Counter) run(ctx context.Context, k *kind, progress func(float64)) (any, error) {
	out, err := c.stored(ctx, k, progress)
	if err = jobs.IfAway(err); errors.As(err, new(*ch.Exception)) {
		err = jobs.Again(err, 10*time.Minute)
	}
	return out, err
}

// stored counts the stored days, the newest one first. A job that stops half way begins again from its start.
func (c *Counter) stored(ctx context.Context, k *kind, progress func(float64)) (out jobs.Result, err error) {
	db, err := c.o.Flows(ctx)
	if err != nil {
		return out, jobs.Away(err, time.Minute)
	}
	if k.byHour == "" {
		return c.all(ctx, db, k, c.dayByDay, progress)
	}
	err = c.alone(ctx, db, func() error {
		out, err = c.all(ctx, db, k, c.again, progress)
		return err
	})
	return out, err
}

// makes is again, or dayByDay.
type makes func(ctx context.Context, db *chpool.Pool, k *kind, by *rule, list []rebuild.Day, next func(int, rebuild.Day) (bool, error)) ([]rebuild.Day, error)

// dayByDay is again for a kind without a table by the hour: each day stands for itself. So a correction and the other jobs get their turn between two
// days. The first count of Host pairs can take hours.
func (c *Counter) dayByDay(ctx context.Context, db *chpool.Pool, k *kind, by *rule, list []rebuild.Day, next func(int, rebuild.Day) (bool, error)) (made []rebuild.Day, err error) {
	for i, more := len(list)-1, true; i >= 0 && more && err == nil; i-- {
		err = c.alone(ctx, db, func() error {
			one, err := c.again(ctx, db, k, by, list[i:i+1], func(_ int, d rebuild.Day) (_ bool, err error) {
				more, err = next(len(list)-1-i, d)
				return more, err
			})
			made = append(made, one...)
			return err
		})
	}
	return made, err
}

// off is the end of a job of a kind that a person has turned off.
func off(k *kind) jobs.Result {
	return jobs.Result{Summary: k.words + " are turned off (" + k.options + "), so nothing was counted."}
}

func (c *Counter) all(ctx context.Context, db *chpool.Pool, k *kind, makes makes, progress func(float64)) (out jobs.Result, err error) {
	by, all, err := c.begin(ctx, db, k, true)
	if err != nil {
		return out, err
	}
	if by == nil {
		return off(k), nil
	}
	defer func() {
		c.batches.taken <- struct{}{}
		k.running = nil
		c.batches.free()
	}()
	if len(all) == 0 { // Tick makes the job again when it has seen the first batches
		return jobs.Result{Summary: "No flow record is stored yet, or flo-worker has not looked. The count then begins by itself."}, nil
	}
	list, _, err := storedDays(ctx, db, c.o.Clock.Now())
	if err != nil {
		return out, err
	}
	enough := false
	made, err := makes(ctx, db, k, by, list, func(done int, d rebuild.Day) (_ bool, err error) {
		progress(float64(done) / float64(len(list)))
		if err := c.calm(ctx, db, k); err != nil || k.enough == nil {
			return err == nil, err
		}
		enough, err = k.enough(ctx, db, d, first(all))
		return !enough, err
	})
	if err != nil {
		return out, err
	}
	since := c.o.Clock.Now()
	if n := len(made); n > 0 { // the oldest days can have lost their records while the job ran
		since = made[n-1].From
	}
	if done, err := c.end(ctx, db, k, by, all, since); err != nil {
		return out, err
	} else if !done {
		return off(k), nil
	}
	out.Summary = fmt.Sprintf("The traffic of %s is counted, in %s of flow records.", by.done, format.Plural(len(made), "day"))
	if enough {
		out.Summary += " The disk has no room for the " + k.words + " of older days."
	}
	return out, nil
}

// first says that the stored days were never counted.
func first(all map[uint16]*tally.State) bool {
	for _, s := range all {
		if s.Until > 0 {
			return false
		}
	}
	return true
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

// note says that the stored days are counted by a rule. The caller has the lock batches.
func (k *kind) note(ctx context.Context, db *chpool.Pool, by *rule, since time.Time, first bool) error {
	err := k.since(ctx, db, by, since, first)
	k.noted = k.noted || err == nil
	return err
}

func dayOf(partition uint32) time.Time {
	return time.Date(int(partition/10_000), time.Month(partition/100%100), int(partition%100), 0, 0, 0, 0, time.UTC)
}

// end notes that the stored days are counted by a rule. A collector that came while the job ran is not in all: its days are still to be counted. It says
// no when the kind was off in that time, also when it is on again: then nobody knows what its tables have.
func (c *Counter) end(ctx context.Context, db *chpool.Pool, k *kind, by *rule, all map[uint16]*tally.State, since time.Time) (bool, error) {
	if err := c.batches.take(ctx, db); err != nil {
		return false, err
	}
	defer c.batches.free()
	now, err := states(ctx, db, k)
	if err != nil {
		return false, err
	}
	for n, s := range all {
		if now[n] == nil || now[n].Era() != s.Era() {
			return false, nil
		}
	}
	// First that: after a stop between the two, the job runs again.
	if err := k.note(ctx, db, by, since, first(now)); err != nil {
		return false, err
	}
	for n := range all {
		s := now[n]
		if s.Until == 0 { // the first time
			at := c.o.Clock.Now()
			list, err := newBatches(ctx, db, s.Collector, s.Batch)
			if err != nil {
				return false, err
			}
			s.Until = uint32(at.Unix())
			if len(list) > 0 {
				s.Until = min(s.Until, list[0].stored)
			}
		}
		s.Rule = by.number
		if err := c.batches.done(c.write(ctx, db, k, s)); err != nil {
			return false, err
		}
	}
	return true, nil
}

// calm waits while many flows wait for the flow database, and while flod sends flows again that the database lost: a day would lack them, and their
// batches count as counted.
func (c *Counter) calm(ctx context.Context, db *chpool.Pool, k *kind) error {
	for {
		f := c.ask(ctx)
		all, err := states(ctx, db, k)
		if err != nil {
			return err
		}
		if f == nil || !f.busy() && (all[f.Collector] == nil || all[f.Collector].Batch <= f.stored) {
			return nil
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(c.o.poll):
		}
	}
}

// lacks says what is wrong while the job of a kind has not come to its end.
var lacks = map[string]string{
	Kind:        "the stored days by the enterprise servers as they are now, so their older traffic can be wrong",
	KindPairs:   "Host pairs for the stored days, so older ones are missing",
	KindTunnels: "VPN and partners for the stored days as they are now, so their older traffic can be wrong",
}

// Failed says in words which stored days are not counted by the rules of now, because the last job failed or has to wait, such as for space on the
// disk. Everybody reads it, so it does not have the error.
func Failed(ctx context.Context, db *pgxpool.Pool) (out []string, err error) {
	rows, err := db.Query(ctx, "SELECT j.kind, bool_or(j.state = 'waiting' AND j.error IS NOT NULL), bool_or("+jobs.Unmended+") FROM job j WHERE j.kind = ANY($1) GROUP BY j.kind ORDER BY j.kind COLLATE \"C\"", slices.Collect(maps.Keys(lacks)))
	if err != nil {
		return nil, err
	}
	var kind string
	var waits, failed bool
	_, err = pgx.ForEachRow(rows, []any{&kind, &waits, &failed}, func() error {
		what := "flo could not count "
		if waits {
			what = "flo has to wait before it can count "
		}
		if waits || failed {
			out = append(out, what+lacks[kind]+". It tries again by itself. The page Admin, Jobs says why ("+kind+").")
		}
		return nil
	})
	return out, err
}
