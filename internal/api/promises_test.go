package api

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Tests of what PT-09 and docs/design/operations.md promise of every answer, connection and change.

// TestTheAuditOfWork: who stopped a job, corrected stored flows or took a file of settings away stands in the audit.
func TestTheAuditOfWork(t *testing.T) {
	b := newBench(t)
	line := func(action, kind, name string) {
		t.Helper()
		var n int
		must(t, b.db.QueryRow(t.Context(), "SELECT count(*) FROM audit WHERE action = $1 AND kind = $2 AND name = $3 AND account_id = $4", action, kind, name, b.admin.id).Scan(&n))
		if n != 1 {
			t.Errorf("the audit has %d lines of %s %s %s", n, action, kind, name)
		}
	}
	now := b.clock.Now().UTC().Truncate(time.Hour)
	job := made[apitypes.JobRef](b, b.admin, "POST", "/rebuilds", apitypes.Rebuild{Kind: "category", From: now.Add(-2 * time.Hour), To: now.Add(-time.Hour), Reason: "a new rule"})
	line("corrected", "category", "stored flows")
	made[apitypes.Job](b, b.admin, "GET", "/jobs/"+text(job.JobId), nil)
	if r := b.send(b.admin, "POST", "/jobs/"+text(job.JobId)+"/cancel", nil); r.status != http.StatusNoContent {
		t.Fatalf("%d %s", r.status, r.body)
	}
	line("changed", "job", "rebuild")
	if r := b.send(b.admin, "GET", "/csv/ranges", nil); r.status != http.StatusOK {
		t.Fatalf("%d %s", r.status, r.body)
	}
	line("exported", "csv", "ranges")
}

// TestAFaultThatNobodyForesaw goes to the log. The answer tells nothing of it: it can hold a query, a path or a secret.
func TestAFaultThatNobodyForesaw(t *testing.T) {
	b := newBench(t)
	r, err := http.NewRequestWithContext(t.Context(), "GET", "/api/v1/sites", nil)
	must(t, err)
	p := b.s.problem(r, errors.New("made-up-secret"))
	if p.Status != http.StatusInternalServerError || strings.Contains(p.Text()+p.Title+p.Next, "made-up-secret") {
		t.Errorf("%+v", p)
	}
}

// TestTheLogHasNoSecret: neither a fault that nobody foresaw nor a handler that breaks writes a session or a token to the journal. The person
// gets words in place of a closed connection, and the journal has a line.
func TestTheLogHasNoSecret(t *testing.T) {
	b := newBench(t)
	var log bytes.Buffer
	s := b.server(b.flows)
	s.Log = slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	r := b.request(person{secret: "flo-session_made-up"}, "GET", "/sites", nil)
	s.refuse(httptest.NewRecorder(), r, errors.New("nobody foresaw this"))
	w := httptest.NewRecorder()
	s.guard(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("it breaks here") })).ServeHTTP(w, r)
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "flo could not do this.") || strings.Contains(w.Body.String(), "breaks here") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	for _, line := range []string{"a request failed", "nobody foresaw this", "a request broke", "it breaks here"} {
		if !strings.Contains(log.String(), line) {
			t.Errorf("the log lacks %q:\n%s", line, log.String())
		}
	}
	if strings.Contains(log.String(), "made-up") {
		t.Errorf("a secret is in the log:\n%s", log.String())
	}
}

// deadline is an answer that notes how long the other side may take.
type deadline struct {
	*httptest.ResponseRecorder
	at time.Time
}

func (d *deadline) SetWriteDeadline(at time.Time) error { d.at = at; return nil }

// TestAnAnswerHasADeadline: who takes an answer too slowly holds no connection open.
func TestAnAnswerHasADeadline(t *testing.T) {
	b := newBench(t)
	w := &deadline{ResponseRecorder: httptest.NewRecorder()}
	b.s.write(w, b.request(b.reader, "GET", "/sites", nil), http.StatusOK, "application/json", apitypes.Health{})
	if left := time.Until(w.at); left <= 0 || left > 2*time.Minute {
		t.Errorf("an answer may take %v", left)
	}
}

// TestAFullDiskOfTheSettings names the disk, and not a fault that nobody knows.
func TestAFullDiskOfTheSettings(t *testing.T) {
	b := newBench(t)
	p := b.s.problem(b.request(b.admin, "PUT", "/sites/1", nil), fmt.Errorf("the site cannot be saved: %w", &pgconn.PgError{Code: "53100"}))
	if p.Status != http.StatusServiceUnavailable || p.Code != "disk_full" || !strings.Contains(p.Title, "The disk of the settings database is full") {
		t.Errorf("%+v", p)
	}
}

// TestALiveStreamKeepsNoRights: an operator who becomes read-only hears no more of what only an operator may know.
func TestALiveStreamKeepsNoRights(t *testing.T) {
	b := newBench(t)
	b.s.live.check = 50 * time.Millisecond
	lines, stop := b.listen(b.operator)
	defer stop()
	next := func(want string) {
		for line := range lines {
			if line == want {
				return
			}
		}
	}
	// hears tells something to operators and then something to all, and says whether the first one came. Two lines of the check
	// stand before it, and both come after a mark: on a slow host, lines from before the change of the role still wait here.
	hears := func() bool {
		b.s.live.tell(event{kind: "mark", data: "{}"})
		next("event: mark")
		next(": ")
		next(": ")
		b.s.live.tell(event{kind: "secret", data: "{}", may: func(v model.Viewer) bool { return v.Role.Allows(model.Operator) }})
		b.s.live.tell(event{kind: "end", data: "{}"})
		heard := false
		for line := range lines {
			heard = heard || line == "event: secret"
			if line == "event: end" {
				return heard
			}
		}
		t.Fatal("the stream ended")
		return false
	}
	if !hears() {
		t.Fatal("an operator does not hear it")
	}
	a := made[apitypes.Account](b, b.admin, "GET", "/accounts/"+text(b.operator.id), nil)
	made[apitypes.Account](b, b.admin, "PUT", "/accounts/"+text(a.Id)+"?revision="+text(a.Revision), apitypes.AccountInput{SignIn: a.SignIn, Name: a.Name, Role: "read-only", Enabled: true})
	if hears() {
		t.Error("the stream still has the rights of an operator")
	}
}

// TestALiveStreamEndsWithItsSession: a person signs out in another window, or an admin disables the account.
func TestALiveStreamEndsWithItsSession(t *testing.T) {
	b := newBench(t)
	b.s.live.check = 50 * time.Millisecond
	lines, stop := b.listen(b.reader)
	defer stop()
	b.wants(b.reader, "GET", "/session", nil, 200, "")
	if r := b.send(b.reader, "DELETE", "/session", nil); r.status != http.StatusNoContent {
		t.Fatalf("%d %s", r.status, r.body)
	}
	end := time.After(20 * time.Second)
	for {
		select {
		case _, open := <-lines:
			if !open {
				return
			}
		case <-end:
			t.Fatal("the stream goes on")
		}
	}
}

// TestWhatEveryAnswerTellsTheBrowser, for a page and for the API.
func TestWhatEveryAnswerTellsTheBrowser(t *testing.T) {
	b := newBench(t)
	for _, path := range []string{"/", "/api/v1/version", "/api/v1/nothing"} {
		r, err := http.NewRequestWithContext(t.Context(), "GET", b.url+path, nil)
		must(t, err)
		resp, err := http.DefaultClient.Do(r)
		must(t, err)
		must(t, resp.Body.Close())
		for name, want := range map[string]string{"X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY", "Referrer-Policy": "no-referrer", "Cross-Origin-Resource-Policy": "same-origin", "Cross-Origin-Opener-Policy": "same-origin"} {
			if got := resp.Header.Get(name); got != want {
				t.Errorf("%s: %s is %q", path, name, got)
			}
		}
	}
}

// TestTheLimitsOfAConnection: nobody holds one open by sending slowly, or fills the memory with headers or with open pages.
func TestTheLimitsOfAConnection(t *testing.T) {
	b := newBench(t)
	if web := b.s.web(t.Context()); web.ReadHeaderTimeout <= 0 || web.ReadHeaderTimeout > 10*time.Second || web.IdleTimeout <= 0 || web.IdleTimeout > 2*time.Minute || readTime > 2*time.Minute {
		t.Errorf("headers %v, idle %v, body %v", web.ReadHeaderTimeout, web.IdleTimeout, readTime)
	}
	r, err := http.NewRequestWithContext(t.Context(), "GET", b.url+"/api/v1/version", nil)
	must(t, err)
	r.Header.Set("X-Long", strings.Repeat("a", 80<<10))
	resp, err := http.DefaultClient.Do(r)
	must(t, err)
	must(t, resp.Body.Close())
	if resp.StatusCode != http.StatusRequestHeaderFieldsTooLarge {
		t.Errorf("80 KB of headers: %d", resp.StatusCode)
	}
	l := newLive(b.s)
	open := 0
	for i := range 3000 {
		if _, err := l.join(model.Viewer{Key: text(int64(i))}); err == nil {
			open++
		}
	}
	if open != 2000 {
		t.Errorf("%d streams are open", open)
	}
}
