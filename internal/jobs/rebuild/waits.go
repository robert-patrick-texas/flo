package rebuild

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// longestWait is how long one try waits for the flows in the spool.
const longestWait = 10 * time.Minute

// loaded makes sure that the collector stores only flows by the settings of this rebuild from now on. It has them, and no flow from before
// waits in its spool any more: that one would be stored behind the rebuild as it was marked.
func (r *Rebuilder) loaded(ctx context.Context, version uint32) error {
	if err := Free(ctx, r.o.Collector, r.o.Flows); err != nil {
		return jobs.Away(fmt.Errorf("flod does not answer, and a rebuild must hold its delivery: %w", err), time.Minute)
	}
	var last uint64 // the newest batch that can have such flows
	for look, end := 0, time.Now().Add(longestWait); ; look++ {
		s, err := r.o.Collector.Status(ctx)
		if err != nil {
			return jobs.Away(fmt.Errorf("flod does not answer, and a rebuild must hold its delivery: %w", err), time.Minute)
		}
		if s.Settings < version {
			return jobs.Away(fmt.Errorf("flod still has version %d of the settings, and the newest is %d", s.Settings, version), time.Minute)
		}
		if look == 1 { // at the first look a flow could still be on its way to the spool
			last = s.Spool.Batch
		}
		if look > 0 && !slices.ContainsFunc(s.Spool.Databases, func(f control.Feed) bool { return f.Stored < last }) {
			return nil
		}
		if time.Now().After(end) {
			return jobs.Away(errors.New("flows from before the change still wait in the spool of flod, and must be stored first: look at flo spool status"), time.Minute)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(r.o.poll):
		}
	}
}

// clocks is how far the clock of a router may be ahead before flo corrects its times (internal/model, ClockIsOff).
const clocks = time.Minute

// untilNow moves the end of a period that lasts until the change behind it is in force: whoever added the job could only guess when
// that would be. A period that ended before the job was made stays as it is.
func (r *Rebuilder) untilNow(ctx context.Context, w *work, to time.Time) error {
	id := jobs.ID(ctx)
	if id == 0 {
		return nil
	}
	var open bool
	if err := r.o.DB.QueryRow(ctx, "SELECT created_at <= $2 FROM job WHERE id = $1", id, to).Scan(&open); err != nil {
		return err
	}
	if open {
		w.to = model.Later(w.to, time.Now().UTC().Add(clocks+time.Second).Truncate(time.Second))
	}
	return nil
}
