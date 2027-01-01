package jobs

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

var must = testdb.Must

func text(t testing.TB, db *pgxpool.Pool, sql string, args ...any) (s string) {
	t.Helper()
	must(t, db.QueryRow(t.Context(), "SELECT coalesce(("+sql+")::text, '')", args...).Scan(&s))
	return s
}

// wants waits until a query gives a text.
func wants(t testing.TB, db *pgxpool.Pool, want, sql string, args ...any) {
	t.Helper()
	got := ""
	for end := time.Now().Add(2 * time.Minute); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if got = text(t, db, sql, args...); got == want {
			return
		}
	}
	t.Fatalf("%s: got %q, want %q", sql, got, want)
}

func add(t testing.TB, db *pgxpool.Pool, kind string) (id int64) {
	t.Helper()
	must(t, db.QueryRow(t.Context(), "INSERT INTO job (kind, input) VALUES ($1, '{\"a\": 1}') RETURNING id", kind).Scan(&id))
	return id
}

// start runs a runner, and gives the function that stops it and waits.
func start(t testing.TB, o Options) (stop func()) {
	t.Helper()
	o.Log, o.Poll, o.Beat = slog.New(slog.DiscardHandler), 10*time.Millisecond, 10*time.Millisecond
	ctx, cancel := context.WithCancel(context.WithoutCancel(t.Context()))
	done := make(chan struct{})
	go func() { _ = New(o).Run(ctx); close(done) }()
	stop = func() { cancel(); <-done }
	t.Cleanup(stop)
	return stop
}

func TestHowJobsEnd(t *testing.T) {
	t.Parallel()
	db := testdb.Postgres(t)
	tries := atomic.Int32{}
	start(t, Options{DB: db, Kinds: map[string]model.JobFunc{
		"good": func(ctx context.Context, in []byte, p func(float64)) (any, error) {
			p(0.5)
			return Result{Summary: fmt.Sprintf("%s for job %d", in, ID(ctx))}, nil
		},
		"bad":   func(context.Context, []byte, func(float64)) (any, error) { return nil, errors.New("no such\x00 thing") },
		"fault": func(context.Context, []byte, func(float64)) (any, error) { panic("oh") },
		"later": func(context.Context, []byte, func(float64)) (any, error) {
			if tries.Add(1) < 2 {
				return nil, Again(errors.New("not yet"), 0)
			}
			return nil, nil
		},
		"away": func(context.Context, []byte, func(float64)) (any, error) {
			return nil, Away(errors.New("no answer"), time.Hour)
		},
		"never": func(context.Context, []byte, func(float64)) (any, error) { return nil, Again(errors.New("not yet"), 0) },
		"slow": func(ctx context.Context, _ []byte, _ func(float64)) (any, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}, Limits: map[string]time.Duration{"slow": 50 * time.Millisecond}})
	for _, x := range []struct{ kind, want string }{
		{"good", `done 1 1 {"summary": "{\"a\": 1} for job %d"}`},
		{"bad", "failed 1 0 no such thing"},
		{"fault", "failed 1 0 a fault in flo: oh. Look at journalctl -u flo-worker, and report it"},
		{"later", "done 2 1 null"},
		{"never", "failed 3 0 not yet"},
		{"slow", "failed 1 0 the job ran for longer than flo allows"},
	} {
		id := add(t, db, x.kind)
		want := x.want
		if strings.Contains(want, "%d") {
			want = fmt.Sprintf(want, id)
		}
		wants(t, db, want, "SELECT concat_ws(' ', state, attempts, progress, result, error) FROM job WHERE id = $1 AND ended_at IS NOT NULL", id)
	}
	// What is away costs no attempt for three days. Then it does.
	id := add(t, db, "away")
	wants(t, db, "waiting 0 no answer", "SELECT concat_ws(' ', state, attempts, error) FROM job WHERE id = $1 AND run_at > now()", id)
	_, err := db.Exec(t.Context(), "UPDATE job SET created_at = now() - interval '73 hours', attempts = 2, run_at = now() WHERE id = $1", id)
	must(t, err)
	wants(t, db, "failed 3 no answer", "SELECT concat_ws(' ', state, attempts, error) FROM job WHERE id = $1 AND ended_at IS NOT NULL", id)
	if id := add(t, db, "of another program"); text(t, db, "SELECT state FROM job WHERE id = $1", id) != "waiting" {
		t.Error("a kind that nobody here knows was taken")
	}
}

// One of a kind runs at a time, and one that someone stops ends soon.
func TestAJobIsStopped(t *testing.T) {
	t.Parallel()
	db := testdb.Postgres(t)
	running, most := atomic.Int32{}, atomic.Int32{}
	start(t, Options{DB: db, Kinds: map[string]model.JobFunc{"long": func(ctx context.Context, _ []byte, _ func(float64)) (any, error) {
		most.Store(max(most.Load(), running.Add(1)))
		defer running.Add(-1)
		<-ctx.Done()
		return nil, context.Cause(ctx)
	}}})
	first, second := add(t, db, "long"), add(t, db, "long")
	for _, id := range []int64{first, second} {
		wants(t, db, "running", "SELECT state FROM job WHERE id = $1", id)
		_, err := db.Exec(t.Context(), "UPDATE job SET state = 'cancelled', ended_at = now() WHERE id = $1", id)
		must(t, err)
	}
	for end := time.Now().Add(2 * time.Minute); running.Load() > 0; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the job goes on")
		}
	}
	if most.Load() != 1 || text(t, db, "SELECT string_agg(state, ' ') FROM job") != "cancelled cancelled" {
		t.Errorf("%d ran at once, and the states are %s", most.Load(), text(t, db, "SELECT string_agg(state, ' ') FROM job"))
	}
}

// A stop waits for a part that must be whole. A job that did all of its work by then is done, and one that did not says how far it came.
func TestAStopThatComesLate(t *testing.T) {
	t.Parallel()
	db := testdb.Postgres(t)
	part := func(gives error, then func(context.Context) (any, error)) model.JobFunc {
		return func(ctx context.Context, _ []byte, _ func(float64)) (any, error) {
			if err := Finish(ctx, func(part context.Context) error {
				<-ctx.Done()
				return cmp.Or(part.Err(), gives)
			}); err != nil {
				return nil, fmt.Errorf("day one: %w", Why(ctx, err))
			}
			return then(ctx)
		}
	}
	start(t, Options{DB: db, Kinds: map[string]model.JobFunc{
		"all": part(nil, func(context.Context) (any, error) { return Result{Summary: "3 days"}, nil }),
		"some": part(nil, func(ctx context.Context) (any, error) {
			return nil, fmt.Errorf("%w. Corrected: 1 of 3 days", Why(ctx, ctx.Err()))
		}),
		"half": part(Again(errors.New("the disk is full"), 0), nil),
	}})
	for kind, want := range map[string]string{"all": `done {"summary": "3 days"}`, "some": "cancelled someone stopped this job. Corrected: 1 of 3 days", "half": "failed day one: the disk is full"} {
		id := add(t, db, kind)
		wants(t, db, "running", "SELECT state FROM job WHERE id = $1", id)
		_, err := db.Exec(t.Context(), "UPDATE job SET state = 'cancelled', ended_at = now() WHERE id = $1", id)
		must(t, err)
		wants(t, db, want, "SELECT concat_ws(' ', state, result, error) FROM job WHERE id = $1", id)
	}
}

// A worker that ends gives its job back, and a worker that died loses it after a minute: three times at most.
func TestAJobOutlivesItsWorker(t *testing.T) {
	t.Parallel()
	db := testdb.Postgres(t)
	block := Options{DB: db, Kinds: map[string]model.JobFunc{"long": func(ctx context.Context, _ []byte, _ func(float64)) (any, error) { <-ctx.Done(); return nil, ctx.Err() }}}
	stop := start(t, block)
	id := add(t, db, "long")
	wants(t, db, "running", "SELECT state FROM job WHERE id = $1", id)
	stop()
	if got := text(t, db, "SELECT state || attempts FROM job WHERE id = $1", id); got != "waiting0" {
		t.Errorf("after a clean stop: %s", got)
	}
	dead := func(attempts int, age string) int64 {
		var id int64
		must(t, db.QueryRow(t.Context(), "INSERT INTO job (kind, state, attempts, started_at, beat_at) VALUES ('long', 'running', $1, now() - $2::interval, now() - $2::interval) RETURNING id", attempts, age).Scan(&id))
		return id
	}
	fresh, old, last := dead(1, "30 s"), dead(1, "61 s"), dead(3, "61 s")
	must(t, New(block).revive(t.Context()))
	for id, want := range map[int64]string{fresh: "running", old: "waiting", last: "failed"} {
		if got := text(t, db, "SELECT state FROM job WHERE id = $1", id); got != want {
			t.Errorf("job %d is %s, want %s", id, got, want)
		}
	}
	if !strings.Contains(text(t, db, "SELECT error FROM job WHERE id = $1", last), "3 times") {
		t.Error("nobody learns why it failed")
	}
}

func TestAJobThatRepeats(t *testing.T) {
	t.Parallel()
	db := testdb.Postgres(t)
	runs, ticks := atomic.Int32{}, atomic.Int32{}
	start(t, Options{DB: db, Kinds: map[string]model.JobFunc{"often": func(context.Context, []byte, func(float64)) (any, error) { runs.Add(1); return nil, nil }, "off": func(context.Context, []byte, func(float64)) (any, error) { return nil, nil }},
		Repeats: []Repeat{{"often", func() time.Duration { return 50 * time.Millisecond }}, {"off", func() time.Duration { return 0 }}},
		Ticks:   []Tick{{"small", 10 * time.Millisecond, func(context.Context) error { ticks.Add(1); return errors.New("away") }}}})
	for end := time.Now().Add(2 * time.Minute); runs.Load() < 3 || ticks.Load() < 3; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d runs, %d ticks", runs.Load(), ticks.Load())
		}
	}
	if text(t, db, "SELECT count(*) FROM job WHERE kind = 'off'") != "0" {
		t.Error("a job that is off ran")
	}
}

// The clock was ahead for a moment, and what was made then has a time of the future. It holds nothing up until that date.
func TestTheClockWasAhead(t *testing.T) {
	t.Parallel()
	db := testdb.Postgres(t)
	r := New(Options{DB: db, Log: slog.New(slog.DiscardHandler), Kinds: map[string]model.JobFunc{"daily": func(context.Context, []byte, func(float64)) (any, error) { return nil, nil }, "once": func(context.Context, []byte, func(float64)) (any, error) { return nil, nil }}})
	_, err := db.Exec(t.Context(), `INSERT INTO job (kind, state, unique_key, created_at, ended_at) VALUES ('daily', 'done', 'repeat', now() + interval '30 days', now() + interval '30 days');
		INSERT INTO job (kind, run_at) VALUES ('once', now() + interval '30 days'), ('soon', now() + interval '10 seconds');
		INSERT INTO job (kind, state, attempts, beat_at) VALUES ('once', 'running', 1, now() + interval '30 days')`)
	must(t, err)
	for range 3 {
		must(t, r.repeat(t.Context(), Repeat{"daily", func() time.Duration { return 24 * time.Hour }}))
		must(t, r.Once(t.Context()))
	}
	if got := text(t, db, "SELECT string_agg(kind || ' ' || state || ' ' || n, ', ' ORDER BY kind) FROM (SELECT kind, state, count(*) AS n FROM job GROUP BY kind, state) q"); got != "daily done 2, once done 2, soon waiting 1" {
		t.Errorf("the jobs are: %s", got)
	}
}

// By a clock that is years ahead every row is too old. The first run at such a time removes nothing, and says why.
func TestAWrongClockRemovesNothing(t *testing.T) {
	t.Parallel()
	db := testdb.Postgres(t)
	c := &Clean{DB: db, Audit: func() time.Duration { return 730 * 24 * time.Hour }}
	_, err := db.Exec(t.Context(), "INSERT INTO audit (at, actor, action, kind) VALUES (now() - interval '3 years', 'flo', 'changed', 'site')")
	must(t, err)
	for _, x := range []struct{ last, want string }{{"", "1"}, {"3 years", "1"}, {"3 days", "1"}, {"5 minutes", "1"}, {"-3 years", "1"}, {"1 day", "0"}} {
		if x.last != "" {
			_, err := db.Exec(t.Context(), "INSERT INTO job (kind, state, unique_key, ended_at) VALUES ('clean', 'done', 'repeat', now() - $1::interval)", x.last)
			must(t, err)
		}
		out, err := c.run(t.Context())
		must(t, err)
		if got := text(t, db, "SELECT count(*) FROM audit"); got != x.want || strings.Contains(out.(Result).Summary, "clock") != (x.want == "1") {
			t.Errorf("the last run was %q ago: %s rows stay, and the job says %q", x.last, got, out.(Result).Summary)
		}
	}
}

func TestOldRowsGo(t *testing.T) {
	t.Parallel()
	db := testdb.Postgres(t)
	run := func(sql string, args ...any) {
		t.Helper()
		_, err := db.Exec(t.Context(), sql, args...)
		must(t, err)
	}
	for _, age := range []string{"800 days", "3 days", "1 hour"} {
		run("INSERT INTO audit (at, actor, action, kind) VALUES (now() - $1::interval, 'flo', 'changed', 'site')", age)
		run("INSERT INTO audit (at, actor, action, kind) VALUES (now() - $1::interval, 'flo', 'cleared', 'audit')", age) // only this job takes one
		run("INSERT INTO search_log (at, actor, text) VALUES (now() - $1::interval, 'flo', 'x')", age)
		run("INSERT INTO sign_in_failure (sign_in, address, last_at) VALUES ($1::text, '::', now() - $1::interval)", strings.ReplaceAll(age, " ", ""))
		run("INSERT INTO host_name (address, looked_up_at) VALUES ('198.18.0.1'::inet + (random() * 60000)::int, now() - $1::interval)", age)
		run("INSERT INTO job (kind, state, unique_key, ended_at) VALUES ('often', 'done', 'repeat', now() - $1::interval)", age)
		run("INSERT INTO job (kind, state, ended_at) VALUES ('once', 'done', now() - $1::interval)", age)
		run("INSERT INTO job (kind, state, unique_key, ended_at) VALUES ('rare', 'done', 'repeat', now() - interval '99 days')")
	}
	options := config.Options()
	longest := options[slices.IndexFunc(options, func(o config.Option) bool { return o.Key == "worker.names_kept" })].Max
	run("INSERT INTO host_name (address, looked_up_at) VALUES ('2001:db8::1', now() - $1::interval - interval '1 day')", longest) // flo asks again first
	run("INSERT INTO import (kind, source_id, name, content, state, plan) SELECT 'sites', s.id, 'a.csv', 'x', 'applied', '{}' FROM source s, generate_series(1, 25) WHERE s.kind = 'csv'")
	run("INSERT INTO job (kind, state, unique_key, ended_at) VALUES ('clean', 'done', 'repeat', now() - interval '1 day')")
	c := &Clean{DB: db, Audit: func() time.Duration { return 730 * 24 * time.Hour }}
	_, err := c.run(t.Context())
	must(t, err)
	for sql, want := range map[string]string{
		"SELECT count(*) FROM audit": "4", "SELECT count(*) FROM search_log": "2", "SELECT count(*) FROM sign_in_failure": "1", "SELECT count(*) FROM host_name": "3",
		"SELECT count(*) FROM job WHERE kind = 'often'": "2", "SELECT count(*) FROM job WHERE kind = 'once'": "2",
		"SELECT count(*) FROM job WHERE kind = 'rare'": "1", "SELECT count(*) FROM import": "25", "SELECT count(*) FROM import WHERE content IS NOT NULL": "20",
	} {
		if got := text(t, db, sql); got != want {
			t.Errorf("%s: %s, want %s", sql, got, want)
		}
	}
}

// An error of a connection is one that may be gone soon, and an answer that says no is not.
func TestWhatIsAway(t *testing.T) {
	t.Parallel()
	refused := &net.OpError{Op: "dial", Err: errors.New("connection refused")}
	missing := &fs.PathError{Op: "open", Path: "as.csv", Err: syscall.ENOENT}
	for err, want := range map[error]bool{missing: false, fmt.Errorf("the AS data: %w", missing): false, &fs.PathError{Op: "write", Err: syscall.ENOSPC}: false, &net.OpError{Op: "read", Err: syscall.ECONNRESET}: true, refused: true, fmt.Errorf("the flow database: %w", refused): true, io.ErrUnexpectedEOF: true, ch.ErrClosed: true, &pgconn.PgError{Code: "57P01"}: true, &pgconn.PgError{Code: "53300"}: true,
		&ch.Exception{Code: proto.ErrAborted}: true, &ch.Exception{Code: proto.ErrSyntaxError}: false, &pgconn.PgError{Code: "42601"}: false, errors.New("no such thing"): false, Again(refused, 0): false} {
		if again, _ := errors.AsType[retry](IfAway(err)); again.away != want {
			t.Errorf("%v: %t", err, again.away)
		}
	}
	if IfAway(nil) != nil {
		t.Error("nothing went wrong")
	}
}

// A job that waits for days says why once.
func TestTheLogGetsAnErrorOnce(t *testing.T) {
	t.Parallel()
	r := New(Options{})
	for i, x := range []struct {
		state, text string
		want        bool
	}{{"waiting", "no answer", true}, {"waiting", "no answer", false}, {"waiting", "another", true}, {"failed", "another", true}, {"done", "", false}} {
		if r.news(7, x.state, x.text) != x.want {
			t.Errorf("step %d: %+v", i, x)
		}
	}
	if len(r.said) != 0 {
		t.Error("a job that ended is remembered")
	}
}

// An error can hold a whole answer of another system. The job keeps its beginning, as a text that PostgreSQL takes.
func TestALongErrorIsCut(t *testing.T) {
	t.Parallel()
	if got := words(errors.New("\x00" + strings.Repeat("é", maxError))); got != strings.Repeat("é", maxError/2) {
		t.Errorf("%d bytes stay", len(got))
	}
	if got := words(errors.New("a" + strings.Repeat("é", maxError))); len(got) != maxError-1 {
		t.Errorf("%d bytes stay where the cut is inside a letter", len(got))
	}
}

// TestTheCorrectionThatRanLast says whether the totals are right. One that has to wait and tries again has the lower number, and still it can
// run after the other one.
func TestTheCorrectionThatRanLast(t *testing.T) {
	t.Parallel()
	db := testdb.Postgres(t)
	const hour = `{"from": "2026-12-14T10:00:00Z", "to": "2026-12-14T11:00:00Z"}`
	for _, x := range []struct{ last, says string }{{"failed", "The correction of stored flows failed"}, {"done", ""}} {
		_, err := db.Exec(t.Context(), "DELETE FROM job")
		must(t, err)
		_, err = db.Exec(t.Context(), "INSERT INTO job (kind, input) VALUES ('rebuild', $1), ('rebuild', $1)", hour)
		must(t, err)
		runs := 0
		r := New(Options{DB: db, Log: slog.New(slog.DiscardHandler), Kinds: map[string]model.JobFunc{"rebuild": func(context.Context, []byte, func(float64)) (any, error) {
			switch runs++; {
			case runs == 1:
				return nil, Away(errors.New("flod does not answer"), time.Minute)
			case (runs == 3) == (x.last == "failed"): // the other one runs in between, and ends in the other way
				return nil, errors.New("no space is left")
			}
			return Result{Summary: "good"}, nil
		}}})
		must(t, r.Once(t.Context()))
		_, err = db.Exec(t.Context(), "UPDATE job SET run_at = now() WHERE state = 'waiting'")
		must(t, err)
		must(t, r.Once(t.Context()))
		if last := text(t, db, "SELECT state FROM job ORDER BY id LIMIT 1"); runs != 3 || last != x.last {
			t.Fatalf("%d runs, and the first job is %s", runs, last)
		}
		said, err := Failed(t.Context(), db)
		must(t, err)
		if !strings.HasPrefix(said, x.says) || x.says == "" && said != "" {
			t.Errorf("the last run is %s: %q", x.last, said)
		}
	}
}

// TestTheIndexOfRuns: the last good run is found by it. Else each job of a list reads the whole table.
func TestTheIndexOfRuns(t *testing.T) {
	t.Parallel()
	db := testdb.Postgres(t)
	must(t, pgx.BeginFunc(t.Context(), db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SET LOCAL enable_seqscan = off"); err != nil {
			return err
		}
		rows, err := tx.Query(t.Context(), "EXPLAIN SELECT "+LastGood+" FROM job j")
		if err != nil {
			return err
		}
		plan, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if text := strings.Join(plan, "\n"); err == nil && !strings.Contains(text, "Index Cond: ((kind = j.kind) AND (unique_key = j.unique_key) AND (state = 'done'::text))") {
			t.Errorf("the plan does not use it:\n%s", text)
		}
		return err
	}))
}
