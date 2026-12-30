package api

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// jobsOf gives the jobs of all pages of a list.
func jobsOf(b *bench, query string) (ids []int64) {
	b.t.Helper()
	for cursor := ""; ; {
		page := made[listOf[apitypes.Job]](b, b.admin, "GET", "/jobs?limit=4&"+query+cursor, nil)
		for _, x := range page.Items {
			ids = append(ids, x.Id)
		}
		if page.Next == "" {
			if page.Total != int64(len(ids)) {
				b.t.Errorf("%s: %d jobs in the pages, and a total of %d", query, len(ids), page.Total)
			}
			return ids
		}
		cursor = "&cursor=" + page.Next
	}
}

// TestTheNotableJobs: what waits or runs, what a person asked for, and the newest failure of work that had no good run since. Work is one kind
// and one key, as flo gives them.
func TestTheNotableJobs(t *testing.T) {
	b := newBench(t)
	const hour = `{"from": "2026-12-14T10:00:00Z", "to": "2026-12-14T11:00:00Z"}`
	var want []int64
	for i, x := range []struct {
		what, kind, key, state, input, by string
		shown                             bool
	}{
		{"routine that was good", "host-names", "repeat", "done", `{}`, "", false},
		{"that of an account", "discover", "0123abc", "done", `{"routers": [1]}`, "account", true},
		{"that of root or a token", "export", "", "cancelled", `{}`, "root", true},
		{"routine that failed, and was good later", "clean", "repeat", "failed", `{}`, "", false},
		{"the good one", "clean", "repeat", "done", `{}`, "", false},
		{"a source that failed, and was good later when a person asked", "read-source", "5", "failed", `{"source": 5}`, "", false},
		{"a source that fails", "read-source", "6", "failed", `{"source": 6}`, "", false},
		{"and fails again: only the newest", "read-source", "6", "failed", `{"source": 6}`, "", true},
		{"the other source is good", "read-source", "5", "done", `{"source": 5}`, "root", true},
		{"a source that fails, and only its trial is good", "read-source", "7", "failed", `{"source": 7}`, "", true},
		{"the trial: it publishes nothing", "read-source", "7 hold", "done", `{"source": 7, "hold": true}`, "root", true},
		{"a file that failed", "import-check", "5", "failed", `{"import": 5}`, "", true},
		{"another file is good", "import-check", "6", "done", `{"import": 6}`, "", false},
		{"a watched range that failed", "backward-search", "5 192.0.2.0/24", "failed", `{"watch_range": 5}`, "", true},
		{"another range is good", "backward-search", "6 192.0.2.0/25", "done", `{"watch_range": 6}`, "", false},
		{"the routers whose time had come", "discover", "scheduled", "failed", `{"routers": [1, 2]}`, "", true},
		{"a person asks another router", "discover", "4567def", "done", `{"routers": [9]}`, "account", true},
		{"a correction that failed", "rebuild", "", "failed", hour, "", true},
		{"and failed again: a person looks at each", "rebuild", "", "failed", hour, "", true},
		{"one of another time is good", "rebuild", "", "done", strings.ReplaceAll(hour, "-14T", "-15T"), "", false},
		{"routine that was good, and fails now", "host-names", "repeat", "failed", `{}`, "", true},
		{"what someone stopped", "discover", "scheduled", "cancelled", `{"routers": [2]}`, "", false},
		{"what waits", "clean", "repeat", "waiting", `{}`, "", true},
		{"what runs", "host-names", "repeat", "running", `{}`, "", true},
	} {
		var id int64
		must(t, b.db.QueryRow(t.Context(), `INSERT INTO job (kind, unique_key, state, input, actor, created_by, created_at, ended_at) SELECT $1, nullif($7, ''), $2, $3, nullif($4, ''), CASE WHEN $4 = 'account' THEN $5::bigint END, at, CASE WHEN $2 NOT IN ('waiting', 'running') THEN at END
			FROM (SELECT now() - interval '1 day' + $6 * interval '1 minute' AS at) q RETURNING id`, x.kind, x.state, x.input, x.by, b.admin.id, i, x.key).Scan(&id))
		if x.shown {
			want = append(want, id)
		}
	}
	slices.Reverse(want)
	if got := jobsOf(b, "view=notable"); !slices.Equal(got, want) {
		t.Errorf("notable: %v, want %v", got, want)
	}
	if got := jobsOf(b, "view=notable&state=failed&kind=read-source"); len(got) != 2 {
		t.Errorf("the sources that fail: %v", got)
	}
	if usual, all := jobsOf(b, ""), jobsOf(b, "view=all"); len(all) != 24 || !slices.Equal(usual, all) {
		t.Errorf("all: %v, and without a view: %v", all, usual)
	}
	_, err := b.db.Exec(t.Context(), "INSERT INTO job (kind, state, input, ended_at) VALUES ('rebuild', 'done', $1, now())", hour)
	must(t, err)
	if got := jobsOf(b, "view=notable&kind=rebuild"); len(got) != 0 {
		t.Errorf("corrections that a later one mended are there: %v", got)
	}
}

// TestAGoodRunByAClockThatWasAhead hides no failure after it, and is no date to show. The one after a failure from then mends it.
func TestAGoodRunByAClockThatWasAhead(t *testing.T) {
	b := newBench(t)
	const input = `{"from": "2026-12-14T10:00:00Z", "to": "2026-12-14T11:00:00Z"}`
	for _, x := range []struct {
		first, then string
		shown       int
	}{{"done", "failed", 1}, {"failed", "done", 0}} {
		_, err := b.db.Exec(t.Context(), `INSERT INTO job (kind, unique_key, input, state, created_at, ended_at) SELECT kind, key, $1, state, now() - ago, now() - ago
			FROM (VALUES ('clean', 'repeat'), ('rebuild', NULL)) k (kind, key), (VALUES ($2, interval '-20 days'), ($3, interval '1 hour')) s (state, ago) ORDER BY ago`, input, x.first, x.then)
		must(t, err)
		for _, kind := range []string{"clean", "rebuild"} {
			if got := jobsOf(b, "view=notable&kind="+kind); len(got) != x.shown {
				t.Errorf("%s was %s, and then %s: %v", kind, x.first, x.then, got)
			}
		}
		for _, k := range made[listOf[apitypes.JobKind]](b, b.admin, "GET", "/jobs/kinds", nil).Items {
			if k.LastGoodAt.After(time.Now()) {
				t.Errorf("%s was good last at %s", k.Kind, k.LastGoodAt)
			}
		}
		for _, j := range made[listOf[apitypes.Job]](b, b.admin, "GET", "/jobs?kind=clean", nil).Items {
			if j.LastGoodAt.After(time.Now()) {
				t.Errorf("job %d was good last at %s", j.Id, j.LastGoodAt)
			}
		}
		_, err = b.db.Exec(t.Context(), "DELETE FROM job")
		must(t, err)
	}
}

// TestTheKindsOfRoutineWork has a row for each, those whose newest failure nobody mended first. A job of a person is no routine.
func TestTheKindsOfRoutineWork(t *testing.T) {
	b := newBench(t)
	kinds := func() []apitypes.JobKind {
		list := made[listOf[apitypes.JobKind]](b, b.admin, "GET", "/jobs/kinds", nil)
		if list.Total != int64(len(list.Items)) {
			t.Errorf("%d kinds, and a total of %d", len(list.Items), list.Total)
		}
		return list.Items
	}
	if got := kinds(); len(got) != 0 {
		t.Errorf("without a job: %+v", got)
	}
	for _, x := range []struct{ kind, key, state, by, ago string }{
		{"clean", "repeat", "done", "", "960 hours"}, // the last good one stays for good
		{"clean", "repeat", "failed", "", "48 hours"},
		{"clean", "repeat", "failed", "", "24 hours"},
		{"backward-search", "5 192.0.2.0/24", "done", "", "3 hours"},
		{"host-names", "repeat", "failed", "", "3 hours"},
		{"host-names", "repeat", "done", "", "2 hours"},
		{"host-names", "repeat", "running", "", "1 hour"},
		{"read-source", "5", "failed", "", "3 hours"},
		{"read-source", "5", "done", "root", "2 hours"}, // it mends the failure
		{"import-check", "5", "failed", "", "3 hours"},
		{"import-check", "6", "done", "root", "2 hours"}, // that is another file
		{"discover", "scheduled", "waiting", "", "1 hour"},
		{"export", "", "done", "root", "1 hour"},
		{"discover", "0123abc", "failed", "root", "1 minute"},
		{"alert-test", "", "done", "", "744 hours"},
	} {
		_, err := b.db.Exec(t.Context(), `INSERT INTO job (kind, state, actor, unique_key, error, created_at, started_at, ended_at) SELECT $1, $2, nullif($3, ''), nullif($5, ''), CASE $2 WHEN 'failed' THEN 'no space is left' END, at,
			CASE WHEN $2 <> 'waiting' THEN at + interval '1 minute' END, CASE WHEN $2 IN ('done', 'failed') THEN at + interval '2 minutes' END FROM (SELECT now() - $4::interval AS at) q`, x.kind, x.state, x.by, x.ago, x.key)
		must(t, err)
	}
	ago := func(at time.Time) string {
		if at.IsZero() {
			return "never"
		}
		return time.Since(at).Round(time.Minute).String()
	}
	var got []string
	for _, x := range kinds() {
		got = append(got, fmt.Sprint(x.Kind, " ", x.Runs, " ", x.Failed, " ", x.Running, " ", ago(x.LastAt), " ", ago(x.LastGoodAt), " ", x.Error))
	}
	want := []string{
		"clean 2 2 false 23h59m0s 959h58m0s no space is left",
		"import-check 1 1 false 2h59m0s 1h58m0s no space is left",
		"backward-search 1 0 false 2h59m0s 2h58m0s ",
		"discover 1 0 false 1h0m0s never ",
		"host-names 3 1 true 59m0s 1h58m0s ",
		"read-source 1 1 false 2h59m0s 1h58m0s ",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
