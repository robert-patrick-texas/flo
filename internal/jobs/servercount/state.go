package servercount

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/tally"
)

// look is a kind as it is now: by which rule it counts, and how far each collector is.
type look struct {
	*kind
	by  *rule
	all map[uint16]*tally.State
}

// line is one kind for one collector.
type line struct {
	*look
	*tally.State
}

// look gives nil for a kind that cannot count now: it is turned off, or its tables are still to come.
func (c *Counter) look(ctx context.Context, db *chpool.Pool, k *kind) (*look, error) {
	all, err := states(ctx, db, k)
	if ch.IsErr(err, proto.ErrUnknownTable) {
		return nil, nil // only flod makes tables: it has not begun since the update
	}
	if err != nil {
		return nil, err
	}
	by, err := k.now(ctx)
	if err == nil && by == nil {
		return nil, c.off(ctx, db, k, all)
	}
	return &look{k, by, all}, err
}

// now gives the rule to count by. The caller has the lock batches.
func (k *kind) now(ctx context.Context) (*rule, error) {
	by, err := k.rule(ctx)
	if err == nil && by != nil && k.running != nil {
		return k.running, nil
	}
	return by, err
}

// off forgets how far a kind is that a person turned off: flod removes its days. When it is turned on again, it begins as after an update. flod forgets it
// too (chstore.Store.Tidy): either one can miss that it was off. No job comes any more, so this also ends what the last one left.
func (c *Counter) off(ctx context.Context, db *chpool.Pool, k *kind, all map[uint16]*tally.State) error {
	errs := []error{c.mended(ctx, k, nil), c.leftover(ctx, db, k)}
	for _, s := range all {
		if !s.New() {
			errs = append(errs, c.batches.exec(ctx, db, tally.Forget(k.what)))
			break
		}
	}
	return errors.Join(errs...)
}

// leftover removes the tables beside those of a kind: a flo-worker that was killed in a count leaves them. It waits for nobody who works with them.
func (c *Counter) leftover(ctx context.Context, db *chpool.Pool, k *kind) error {
	if mine, err := c.days.try(ctx, db); !mine || err != nil {
		return err
	}
	defer c.days.free()
	return c.days.done(c.clear(ctx, db, k.tables()...))
}

// mended takes back that a job of a kind failed, when nothing is left for it to do. No other one comes then, and Failed would name it for a month. lost is
// when the flow database lost flows: those need a job that began after it.
func (c *Counter) mended(ctx context.Context, k *kind, lost *time.Time) error {
	_, err := c.o.DB.Exec(ctx, "UPDATE job SET state = 'cancelled' WHERE kind = $1 AND state = 'failed' AND ($2::timestamptz IS NULL OR EXISTS (SELECT FROM job WHERE kind = $1 AND started_at > $2 AND state = 'done'))", k.job, lost)
	return err
}

func states(ctx context.Context, db *chpool.Pool, k *kind) (map[uint16]*tally.State, error) {
	list, err := tally.Read(ctx, db.Do, k.what)
	out := map[uint16]*tally.State{}
	for n, s := range list {
		out[n] = &s
	}
	return out, err
}

// write stores the state. The caller has the lock batches.
func (c *Counter) write(ctx context.Context, db *chpool.Pool, k *kind, s *tally.State) error {
	next := *s
	next.Version++
	if err := c.batches.exec(ctx, db, tally.Insert(k.what, next)); err != nil {
		return fmt.Errorf("flo cannot write down how far the %s are counted: %w", k.words, err)
	}
	*s = next
	return nil
}

// countedBy notes by which rule a collector is counted from now on, and says whether that is new. When the stored days were counted by another one, they
// must be counted again, also when the change is taken back before that: some of the traffic is counted by the new one then.
func countedBy(s *tally.State, by *rule) bool {
	if s.Rule == by.number || s.Rule == 0 {
		return false
	}
	s.Rule = 0
	return true
}
