package api

import (
	"bytes"
	"context"
	"encoding/csv"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func ended(w *bench, who person, id int64) apitypes.Export {
	w.t.Helper()
	var x apitypes.Export
	eventually(w.t, "the export ends", func() bool {
		x = made[apitypes.Export](w, who, "GET", "/exports/"+text(id), nil)
		return x.State == "done" || x.State == "failed"
	})
	return x
}

var flowsOfADay = apitypes.ExportRequest{Format: "csv", Flows: model.FlowQuery{View: "all", Time: model.TimeRange{Last: "24h"}}}

func TestAnExport(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	x := made[apitypes.Export](w.bench, w.reader, "POST", "/exports", flowsOfADay)
	x = ended(w.bench, w.reader, x.Id)
	if x.State != "done" || x.Rows != 6 || x.Bytes == 0 || !strings.HasSuffix(x.FileName, ".csv") || x.ExpiresAt.Before(time.Now().Add(23*time.Hour)) {
		t.Fatalf("%+v", x)
	}
	r := w.send(w.reader, "GET", "/exports/"+text(x.Id)+"/file", nil)
	rows, err := csv.NewReader(strings.NewReader(string(r.body))).ReadAll()
	if err != nil || len(rows) != 7 || int64(len(r.body)) != x.Bytes || !strings.Contains(r.header.Get("Content-Disposition"), x.FileName) {
		t.Errorf("the file has %d rows and %d bytes, %v: %v", len(rows), len(r.body), r.header, err)
	}
	for name, who := range map[string]person{"another person": w.operator, "an admin": w.admin} {
		w.wants(who, "GET", "/exports/"+text(x.Id), nil, 404, "not_found")
		if r := w.send(who, "GET", "/exports/"+text(x.Id)+"/file", nil); r.status != 404 {
			t.Errorf("%s gets the file: %d", name, r.status)
		}
	}
	bad := made[apitypes.Export](w.bench, w.reader, "POST", "/exports", apitypes.ExportRequest{Format: "csv", Flows: model.FlowQuery{View: "all", Search: "threat", Time: model.TimeRange{Last: "24h"}}})
	if bad = ended(w.bench, w.reader, bad.Id); bad.State != "failed" || !strings.Contains(bad.Error, "does not see these ranges") {
		t.Errorf("%+v", bad)
	}
	if n := w.count("SELECT count(*) FROM audit WHERE action = 'exported' AND account_id = $1", w.reader.id); n != 2 {
		t.Errorf("the audit has %d exports", n)
	}
	w.wants(w.reader, "POST", "/exports", apitypes.ExportRequest{Format: "csv"}, 400, "invalid")
	// A file that was made with more rights than the person has now stays closed.
	mine := made[apitypes.Export](w.bench, w.operator, "POST", "/exports", flowsOfADay)
	ended(w.bench, w.operator, mine.Id)
	_, err = w.db.Exec(t.Context(), "UPDATE account SET role = 'read-only' WHERE id = $1", w.operator.id)
	must(t, err)
	w.wants(w.operator, "GET", "/exports/"+text(mine.Id)+"/file", nil, 403, "refused")
	// After a day the row and the file go, and no other file.
	folder := w.s.Config().Text("query.export_directory")
	must(t, os.WriteFile(filepath.Join(folder, "notes.txt"), []byte("not an export"), 0o600))
	_, err = w.db.Exec(t.Context(), "UPDATE export SET at = now() - interval '25 hours'")
	must(t, err)
	must(t, w.s.exports.tidy(t.Context()))
	left, err := os.ReadDir(folder)
	if err != nil || len(left) != 1 || left[0].Name() != "notes.txt" {
		t.Errorf("the folder has %v %v", left, err)
	}
	w.wants(w.reader, "GET", "/exports/"+text(x.Id), nil, 404, "not_found")
}

func (b *bench) count(sql string, args ...any) (n int) {
	b.t.Helper()
	must(b.t, b.db.QueryRow(b.t.Context(), sql, args...).Scan(&n))
	return n
}

// TestAnOutageIsSaidOnce: flo-api looks for exports every few seconds, also while the settings database is away for a weekend.
func TestAnOutageIsSaidOnce(t *testing.T) {
	b := newBench(t)
	var log bytes.Buffer
	b.s.Log = slog.New(slog.NewTextHandler(&log, nil))
	x := &exports{s: b.s, wake: make(chan struct{}), mine: map[int64]bool{}, writing: map[int64]int64{}}
	db := b.s.DB
	closed, err := pgxpool.NewWithConfig(t.Context(), db.Config())
	must(t, err)
	closed.Close()
	b.s.DB = closed
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() { defer close(ended); x.run(ctx) }()
	for range 3 {
		x.wake <- struct{}{} // it takes this only after a look
	}
	stop()
	<-ended
	b.s.DB = db
	if n := strings.Count(log.String(), "\n"); n != 3 {
		t.Errorf("%d lines, want one for each of 3 things:\n%s", n, log.String())
	}
}

// TestTheLimitsOfExports: two at a time for one person, and a space for the files of all.
func TestTheLimitsOfExports(t *testing.T) {
	b := newBench(t, `query.export_total = "10 MB"`)
	b.s.exports.busy.Store(exportsAtOnce) // so none begins
	for range exportsOfOne {
		made[apitypes.Export](b, b.reader, "POST", "/exports", flowsOfADay)
	}
	b.wants(b.reader, "POST", "/exports", flowsOfADay, 429, "too_many")
	x := made[apitypes.Export](b, b.operator, "POST", "/exports", flowsOfADay)
	job := int64(b.count("SELECT job_id FROM export WHERE id = $1", x.Id))
	if r := b.send(b.admin, "POST", "/jobs/"+text(job)+"/cancel", nil); r.status != 204 {
		t.Errorf("%d %s", r.status, r.body)
	}
	b.wants(b.admin, "POST", "/jobs/"+text(job)+"/cancel", nil, http.StatusConflict, "ended")
	if x = made[apitypes.Export](b, b.operator, "GET", "/exports/"+text(x.Id), nil); x.State != "failed" || x.Error != "An admin stopped it." {
		t.Errorf("%+v", x)
	}
	if jobs := made[listOf[apitypes.Job]](b, b.admin, "GET", "/jobs?kind=export&limit=2", nil); jobs.Total != 3 || len(jobs.Items) != 2 || jobs.Next == "" || jobs.Items[0].State != "cancelled" {
		t.Errorf("%+v", jobs)
	}
	_, err := b.db.Exec(t.Context(), "UPDATE export SET bytes = 11 << 20 WHERE id = $1", x.Id)
	must(t, err)
	r := b.wants(b.admin, "POST", "/exports", flowsOfADay, 429, "too_many")
	if !strings.Contains(string(r.body), "The next file goes at") {
		t.Errorf("it does not say when there is room: %s", r.body)
	}
	b.s.exports.busy.Store(0)
	b.s.exports.look()
	for id := range int64(2) {
		if x := ended(b, b.reader, id+1); x.State != "failed" || !strings.Contains(x.Error, "used up") {
			t.Errorf("%+v", x)
		}
	}
}

// TestAnExportOnAFullDisk names the disk, and not the flow database.
func TestAnExportOnAFullDisk(t *testing.T) {
	b := newBench(t)
	b.s.exports.busy.Store(exportsAtOnce) // so it does not begin
	b.s.exports.wake <- struct{}{}        // waits until the look is over that began before that line
	x := made[apitypes.Export](b, b.reader, "POST", "/exports", flowsOfADay)
	job := int64(b.count("SELECT id FROM job WHERE kind = 'export'"))
	b.s.exports.mu.Lock()
	b.s.exports.mine[job] = true // else the look of flo, which the new export woke, takes it for one that nobody works on
	b.s.exports.mu.Unlock()
	b.s.exports.wake <- struct{}{} // and here too
	b.count("UPDATE job SET state = 'running' WHERE id = $1 RETURNING id", job)
	must(t, b.s.exports.end(t.Context(), &exportJob{id: x.Id, job: job, name: x.FileName}, 0, 0, &fs.PathError{Op: "write", Path: "export-1.csv", Err: syscall.ENOSPC}))
	if x = made[apitypes.Export](b, b.reader, "GET", "/exports/"+text(x.Id), nil); x.State != "failed" || !strings.Contains(x.Error, "The disk for exports has no space left.") {
		t.Errorf("%+v", x)
	}
}
