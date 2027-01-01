package jobs

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// flo-worker stops while the database gives it a job. It waits for that answer and puts the job back, or the job would belong to nobody.
func TestAStopWhileAJobIsTaken(t *testing.T) {
	t.Parallel()
	db := testdb.Postgres(t)
	id := add(t, db, "work")
	slow, err := db.Begin(t.Context())
	must(t, err)
	_, err = slow.Exec(t.Context(), "LOCK TABLE job IN ACCESS EXCLUSIVE MODE")
	must(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	r := New(Options{DB: db, Log: slog.New(slog.DiscardHandler), Kinds: map[string]model.JobFunc{"work": func(ctx context.Context, _ []byte, _ func(float64)) (any, error) { return nil, ctx.Err() }}})
	ended := make(chan struct{})
	go func() {
		if j, err := r.next(ctx); err == nil && j != nil {
			r.run(ctx, j)
		}
		close(ended)
	}()
	waits := "SELECT count(*) > 0 FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'"
	for asked := false; !asked; time.Sleep(5 * time.Millisecond) {
		must(t, db.QueryRow(t.Context(), waits).Scan(&asked))
	}
	cancel()
	select {
	case <-ended:
		t.Error("it did not wait for the answer")
	case <-time.After(300 * time.Millisecond):
	}
	must(t, slow.Commit(t.Context()))
	<-ended
	var state string
	var attempts int
	must(t, db.QueryRow(t.Context(), "SELECT state, attempts FROM job WHERE id = $1", id).Scan(&state, &attempts))
	if state != "waiting" || attempts != 0 {
		t.Errorf("the job is %s after %d tries", state, attempts)
	}
}
