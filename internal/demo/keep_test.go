package demo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// keeper is flo-worker while the demo is shown.
func keeper(t *testing.T, p Place, clock *time.Time) *Keeper {
	t.Helper()
	k := NewKeeper(settingsOf(t), shownIs(true))
	k.place, k.now = func() (Place, error) { return p, nil }, func() time.Time { return *clock }
	t.Cleanup(k.Close)
	return k
}

func shownIs(is bool) func(context.Context) (bool, error) {
	return func(context.Context) (bool, error) { return is, nil }
}

// TestABatchEndsAsItBegan: flo-worker stops with the records of a batch stored and a summary not, and somebody changes a definition before it
// is back. The summaries still say what the records say.
func TestABatchEndsAsItBegan(t *testing.T) {
	t.Parallel()
	p := place(t)
	small := oneDay(t)
	small.Rate = 4
	must(t, Fill(t.Context(), p, small))
	clock := now
	k := keeper(t, p, &clock)
	must(t, k.Tick(t.Context()))
	clock = clock.Add(5 * time.Minute)
	must(t, k.Tick(t.Context()))
	w := k.world
	before := w.State
	before.Next, before.UpTo, before.Batch = clock, clock.Add(-5*time.Minute), w.State.Batch-1
	must(t, chdb.Exec(t.Context(), w.Flows, fmt.Sprintf("ALTER TABLE site_pair_1m DELETE WHERE batch = %d SETTINGS mutations_sync = 2", w.State.Batch)))
	must(t, before.write(t.Context(), w.DB))
	_, err := w.DB.Exec(t.Context(), "UPDATE interface SET role = 'unused' WHERE role = 'hosts'")
	must(t, err)
	_, err = w.Store.Republish(t.Context())
	must(t, err)
	k.leave()
	clock = clock.Add(2 * time.Minute)
	must(t, k.Tick(t.Context()))
	const sum = "SELECT toString((sum(bytes), sum(packets))) AS n FROM "
	records, summary := testdb.Text(t, k.world.Flows, sum+"flow WHERE mark = 1"), testdb.Text(t, k.world.Flows, sum+"site_pair_1m")
	if records != summary {
		t.Errorf("the records have %s, and the summary %s", records, summary)
	}
	// What came after the batch counts by the new roles.
	end := clock.Add(-2 * time.Minute).UnixMilli()
	if got := testdb.Text(t, k.world.Flows, fmt.Sprintf("SELECT toString((countIf(received < fromUnixTimestamp64Milli(%d)) > 0, countIf(received >= fromUnixTimestamp64Milli(%[1]d)))) AS n FROM flow WHERE in_role = %d", end, model.RoleHosts)); got != "(1,0)" {
		t.Errorf("records from hosts before and after the change: %s", got)
	}
}

// TestTheDemoComesBackAfterAMonth: the demo makes only as many days as it began with, up to now. The hours before them would be thrown away at once.
func TestTheDemoComesBackAfterAMonth(t *testing.T) {
	t.Parallel()
	p := place(t)
	small := oneDay(t)
	small.Rate = 1
	must(t, Fill(t.Context(), p, small))
	clock := now.AddDate(0, 0, 30)
	k := keeper(t, p, &clock)
	must(t, k.Tick(t.Context()))
	if !k.world.State.UpTo.Equal(clock) {
		t.Errorf("it is at %s, and now is %s", k.world.State.UpTo, clock)
	}
	from := clock.Truncate(time.Hour).AddDate(0, 0, -small.Days)
	if got, want := testdb.Text(t, k.world.Flows, fmt.Sprintf("SELECT toString((min(time), uniqExact(time))) AS n FROM collector_1m WHERE time >= toDateTime(%d)", now.Unix())), fmt.Sprintf("('%s',%d)", from.Format(time.DateTime), int(clock.Sub(from).Minutes())); got != want {
		t.Errorf("after the pause the collector measured %s, want %s", got, want)
	}
}

// TestNoJobOfTheDemoWaits: the searches for earlier contacts have ended when people see the demo, and what a change asks for is done with the
// traffic of the next minute.
func TestNoJobOfTheDemoWaits(t *testing.T) {
	t.Parallel()
	p := place(t)
	small := oneDay(t)
	small.Rate = 1
	must(t, Fill(t.Context(), p, small))
	clock := now
	k := keeper(t, p, &clock)
	must(t, k.Tick(t.Context()))
	jobs := func() (out string) {
		t.Helper()
		must(t, k.world.DB.QueryRow(t.Context(), "SELECT concat_ws(' ', count(*) FILTER (WHERE kind = 'backward-search'), count(*) FILTER (WHERE kind = 'rebuild'), count(*) FILTER (WHERE state <> 'done')) FROM job").Scan(&out))
		return out
	}
	if got := jobs(); got != "4 1 1" && got != "4 1 0" { // a rebuild begins 10 seconds after the change. A busy server needs longer to make this demo
		t.Errorf("searches, rebuilds, and jobs that are not done: %s", got)
	}
	var found bool
	must(t, k.world.DB.QueryRow(t.Context(), "SELECT max((result->>'records')::int) > 0 FROM job WHERE kind = 'backward-search'").Scan(&found))
	if !found {
		t.Error("no search found the host that calls the threat list")
	}
	_, err := k.world.DB.Exec(t.Context(), "UPDATE job SET run_at = now()")
	must(t, err)
	_, _, err = k.world.Store.Watched.Create(t.Context(), audit.System, apitypes.WatchRangeInput{Prefix: "203.0.113.9/32", Class: "watched", Owner: "Example owner", Reason: "Example", Enabled: true}, false)
	must(t, err)
	must(t, k.Tick(t.Context()))
	if got := jobs(); got != "5 1 0" {
		t.Errorf("after a new range: %s", got)
	}
	// The disk is full now, so the demo stands still.
	k.place, p.Limits.DiskPercent = func() (Place, error) { return p, nil }, 1
	k.leave()
	clock = clock.Add(time.Minute)
	w, err := Open(t.Context(), p)
	must(t, err)
	defer w.Close()
	_, err = w.DB.Exec(t.Context(), "TRUNCATE alert_check")
	must(t, err)
	noSpace(t, k.Tick(t.Context()))
	if got := numberOf(t, w.DB, "SELECT count(*) FROM alert_check"); got == 0 {
		t.Error("no alert rule is judged while the disk is full")
	}
	must(t, w.Know(t.Context(), w.DB))
	if got := w.Faults(); len(got) != 1 || !strings.Contains(got[0], "too little space") {
		t.Errorf("the pages say %q about a demo that stands still", got)
	}
	p.Limits.DiskPercent = 99
	must(t, k.Tick(t.Context()))
	must(t, w.Know(t.Context(), w.DB))
	if got := w.Faults(); got != nil {
		t.Errorf("there is space again, and the pages say %q", got)
	}
}

// noSpace checks the error of a demo that finds no space.
func noSpace(t *testing.T, err error) {
	t.Helper()
	if x, ok := errors.AsType[apitypes.Problem](err); !ok || !strings.Contains(x.Title, "disk") || !strings.Contains(x.Next, "flo demo remove") {
		t.Errorf("on a full disk: %v", err)
	}
}

// TestTheDemoLeavesTheDiskToRealFlows: it begins only where there is space, and a demo that could not be made leaves nothing.
func TestTheDemoLeavesTheDiskToRealFlows(t *testing.T) {
	t.Parallel()
	p := place(t)
	full, small := p, oneDay(t)
	full.Limits.DiskPercent, small.Rate = 1, 1
	left := func() string {
		pool, err := chdb.Open(t.Context(), p.Flows)
		must(t, err)
		defer pool.Close()
		return testdb.Text(t, pool, "SELECT toString(count()) AS n FROM system.tables WHERE database = '"+p.Flows.Database+"'")
	}
	noSpace(t, Fill(t.Context(), full, small))
	if got := left(); got != "0" {
		t.Errorf("a demo that was refused left %s tables", got)
	}
	p.Postgres = place(t).Postgres
	ctx, stop := context.WithCancel(t.Context())
	small.Report = func(line string) {
		if strings.Contains(line, "up to") {
			stop()
		}
	}
	if err := Fill(ctx, p, small); err == nil {
		t.Error("a demo that was stopped is there")
	}
	if got := left(); got != "0" {
		t.Errorf("a demo that was stopped left %s tables", got)
	}
}
