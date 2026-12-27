package jobs

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"runtime/debug"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Result is what a job did, in words. Every job gives one, or a type that has the field summary too: the page Jobs shows it.
type Result struct {
	Summary string `json:"summary"`
}

type retry struct {
	error
	wait time.Duration
	away bool
}

func (r retry) Unwrap() error { return r.error }

// Again marks an error that may be gone after a while. The job begins once more then, as long as it has attempts left.
func Again(err error, wait time.Duration) error { return retry{err, wait, false} }

// Away marks an error of something that is away for now: a database that is down, or a collector that holds its delivery for another job.
// The job waits for it, and such a try does not count. After patience it does.
func Away(err error, wait time.Duration) error { return retry{err, wait, true} }

// patience is how long a job waits for what is away. A flow database may be down for a weekend.
const patience = 3 * 24 * time.Hour

// IfAway marks an error of a connection with Away, and leaves every other one as it is.
func IfAway(err error) error {
	if _, marked := errors.AsType[retry](err); marked || err == nil {
		return err
	}
	fault, network := errors.AsType[net.Error](err)
	if _, bare := fault.(syscall.Errno); bare { // that of a file: a connection has a net.OpError around it
		network = false
	}
	p, said := errors.AsType[*pgconn.PgError](err)
	switch {
	case network, errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, net.ErrClosed), errors.Is(err, ch.ErrClosed),
		ch.IsErr(err, proto.ErrAborted, proto.ErrTooManySimultaneousQueries),              // it stops, or has too much to do
		said && slices.Contains([]string{"08", "53", "57"}, p.Code[:min(2, len(p.Code))]): // the same of PostgreSQL
		return Away(err, time.Minute)
	}
	return err
}

type idKey struct{}

// ID gives the number of the job that a JobFunc works for. 0: there is none.
func ID(ctx context.Context) int64 {
	id, _ := ctx.Value(idKey{}).(int64)
	return id
}

// Keep writes down what the next try of a job must know of this one. Kept gives it back, and an empty T to the first try.
func Keep(ctx context.Context, db *pgxpool.Pool, what any) error {
	_, err := db.Exec(ctx, "UPDATE job SET kept = $2 WHERE id = $1", ID(ctx), what)
	return err
}

// Kept is described at Keep.
func Kept[T any](ctx context.Context, db *pgxpool.Pool) (out T, err error) {
	err = db.QueryRow(ctx, "SELECT coalesce((SELECT kept FROM job WHERE id = $1), '{}')", ID(ctx)).Scan(&out)
	return out, err
}

var (
	errCancelled = errors.New("someone stopped this job")
	errLost      = errors.New("the settings database was away for too long")
	errLimit     = errors.New("the job ran for longer than flo allows")
)

// run does one job from its start to its end.
func (r *Runner) run(ctx context.Context, j *job) {
	defer func() {
		r.mu.Lock()
		delete(r.busy, j.kind)
		r.mu.Unlock()
		select {
		case r.awake <- struct{}{}:
		default:
		}
	}()
	limit := cmp.Or(r.o.Limits[j.kind], usualLimit)
	work, stop := context.WithTimeoutCause(context.WithValue(ctx, idKey{}, j.id), limit, errLimit)
	defer stop()
	work, cancel := context.WithCancelCause(work)
	defer cancel(nil)
	var progress atomic.Uint64
	ended := make(chan struct{})
	go func() {
		r.beat(work, j, &progress, cancel)
		close(ended)
	}()
	var result any
	err := r.guard(j.kind, func() (err error) {
		result, err = r.o.Kinds[j.kind](work, j.input, func(p float64) { progress.Store(math.Float64bits(min(max(p, 0), 1))) })
		return err
	})
	stopped := errors.Is(context.Cause(work), errCancelled)
	if ctx.Err() == nil {
		err = Why(work, err)
	}
	cancel(nil)
	<-ended
	r.end(ctx, j, result, err, stopped)
}

// unfinished is an error of Finish.
type unfinished struct{ error }

func (u unfinished) Unwrap() error { return u.error }

// Finish does a part of a job that must not end half way. A person who stops the job stops it behind this part.
func Finish(ctx context.Context, do func(context.Context) error) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	part, cancel := context.WithCancelCause(context.WithoutCancel(ctx))
	defer cancel(nil)
	forget := context.AfterFunc(ctx, func() {
		if cause := context.Cause(ctx); !errors.Is(cause, errCancelled) {
			cancel(cause)
		}
	})
	defer forget()
	if err := do(part); err != nil {
		return unfinished{err}
	}
	return nil
}

// Why gives the cause of an error in a job that was ended from outside: it says more than "context canceled". An error of Finish stays.
func Why(ctx context.Context, err error) error {
	cause := context.Cause(ctx)
	if _, own := errors.AsType[unfinished](err); err == nil || cause == nil || own || errors.Is(err, cause) {
		return err
	}
	return cause
}

// guard turns a panic into an error: a fault in one job must not end the others. The log gets the place.
func (r *Runner) guard(what string, do func() error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			r.o.Log.Error("a fault in flo", "work", what, "fault", p, "stack", string(debug.Stack()))
			err = fmt.Errorf("a fault in flo: %v. Look at journalctl -u flo-worker, and report it", p)
		}
	}()
	return do()
}

// beat says that the job is alive, and learns that someone stopped it.
func (r *Runner) beat(ctx context.Context, j *job, progress *atomic.Uint64, cancel context.CancelCauseFunc) {
	wait := time.NewTicker(r.o.Beat)
	defer wait.Stop()
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-wait.C:
		}
		one, stop := context.WithTimeout(ctx, lost/3)
		tag, err := r.o.DB.Exec(one, "UPDATE job SET beat_at = now(), progress = $3 WHERE id = $1 AND attempts = $2 AND state = 'running'", j.id, j.attempts, float32(math.Float64frombits(progress.Load())))
		stop()
		switch {
		case err == nil && tag.RowsAffected() == 0:
			cancel(errCancelled)
			return
		case err == nil:
			last = time.Now()
		case time.Since(last) > lost: // soon another worker may take it
			cancel(errLost)
			return
		}
	}
}

// end writes down how a job ended. One that was stopped too late did all of its work, so it is done.
func (r *Runner) end(ctx context.Context, j *job, result any, err error, stopped bool) {
	state, text, wait := "done", "", time.Duration(0)
	raw, bad := json.Marshal(result)
	err = cmp.Or(err, bad)
	again, temporary := errors.AsType[retry](err)
	switch {
	case err == nil:
	case errors.Is(err, errCancelled):
		r.o.Log.Info("a job was stopped", "kind", j.kind, "job", j.id)
		if err == errCancelled {
			return
		}
		state, text = "cancelled", words(err) // it says how far it came
	case stopped: // a part that had to be whole is not, and nobody wants another try
		state, text = "failed", words(err)
	case ctx.Err() != nil: // flo-worker ends: that is no fault of the job
		state, j.attempts = "waiting", j.attempts-1
	case temporary && again.away && j.age < patience:
		state, text, wait, j.attempts = "waiting", words(err), again.wait, j.attempts-1
	case errors.Is(err, errLost), temporary && j.attempts < maxAttempts:
		state, text, wait = "waiting", words(err), again.wait
	default:
		state, text = "failed", words(err)
	}
	if r.news(j.id, state, text) && state != "cancelled" {
		r.o.Log.Warn("a job did not end well", "kind", j.kind, "job", j.id, "state", state, "error", err)
	}
	if err != nil {
		raw = nil
	}
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer stop()
	for {
		_, err := r.o.DB.Exec(ctx, `UPDATE job SET state = $2, result = $3, error = nullif($4, ''), attempts = $5, run_at = now() + $6::interval,
			progress = CASE WHEN $2 = 'done' THEN 1 ELSE progress END, ended_at = CASE WHEN $2 <> 'waiting' THEN now() END WHERE id = $1 AND (state = 'running' OR state = 'cancelled' AND $2 <> 'waiting')`,
			j.id, state, raw, text, j.attempts, wait)
		if err == nil {
			return
		}
		select {
		case <-ctx.Done():
			r.o.Log.Warn("the end of a job was not saved, so it runs again", "kind", j.kind, "job", j.id, "error", err)
			return
		case <-time.After(time.Second):
		}
	}
}

// news says whether the log does not have an error yet: a job may wait for days, and says the same each minute.
func (r *Runner) news(id int64, state, text string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	is := text != "" && (state == "failed" || r.said[id] != text)
	if delete(r.said, id); state == "waiting" {
		r.said[id] = text
	}
	return is
}

// maxError is how much of an error a job keeps, in bytes. The log has all of it.
const maxError = 2000

// words gives an error as a text that PostgreSQL takes.
func words(err error) string {
	text := strings.ReplaceAll(err.Error(), "\x00", "")
	return strings.ToValidUTF8(text[:min(len(text), maxError)], "")
}
