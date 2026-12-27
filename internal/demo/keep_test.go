package demo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// keeper is flo-worker while the demo is shown.
func keeper(t *testing.T, p Place, clock *time.Time) *Keeper {
	t.Helper()
	k := NewKeeper(settingsOf(t), func(context.Context) (bool, error) { return true, nil })
	k.place, k.now = func() (Place, error) { return p, nil }, func() time.Time { return *clock }
	t.Cleanup(k.Close)
	return k
}

// TestABatchEndsAsItBegan: flo-worker stops with the records of a batch stored and a summary not, and somebody changes a definition before it
// is back. The summaries still say what the records say.
func TestABatchEndsAsItBegan(t *testing.T) {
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
	records, summary := textOf(t, k.world.Flows, sum+"flow WHERE mark = 1"), textOf(t, k.world.Flows, sum+"site_pair_1m")
	if records != summary {
		t.Errorf("the records have %s, and the summary %s", records, summary)
	}
	// What came after the batch counts by the new roles.
	end := clock.Add(-2 * time.Minute).UnixMilli()
	if got := textOf(t, k.world.Flows, fmt.Sprintf("SELECT toString((countIf(received < fromUnixTimestamp64Milli(%d)) > 0, countIf(received >= fromUnixTimestamp64Milli(%[1]d)))) AS n FROM flow WHERE in_role = %d", end, model.RoleHosts)); got != "(1,0)" {
		t.Errorf("records from hosts before and after the change: %s", got)
	}
}

// TestTheDemoComesBackAfterAMonth: the demo makes only as many days as it began with, up to now. The hours before them would be thrown away at once.
func TestTheDemoComesBackAfterAMonth(t *testing.T) {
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
	if got, want := textOf(t, k.world.Flows, fmt.Sprintf("SELECT toString((min(time), uniqExact(time))) AS n FROM collector_1m WHERE time >= toDateTime(%d)", now.Unix())), fmt.Sprintf("('%s',%d)", from.Format(time.DateTime), int(clock.Sub(from).Minutes())); got != want {
		t.Errorf("after the pause the collector measured %s, want %s", got, want)
	}
}
