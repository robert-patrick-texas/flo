package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// exports makes the files in the background. Each one is a row of the table job, so the page Jobs shows it and an admin can
// stop it. flo-worker leaves this kind alone: only flo-api has the question layer with the rights of the person.
type exports struct {
	s    *Server
	wake chan struct{}
	all  sync.WaitGroup
	busy atomic.Int32

	mu      sync.Mutex
	mine    map[int64]bool  // the jobs that run here
	stored  int64           // bytes of the files that are done, as of the last count
	writing map[int64]int64 // by job: the bytes of the files that stored does not have
}

const (
	filePrefix     = "export-" // of every file in query.export_directory. Nothing else there is ever removed
	exportBeat     = 5 * time.Second
	exportLook     = 15 * time.Second
	exportAttempts = 3
)

// path is the file of an export: its number, with the ending of the name that the person sees.
func (x *exports) path(id int64, name string) string {
	return filepath.Join(x.s.Config().Text("query.export_directory"), filePrefix+strconv.FormatInt(id, 10)+filepath.Ext(name))
}

// look begins what waits, at once and not only at the next look.
func (x *exports) look() {
	select {
	case x.wake <- struct{}{}:
	default: // it looks already
	}
}

// again puts the exports back in line that run by their row, and not here: flo-api stopped while it made the file, or the settings
// database did not take the end.
func (x *exports) again(ctx context.Context) error {
	x.mu.Lock()
	mine := slices.Collect(maps.Keys(x.mine))
	x.mu.Unlock()
	_, err := x.s.DB.Exec(ctx, `UPDATE job SET state = CASE WHEN attempts >= $2 THEN 'failed' ELSE 'waiting' END, ended_at = CASE WHEN attempts >= $2 THEN now() END,
		error = 'flo-api stopped while it made this file, or could not store its end.' WHERE kind = $1 AND state = 'running' AND NOT id = ANY(coalesce($3, '{}'::bigint[]))`, exportKind, exportAttempts, mine)
	return err
}

// count reads how much the files that are done take. One that ended before the count began is in it, and no longer in writing.
func (x *exports) count(ctx context.Context) error {
	x.mu.Lock()
	var over []int64
	for job := range x.writing {
		if !x.mine[job] {
			over = append(over, job)
		}
	}
	x.mu.Unlock()
	var stored int64
	if err := x.s.DB.QueryRow(ctx, "SELECT coalesce(sum(bytes), 0) FROM export").Scan(&stored); err != nil {
		return err
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.stored = stored
	for _, job := range over {
		delete(x.writing, job)
	}
	return nil
}

// take asks for n bytes more for the file of a job: all files together stay inside query.export_total, also those that are
// written at the same time.
func (x *exports) take(job, n int64) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	all := x.stored + n
	for _, size := range x.writing {
		all += size
	}
	if all > x.s.Config().Size("query.export_total") {
		return false
	}
	x.writing[job] += n
	return true
}

// run takes the exports that wait, until ctx ends. It alone calls again, count and next.
func (x *exports) run(ctx context.Context) {
	defer x.all.Wait()
	tick := time.NewTicker(exportLook)
	defer tick.Stop()
	failing := map[string]bool{}
	warn := func(what string, err error) { // the settings database can be away for days: once is enough, until it works again
		if err != nil && !failing[what] && ctx.Err() == nil {
			x.s.Log.Warn(what, "error", err)
		}
		failing[what] = err != nil
	}
	for ctx.Err() == nil {
		warn("the exports of before cannot be read", errors.Join(x.again(ctx), x.count(ctx)))
		for x.busy.Load() < exportsAtOnce {
			more, err := x.next(ctx)
			warn("the exports that wait cannot be read", err)
			if !more {
				break
			}
		}
		warn("old exports cannot be removed", x.tidy(ctx))
		select {
		case <-ctx.Done():
		case <-tick.C:
		case <-x.wake:
		}
	}
}

type exportJob struct {
	id, job int64
	name    string
	order   exportOrder
	viewer  model.Viewer
}

func (x *exports) next(ctx context.Context) (bool, error) {
	var e exportJob
	var raw []byte
	var account, token *int64
	err := x.s.DB.QueryRow(ctx, `WITH j AS (UPDATE job SET state = 'running', attempts = attempts + 1, error = NULL, started_at = now(), beat_at = now()
		WHERE id = (SELECT id FROM job WHERE kind = $1 AND state = 'waiting' ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED) RETURNING id)
		SELECT x.id, j.id, x.file_name, x.request, x.account_id, x.token_id, x.actor FROM j JOIN export x ON x.job_id = j.id`, exportKind).Scan(&e.id, &e.job, &e.name, &raw, &account, &token, &e.viewer.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(raw, &e.order); err != nil {
		return true, x.end(ctx, &e, 0, 0, fmt.Errorf("the request cannot be read: %w", err))
	}
	e.viewer.Role, e.viewer.Key = e.order.Role, "root"
	if account != nil {
		e.viewer.Account, e.viewer.Key = *account, fmt.Sprintf("account:%d", *account)
	} else if token != nil {
		e.viewer.Key = fmt.Sprintf("token:%d", *token)
	}
	x.busy.Add(1)
	x.mu.Lock()
	x.mine[e.job], x.writing[e.job] = true, 0
	x.mu.Unlock()
	x.all.Go(func() {
		defer x.look()
		defer x.busy.Add(-1)
		defer func() {
			x.mu.Lock()
			defer x.mu.Unlock()
			delete(x.mine, e.job)
		}()
		rows, size, err := x.make(ctx, &e)
		if err != nil { // its file is gone, so the others may have the space at once
			x.mu.Lock()
			delete(x.writing, e.job)
			x.mu.Unlock()
		}
		if ctx.Err() != nil {
			return // flo-api stops: the export begins again at the next start
		}
		if err := x.end(ctx, &e, rows, size, err); err != nil {
			x.s.Log.Error("the end of an export cannot be stored", "export", e.id, "error", err)
		}
	})
	return true, nil
}

var errSpace = apitypes.NotPossible("The space for exports is used up.", "Export less, or wait until older files go. Each one goes after a day.")

var errDisk = apitypes.NotPossible("The disk for exports has no space left.", "Tell an admin: it is the disk of query.export_directory.")

// room stops a file that would take more than all exports together may have.
type room struct {
	x    *exports
	job  int64
	f    *os.File
	size int64
}

func (r *room) Write(p []byte) (int, error) {
	if !r.x.take(r.job, int64(len(p))) {
		return 0, errSpace
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

// make writes the file. A job that somebody stopped ends it.
func (x *exports) make(ctx context.Context, e *exportJob) (rows, size int64, err error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	go x.beat(ctx, e.job, stop)
	path := x.path(e.id, e.name)
	if err := remove(path); err != nil {
		return 0, 0, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, 0, err
	}
	to := &room{x: x, job: e.job, f: f}
	rows, watched, err := x.s.Questions.Export(ctx, e.viewer, e.order.Request, to)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return 0, 0, errors.Join(err, remove(path))
	}
	who := audit.Actor{Viewer: e.viewer}
	if strings.HasPrefix(who.Key, "token:") {
		who.Name = strings.TrimPrefix(who.Name, "token ") // the audit adds the word again
	}
	x.s.searches.sawBy(ctx, who, watched)
	return rows, to.size, nil
}

func remove(path string) error {
	if !strings.HasPrefix(filepath.Base(path), filePrefix) {
		return fmt.Errorf("%s is no file of an export", path)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// beat shows that the job is alive, and stops it when an admin cancelled it.
func (x *exports) beat(ctx context.Context, job int64, stop func()) {
	tick := time.NewTicker(exportBeat)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		tag, err := x.s.DB.Exec(ctx, "UPDATE job SET beat_at = now() WHERE id = $1 AND state = 'running'", job)
		if err == nil && tag.RowsAffected() == 0 {
			stop()
			return
		}
	}
}

// end stores how it went. A job that was stopped stays so, and its file goes.
func (x *exports) end(ctx context.Context, e *exportJob, rows, size int64, failed error) error {
	state, words := "done", ""
	if failed != nil {
		state = "failed"
		if errors.Is(failed, syscall.ENOSPC) {
			failed = errors.Join(failed, errDisk)
			x.s.Log.Error("the disk of query.export_directory is full", "export", e.id, "error", failed)
		}
		if p, ok := errors.AsType[apitypes.Problem](failed); ok {
			words = p.Text()
		} else if words = "flo could not write the file. Look at journalctl -u flo-api."; !errors.Is(failed, context.Canceled) {
			x.s.Log.Error("an export failed", "export", e.id, "error", failed)
		}
	}
	return pgx.BeginFunc(ctx, x.s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "UPDATE job SET state = $2, progress = CASE $2 WHEN 'done' THEN 1 ELSE progress END, error = nullif($3, ''), ended_at = now(), result = jsonb_build_object('summary', $4::text) WHERE id = $1 AND state = 'running'",
			e.job, state, words, fmt.Sprintf("%d rows for %s", rows, e.viewer.Name))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return remove(x.path(e.id, e.name))
		}
		_, err = tx.Exec(ctx, "UPDATE export SET rows = $2, bytes = $3 WHERE id = $1", e.id, rows, size)
		return err
	})
}

// tidy removes what is older than a day, and files that no row knows.
func (x *exports) tidy(ctx context.Context) error {
	if _, err := x.s.DB.Exec(ctx, "DELETE FROM export x USING job j WHERE j.id = x.job_id AND x.at < now() - $1::interval AND j.state NOT IN ('waiting', 'running')", exportKept); err != nil {
		return err
	}
	// The files first: a new export has its row before its file.
	files, err := filepath.Glob(filepath.Join(filepath.Dir(x.path(0, "")), filePrefix+"*"))
	if err != nil {
		return err
	}
	rows, err := x.s.DB.Query(ctx, "SELECT id, file_name FROM export")
	if err != nil {
		return err
	}
	known := map[string]bool{}
	var id int64
	var name string
	if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { known[x.path(id, name)] = true; return nil }); err != nil {
		return err
	}
	for _, f := range files {
		if !known[f] {
			err = errors.Join(err, remove(f))
		}
	}
	return err
}
