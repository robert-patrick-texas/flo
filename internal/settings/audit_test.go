package settings

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
)

// old writes one entry and one search with a time.
func (b *bench) old(name string, at time.Time) {
	b.t.Helper()
	_, err := b.db.Exec(b.ctx, "INSERT INTO audit (at, actor, action, kind, name) VALUES ($1, 'Example', 'changed', 'site', $2)", at, name)
	must(b.t, err)
	_, err = b.db.Exec(b.ctx, "INSERT INTO search_log (at, actor, text) VALUES ($1, 'Example', $2)", at, name)
	must(b.t, err)
}

// left gives the names of what is still there of what old wrote, and of the clearings, oldest first.
func (b *bench) left() string {
	b.t.Helper()
	var out string
	must(b.t, b.db.QueryRow(b.ctx, `SELECT concat_ws('; ', (SELECT string_agg(name, ', ' ORDER BY id) FROM audit WHERE actor = 'Example' OR action = 'cleared'), (SELECT string_agg(text, ', ' ORDER BY id) FROM search_log))`).Scan(&out))
	return out
}

// What is older than the time goes from both logs, and what is as old stays. The entry about it is there afterwards, also after the
// next clearing, which would take it by its age.
func TestClearTheAudit(t *testing.T) {
	b := newBench(t)
	june := time.Date(2026, 6, 1, 5, 0, 0, 0, time.UTC)
	b.old("first", june.AddDate(0, -3, 0))
	b.old("before", june.Add(-time.Microsecond))
	b.old("at", june)
	b.old("after", june.Add(time.Microsecond))
	clearing := func(before time.Time, reason string, dry bool) (*apitypes.AuditCleared, error) {
		return b.ClearAudit(b.ctx, b.admin, apitypes.AuditClearing{Before: before, Reason: reason}, dry)
	}
	would, err := clearing(june, "", true)
	must(t, err)
	if would.Entries != 2 || would.Searches != 2 || !would.FirstAt.Equal(june.AddDate(0, -3, 0)) || !would.LastAt.Equal(june.Add(-time.Microsecond)) {
		t.Errorf("a dry run says %+v", would)
	}
	if got := b.left(); got != "first, before, at, after; first, before, at, after" {
		t.Errorf("a dry run leaves %s", got)
	}
	for name, x := range map[string]struct {
		before time.Time
		reason string
		field  string
	}{"no reason": {june, " ", "reason"}, "the future": {time.Now().Add(time.Hour), "Cleanup", "before"}} {
		_, err := clearing(x.before, x.reason, false)
		if p, _ := err.(apitypes.Problem); p.Code != "invalid" || len(p.Fields) != 1 || p.Fields[0].Field != x.field {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := clearing(time.Now().Add(time.Hour), "", true); codeOf(err) != "invalid" {
		t.Errorf("a dry run of the future: %v", err)
	}
	done, err := clearing(june, "Yearly cleanup", false)
	must(t, err)
	if fmt.Sprintf("%+v", done) != fmt.Sprintf("%+v", would) {
		t.Errorf("it did %+v, and the dry run said %+v", done, would)
	}
	const entry = "Entries before 2026-06-01 05:00 UTC"
	if got := b.left(); got != "at, after, "+entry+"; at, after" {
		t.Errorf("a clearing leaves %s", got)
	}
	// The entry is of a time long ago, and the next clearing takes what is older than today.
	_, err = b.db.Exec(b.ctx, "UPDATE audit SET at = now() - interval '1 year' WHERE action = 'cleared'")
	must(t, err)
	today := time.Now().Add(-time.Minute)
	done, err = clearing(today, "Again", false)
	must(t, err)
	if got := b.left(); done.Entries != 2 || done.Searches != 2 || !strings.HasPrefix(got, entry+", Entries before ") || strings.Contains(got, ";") {
		t.Errorf("the second clearing took %+v, and leaves %s", done, got)
	}
	list, err := b.Audit(b.ctx, b.admin, audit.Filter{Action: audit.Cleared})
	must(t, err)
	if len(list.Items) != 2 {
		t.Fatalf("%d entries about two clearings", len(list.Items))
	}
	if e := list.Items[1]; e.By != b.admin.Name || e.Reason != "Yearly cleanup" || e.Kind != "audit" || fmt.Sprintf("%v %v %v", e.After["entries"], e.After["searches"], e.After["before"]) != "2 2 2026-06-01T05:00:00Z" {
		t.Errorf("the entry about the first one is %+v", e)
	}
	// Nothing is there to take: nothing has a first time either.
	if done, err = clearing(today, "", true); err != nil || done.Entries+done.Searches != 0 || !done.FirstAt.IsZero() {
		t.Errorf("an empty clearing: %+v, %v", done, err)
	}
}
