// Package jobs runs the work that nobody waits for: imports, rebuilds, names and what repeats. Each piece of work is a row
// of the table job, so a restart resumes it, and it never runs twice at once. The rules stand in
// contract/postgres/0001_accounts.sql.
//
// A JobFunc may run again from its start at any time: after a crash, or when the settings database was away.
package jobs

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	maxAttempts = 3
	atOnce      = 8           // jobs of all kinds together. Of one kind only one runs
	usualLimit  = time.Hour   // how long a job may run
	stale       = time.Minute // a beat that is older belongs to a worker that is gone
	longestWait = time.Hour   // before a job begins. One that would wait for longer was made while the clock was ahead
	lost        = 45 * time.Second
	oneTick     = 5 * time.Minute
)

// Ahead is how much later than a change of the settings a rebuild begins: until then the collector may store flows by the old
// ones. It looks for new settings every 2 seconds.
const Ahead = 10 * time.Second

// Repeat is a job that comes back by itself.
type Repeat struct {
	Kind  string
	Every func() time.Duration // from one start to the next. 0: not at all
}

// Tick is work that is too small for a row: it leaves none.
type Tick struct {
	Name  string // for the log
	Every time.Duration
	Do    func(context.Context) error
}

// Options say what a Runner does.
type Options struct {
	DB      *pgxpool.Pool
	Log     *slog.Logger
	Kinds   map[string]model.JobFunc
	Limits  map[string]time.Duration // of the kinds that may run for longer than an hour
	Repeats []Repeat
	Ticks   []Tick
	Poll    time.Duration // between two looks for work. 0: a second
	Beat    time.Duration // between two signs of life. 0: 5 seconds
}

// Runner takes jobs one after the other, and runs those of different kinds side by side.
type Runner struct {
	o     Options
	mu    sync.Mutex
	busy  map[string]int64 // kind to the job that runs
	said  map[int64]string // the error of each job that waits, so that the log gets it once
	awake chan struct{}    // a job ended, so another one of its kind may begin
	all   sync.WaitGroup
}

// New makes a Runner.
func New(o Options) *Runner {
	if o.Poll == 0 {
		o.Poll = time.Second
	}
	if o.Beat == 0 {
		o.Beat = 5 * time.Second
	}
	return &Runner{o: o, busy: map[string]int64{}, said: map[int64]string{}, awake: make(chan struct{}, 1)}
}

// Run works until ctx ends, and returns when every job has stopped. A settings database that is away stops nothing: the
// runner goes on when it is back.
func (r *Runner) Run(ctx context.Context) error {
	for _, t := range r.o.Ticks {
		r.all.Go(func() { r.tick(ctx, t) })
	}
	wait := time.NewTicker(r.o.Poll)
	defer wait.Stop()
	away := false
	for ctx.Err() == nil {
		err := r.round(ctx)
		if err != nil && !away && ctx.Err() == nil {
			r.o.Log.Warn("the settings database does not answer, so no job begins", "error", err)
		}
		away = err != nil
		select {
		case <-ctx.Done():
		case <-wait.C:
		case <-r.awake:
		}
	}
	r.all.Wait()
	return nil
}

// Once does the jobs that wait, one after the other, and returns.
func (r *Runner) Once(ctx context.Context) error {
	if err := r.revive(ctx); err != nil {
		return err
	}
	for {
		j, err := r.next(ctx)
		if j == nil || err != nil {
			return err
		}
		r.run(ctx, j)
	}
}

// round gives back what a dead worker left, adds what is due, and begins all that may begin.
func (r *Runner) round(ctx context.Context) error {
	if err := r.revive(ctx); err != nil {
		return err
	}
	for _, x := range r.o.Repeats {
		if err := r.repeat(ctx, x); err != nil {
			return err
		}
	}
	for {
		j, err := r.next(ctx)
		if j == nil || err != nil {
			return err
		}
		r.all.Go(func() { r.run(ctx, j) })
	}
}

// revive lets a job begin again whose worker stopped. After the last attempt it fails: a job that uses up the memory must not
// stop everything else for ever.
func (r *Runner) revive(ctx context.Context) error {
	r.mu.Lock()
	mine := slices.AppendSeq([]int64{}, maps.Values(r.busy))
	r.mu.Unlock()
	_, err := r.o.DB.Exec(ctx, `UPDATE job SET state = CASE WHEN attempts >= $1 THEN 'failed' ELSE 'waiting' END, ended_at = CASE WHEN attempts >= $1 THEN now() END,
		error = 'flo-worker stopped while this job ran, ' || attempts || CASE WHEN attempts = 1 THEN ' time.' ELSE ' times.' END || CASE WHEN attempts >= $1 THEN ' Look at journalctl -u flo-worker, then start the job again.' ELSE '' END
		WHERE state = 'running' AND coalesce(beat_at, started_at, created_at) NOT BETWEEN now() - $2::interval AND now() + $2::interval AND id <> ALL($3)`, maxAttempts, stale, mine)
	return err
}

// repeated is the key of a job that repeats: one of its kind waits or runs at most.
const repeated = "repeat"

// repeat adds a job whose time has come. One from the future does not count: the clock was ahead when it was made.
func (r *Runner) repeat(ctx context.Context, x Repeat) error {
	every := x.Every()
	if every <= 0 {
		return nil
	}
	_, err := r.o.DB.Exec(ctx, `INSERT INTO job (kind, unique_key) SELECT $1, $2 WHERE NOT EXISTS (SELECT FROM job
		WHERE kind = $1 AND unique_key = $2 AND (state IN ('waiting', 'running') OR created_at BETWEEN now() - $3::interval AND now())) ON CONFLICT DO NOTHING`, x.Kind, repeated, every)
	return err
}

type job struct {
	id       int64
	kind     string
	input    []byte
	attempts int
	age      time.Duration // since it was made
}

// next takes the job that has waited for the longest time, of a kind that does not run now. nil: there is none.
func (r *Runner) next(ctx context.Context) (*job, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.busy) >= atOnce {
		return nil, nil
	}
	var free []string
	for kind := range r.o.Kinds {
		if _, runs := r.busy[kind]; !runs {
			free = append(free, kind)
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	// The answer is heard also when flo-worker stops meanwhile. Else the database gives the job to nobody: it waits for a minute, and loses a try.
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), lost/3)
	defer stop()
	j := new(job)
	err := r.o.DB.QueryRow(ctx, `UPDATE job SET state = 'running', attempts = attempts + 1, progress = 0, error = NULL, started_at = now(), beat_at = now()
		WHERE id = (SELECT id FROM job WHERE state = 'waiting' AND (run_at <= now() OR run_at > now() + $2::interval) AND kind = ANY($1) ORDER BY run_at, id LIMIT 1 FOR UPDATE SKIP LOCKED)
		RETURNING id, kind, input, attempts, now() - created_at`, free, longestWait).Scan(&j.id, &j.kind, &j.input, &j.attempts, &j.age)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.busy[j.kind] = j.id
	return j, nil
}

// tick does a small piece of work at once, and then again and again. The log gets the first error, and not each one.
func (r *Runner) tick(ctx context.Context, t Tick) {
	wait := time.NewTicker(t.Every)
	defer wait.Stop()
	failed := false
	for {
		one, stop := context.WithTimeout(ctx, oneTick)
		err := r.guard(t.Name, func() error { return t.Do(one) })
		stop()
		if err != nil && !failed && ctx.Err() == nil {
			r.o.Log.Warn("flo-worker cannot do a part of its work, and tries again", "work", t.Name, "every", t.Every, "error", err)
		} else if err == nil && failed {
			r.o.Log.Info("that part of the work goes on again", "work", t.Name)
		}
		failed = err != nil
		select {
		case <-ctx.Done():
			return
		case <-wait.C:
		}
	}
}
