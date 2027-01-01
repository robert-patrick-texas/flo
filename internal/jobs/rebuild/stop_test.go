package rebuild

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/auth"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// worker does one rebuild as flo-worker does, and comes back when its end is written down.
func worker(t *testing.T, db *pgxpool.Pool, rebuild model.JobFunc) {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ended := make(chan struct{})
	work := jobs.New(jobs.Options{DB: db, Log: slog.New(slog.DiscardHandler), Poll: 10 * time.Millisecond, Beat: 10 * time.Millisecond, Kinds: map[string]model.JobFunc{Kind: func(ctx context.Context, in []byte, p func(float64)) (any, error) {
		defer close(ended)
		return rebuild(ctx, in, p)
	}}})
	done := make(chan struct{})
	go func() { _ = work.Run(ctx); close(done) }()
	select {
	case <-ended:
	case <-time.After(time.Minute):
		t.Error("the job goes on")
	}
	stop()
	<-done
}

// A stop never leaves a day whose records are corrected and whose totals are not.
func TestAStopLeavesNoDayHalf(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		at      string // the question about the hold at which a person stops the job
		nth     int
		state   string
		says    string
		changes bool
	}{
		"before the records change":            {"hold", 1, "cancelled", "someone stopped this job. Corrected: 0 of 1 day", false},
		"between the records and their totals": {"held", 2, "done", " changed, in 1 day.", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run := scenario(t, "case-not-set")
			right := run.Network.Settings
			wrong := clone(t, right)
			ids := without("s03-wan-r01", model.RoleNotSet)(wrong)
			a := collected(t, run, wrong)
			a.deliver(0)
			const counted = "SELECT toString(sum(bytes)) AS n FROM flow WHERE mark = 1"
			before := a.text(counted)

			db, from := testdb.Postgres(t), run.Scenario.From
			raw, err := json.Marshal(settings.RoleRebuild{Interfaces: ids, Rebuild: apitypes.Rebuild{Kind: "role", From: from, To: from.Add(time.Hour)}})
			must(t, err)
			var id int64
			must(t, db.QueryRow(t.Context(), "INSERT INTO job (kind, input) VALUES ($1, $2) RETURNING id", Kind, raw).Scan(&id))
			var job context.Context
			asked := 0
			f := &flod{world: a, version: right.Version, asked: func(what string) {
				if what != x.at {
					return
				}
				if asked++; asked == x.nth {
					_, err := db.Exec(t.Context(), "UPDATE job SET state = 'cancelled', ended_at = now() WHERE id = $1", id)
					must(t, err)
					<-job.Done()
				}
			}}
			r := a.rebuilder(db, right, f)
			worker(t, db, func(ctx context.Context, in []byte, p func(float64)) (any, error) {
				job = ctx
				return r.run(ctx, in, p)
			})
			var state, says string
			must(t, db.QueryRow(context.WithoutCancel(t.Context()), "SELECT state, coalesce(result->>'summary', error, '') FROM job WHERE id = $1", id).Scan(&state, &says))
			if state != x.state || !strings.Contains(says, x.says) || (a.text(counted) != before) != x.changes || f.holding {
				t.Errorf("the job is %s and says %q. Counted before: %s, and now: %s", state, says, before, a.text(counted))
			}
			a.agrees()
		})
	}
}

var noRole = "in_role = " + strconv.Itoa(int(model.RoleNotSet))

// A job that ends between the records and their totals begins again, and finds nothing left to change. The audit still says how many
// records it changed.
func TestTheAuditCountsEveryTry(t *testing.T) {
	t.Parallel()
	run := scenario(t, "case-not-set")
	right := run.Network.Settings
	wrong := clone(t, right)
	ids := without("s03-wan-r01", model.RoleNotSet)(wrong)
	a := collected(t, run, wrong)
	a.deliver(0)
	want := a.records(noRole)
	db, from := testdb.Postgres(t), run.Scenario.From
	raw, err := json.Marshal(settings.RoleRebuild{Interfaces: ids, Rebuild: apitypes.Rebuild{Kind: "role", From: from, To: from.Add(time.Hour)}})
	must(t, err)
	_, err = db.Exec(t.Context(), "INSERT INTO job (kind, input) VALUES ($1, $2)", Kind, raw)
	must(t, err)
	f := &flod{world: a, version: right.Version}
	r := a.rebuilder(db, right, f)
	worker(t, db, func(ctx context.Context, in []byte, p func(float64)) (any, error) {
		ctx, kill := context.WithCancel(ctx)
		defer kill()
		asked := 0
		f.asked = func(what string) {
			if what == "held" {
				if asked++; asked == 2 {
					kill()
				}
			}
		}
		_, err := r.run(ctx, in, p)
		return nil, jobs.Again(err, 0)
	})
	if n := a.records(noRole); n != 0 || want == 0 {
		t.Fatalf("after the first try %d of %d records have no role", n, want)
	}
	f.asked = nil
	worker(t, db, r.run)
	var got uint64
	must(t, db.QueryRow(t.Context(), "SELECT (after->>'records_changed')::bigint FROM audit WHERE kind = 'flows'").Scan(&got))
	if got < want {
		t.Errorf("the audit says that %d records changed, and it were %d", got, want)
	}
	a.agrees()
}

// flo restore stops flo-worker between the records of a day and their totals, and brings a settings database from before the job. The job
// goes on there: by the older role, or for the totals alone when the older database does not have the interface.
func TestAnOlderDatabaseEndsTheRebuild(t *testing.T) {
	t.Parallel()
	for name, gone := range map[string]bool{"with the older role": false, "without the interface": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run := scenario(t, "case-not-set")
			right := run.Network.Settings
			older := clone(t, right)
			ids := without("s03-wan-r01", model.RoleNotSet)(older)
			a := collected(t, run, older)
			a.deliver(0)
			if gone {
				older.Interfaces = slices.DeleteFunc(older.Interfaces, func(x model.Interface) bool { return slices.Contains(ids, int64(x.ID)) })
			}
			db, copied, from := testdb.Postgres(t), testdb.Postgres(t), run.Scenario.From
			raw, err := json.Marshal(settings.RoleRebuild{Interfaces: ids, Rebuild: apitypes.Rebuild{Kind: "role", From: from, To: from.Add(time.Hour)}})
			must(t, err)
			_, err = db.Exec(t.Context(), "INSERT INTO job (kind, input) VALUES ($1, $2)", Kind, raw)
			must(t, err)
			work := func(ctx context.Context, db *pgxpool.Pool, r *Rebuilder) error {
				return jobs.New(jobs.Options{DB: db, Log: slog.New(slog.DiscardHandler), Kinds: r.Kinds()}).Once(ctx)
			}
			ctx, stop := context.WithCancel(t.Context())
			asked := 0
			f := &flod{world: a, version: right.Version, asked: func(what string) {
				if what == "held" {
					if asked++; asked == 2 {
						stop()
					}
				}
			}}
			_ = work(ctx, db, a.rebuilder(db, right, f)) // it was stopped
			if n := a.records(noRole); n != 0 {
				t.Fatalf("the records are not corrected yet: %d have no role", n)
			}
			var statements string
			must(t, db.QueryRow(t.Context(), auth.AfterOlder("a test")).Scan(&statements))
			_, err = copied.Exec(t.Context(), statements)
			must(t, err)
			f.asked = nil
			must(t, work(t.Context(), copied, a.rebuilder(copied, older, f)))
			var got string
			must(t, copied.QueryRow(t.Context(), "SELECT coalesce((SELECT concat_ws(' ', state, error) FROM job), 'forgotten')").Scan(&got))
			if n := a.records(noRole); got != "done" || (n == 0) != gone {
				t.Errorf("the job is %s, and %d records have no role", got, n)
			}
			a.agrees()
		})
	}
}
