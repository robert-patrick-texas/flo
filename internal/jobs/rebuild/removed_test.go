package rebuild

import (
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// kept gives the partitions of each table that a removal takes from.
func (w *world) kept() string {
	w.t.Helper()
	return w.text("SELECT concat(table, ': ', arrayStringConcat(arraySort(groupUniqArray(partition)), ' ')) AS n FROM system.parts WHERE database = currentDatabase() AND active AND match(table, '^(flow$|interface_1|site_pair|range_pair|outside|host_5m)') GROUP BY table ORDER BY table")
}

// A person removed December, records and summaries. A correction of the time around the end of the year then fills nothing of December again. And the
// first hour of January keeps what the records of December gave it: they are gone, and so are the hours that would say so.
func TestARebuildAfterARemoval(t *testing.T) {
	t.Parallel()
	for _, when := range []string{"before", "during", "too old"} { // too old: the records had gone by their age before
		during, days := when == "during", map[bool]int{true: 0, false: 1}[when == "too old"]
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			run := scenario(t, "case-not-set")
			run.Scenario.From = time.Date(2026, 12, 31, 23, 58, 0, 0, time.UTC)
			right := run.Network.Settings
			wrong := clone(t, right)
			ids := without("s03-wan-r01", model.RoleNotSet)(wrong)
			a := collected(t, run, wrong)
			a.deliver(0)
			clock := new(model.TestClock)
			clock.Set(time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC))
			flodStore, worker := storeOf(t, a, clock), storeOf(t, a, clock)
			remove := func() {
				got, err := worker.Remove(t.Context(), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), true, func(float64) {})
				if must(t, err); got.Days != days || len(got.Summaries) != 9 {
					t.Errorf("it removed %+v", got)
				}
			}
			const first = "SELECT toString((sum(bytes), sum(packets), sum(flows))) AS n FROM site_pair_1h WHERE time = '2027-01-01 00:00:00'"
			hour, f := a.text(first), &flod{world: a, version: right.Version}
			if days == 0 {
				must(t, chdb.Exec(t.Context(), a.db, "ALTER TABLE flow DROP PARTITION 20261231"))
			}
			if during {
				f.asked = func(what string) {
					if what == "held" { // right before the first exchange
						f.asked = nil
						remove()
					}
				}
			} else {
				remove()
			}
			in := settings.RoleRebuild{Interfaces: ids, Rebuild: apitypes.Rebuild{Kind: "role", From: run.Scenario.From.Add(-time.Hour), To: run.Scenario.From.Add(2 * time.Hour)}}
			out, _ := a.tries(a.rebuilder(testdb.Postgres(t), right, f), in)
			if during { // what came back goes with the next clean-up of flod
				if _, err := flodStore.Tidy(t.Context()); err != nil {
					t.Error(err)
				}
			} else if a.text(first) != hour || strings.Contains(out.Summary, "The records of 1 day are gone") != (days == 1) {
				t.Errorf("the first hour has %s, and before %s: %+v", a.text(first), hour, out)
			}
			if got := a.kept(); strings.Contains(got, "202612") || strings.Count(got, "202701") != 10 {
				t.Errorf("these are there:\n%s", got)
			}
		})
	}
}
