package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

var midnight = time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)

func oneDay(back int, summaries ...apitypes.SummaryGone) chstore.Removed {
	at := midnight.AddDate(0, 0, -back)
	return chstore.Removed{Before: midnight, Days: 1, Records: 600, Oldest: at, Newest: at.Add(23 * time.Hour), Summaries: summaries}
}

// The result says what went, of all tries together that came to their own end, and one that a person stops says how far it came.
func TestARemovalOfFlowRecords(t *testing.T) {
	t.Parallel()
	db := testdb.Postgres(t)
	hours := apitypes.SummaryGone{Table: "Ranges by the hour", Before: midnight.AddDate(0, 0, -19)}
	for name, x := range map[string]struct {
		remove Remover
		stop   bool
		want   string
	}{
		"all at once": {remove: func(_ context.Context, before time.Time, summaries bool, _ func(float64)) (chstore.Removed, error) {
			if !before.Equal(midnight) || !summaries {
				t.Errorf("it got %s and %v", before, summaries)
			}
			return oneDay(1, hours), nil
		}, want: "done 1 day of flow records went, with 600 records from 2026-12-19 to 2026-12-19. The summaries lost their older part: Ranges by the hour before 2026-12-01."},
		"nothing is that old": {remove: func(context.Context, time.Time, bool, func(float64)) (chstore.Removed, error) {
			return chstore.Removed{Before: midnight}, nil
		}, want: "done There are no flow records from before 2026-12-20 any more."},
		"in two tries": {remove: inTwoTries(), want: "done 2 days of flow records went, with 1,200 records from 2026-12-18 to 2026-12-19."},
		"stopped half way": {remove: func(ctx context.Context, _ time.Time, _ bool, _ func(float64)) (chstore.Removed, error) {
			<-ctx.Done()
			return oneDay(2), ctx.Err()
		}, stop: true, want: "cancelled someone stopped this job. Before that: 1 day of flow records went, with 600 records from 2026-12-18 to 2026-12-18."},
		"stopped before anything went": {remove: func(ctx context.Context, _ time.Time, _ bool, _ func(float64)) (chstore.Removed, error) {
			<-ctx.Done()
			return chstore.Removed{}, ctx.Err()
		}, stop: true, want: "cancelled"},
		"refused by the flow database": {remove: func(context.Context, time.Time, bool, func(float64)) (chstore.Removed, error) {
			return oneDay(2), errors.New("the partition 20261219 of flow cannot be removed")
		}, want: "failed the partition 20261219 of flow cannot be removed. Before that: 1 day of flow records went, with 600 records from 2026-12-18 to 2026-12-18."},
	} {
		t.Run(name, func(t *testing.T) {
			start(t, Options{DB: db, Kinds: x.remove.Kinds(db)})
			input, err := json.Marshal(Removal{Before: midnight, Summaries: true})
			must(t, err)
			var id int64
			must(t, db.QueryRow(t.Context(), "INSERT INTO job (kind, input) VALUES ($1, $2) RETURNING id", RemoveFlows, input).Scan(&id))
			if x.stop {
				wants(t, db, "running", "SELECT state FROM job WHERE id = $1", id)
				_, err := db.Exec(t.Context(), "UPDATE job SET state = 'cancelled', ended_at = now() WHERE id = $1", id)
				must(t, err)
			}
			if name == "in two tries" { // the job waits a minute for a database that is away
				wants(t, db, "waiting", "SELECT state FROM job WHERE id = $1 AND error IS NOT NULL", id)
				_, err := db.Exec(t.Context(), "UPDATE job SET run_at = now() WHERE id = $1", id)
				must(t, err)
			}
			wants(t, db, x.want, "SELECT concat_ws(' ', state, result->>'summary', error) FROM job WHERE id = $1", id)
		})
	}
}

// inTwoTries loses the flow database after the first day, as in a restart of it.
func inTwoTries() Remover {
	var tries atomic.Int32
	return func(context.Context, time.Time, bool, func(float64)) (chstore.Removed, error) {
		if tries.Add(1) == 1 {
			return oneDay(2), io.ErrUnexpectedEOF
		}
		return oneDay(1), nil
	}
}
