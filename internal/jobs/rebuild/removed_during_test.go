package rebuild

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// tries runs a rebuild as flo-worker does: once more for each try that ends early because records went.
func (w *world) tries(r *Rebuilder, in settings.RoleRebuild) (out Result, n int) {
	w.t.Helper()
	raw, err := json.Marshal(in)
	must(w.t, err)
	for n = 1; ; n++ {
		got, err := r.run(w.t.Context(), raw, func(float64) {})
		if err == nil {
			return got.(Result), n
		}
		if n == 4 || !strings.Contains(err.Error(), "went during the correction") {
			w.t.Fatalf("try %d: %v", n, err)
		}
	}
}

// perDay gives the bytes of each day in each summary, and the shares of its coverage.
func (w *world) perDay() map[string]float64 {
	w.t.Helper()
	out := map[string]float64{}
	for _, table := range []string{"interface_1m", "interface_1h", "site_pair_1m", "site_pair_1h", "range_pair_5m", "range_pair_1h", "outside_5m", "outside_1h", "host_5m", "coverage_1m"} {
		what := "bytes"
		if table == "coverage_1m" {
			what = "share"
		}
		for line := range strings.SplitSeq(w.text(fmt.Sprintf("SELECT concat(toString(toDate(time)), '=', toString(sum(%s))) AS n FROM %s FINAL GROUP BY toDate(time)", what, table)), "\n") {
			day, total, _ := strings.Cut(line, "=")
			n, err := strconv.ParseFloat(total, 64)
			must(w.t, err)
			out[table+" "+day] = n
		}
	}
	return out
}

// The day went by a clock that was ahead, before it came. So all of its records are there, and a correction takes them.
func TestARebuildOfADayThatWentBeforeItCame(t *testing.T) {
	t.Parallel()
	run := scenario(t, "case-not-set")
	right := run.Network.Settings
	wrong := clone(t, right)
	in, _ := roleJob(t, run, without("s03-wan-r01", model.RoleNotSet)(wrong))
	a, b := collected(t, run, wrong), collected(t, run, right)
	a.deliver(0)
	b.deliver(0)
	day := run.Scenario.From.Truncate(day)
	must(t, chdb.Exec(t.Context(), a.db, fmt.Sprintf("INSERT INTO removed_part VALUES ('flow', %d, toDateTime(%d), now(), 'limit')", ymd(day), day.Unix())))
	a.rebuild(a.rebuilder(testdb.Postgres(t), right, &flod{world: a, version: right.Version}), in)
	a.same(b)
}

// Flow records go in the middle of a correction of two days, and their summaries stay: a person, a limit or their age takes them. No summary is
// made from what is left then. Each total of a day is the one from before, the right one, or between the two: the day before was corrected, and its
// part of the first hour with it. That holds too for a day whose records stay.
func TestRecordsThatGoDuringARebuild(t *testing.T) {
	t.Parallel()
	for _, before := range []time.Time{time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)} {
		for _, at := range []int{1, 3, 12, 28, 30, 45} { // the questions about the hold. A day has 28
			t.Run(fmt.Sprint(before.Format(time.DateOnly), " at ", at), func(t *testing.T) {
				t.Parallel()
				run := scenario(t, "case-not-set")
				run.Scenario.From = time.Date(2026, 12, 30, 23, 58, 0, 0, time.UTC)
				right := run.Network.Settings
				wrong := clone(t, right)
				in, _ := roleJob(t, run, without("s03-wan-r01", model.RoleNotSet)(wrong))
				a, b := collected(t, run, wrong), collected(t, run, right)
				a.deliver(0)
				b.deliver(0)
				f := &flod{world: a, version: right.Version}
				clock := new(model.TestClock)
				clock.Set(time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC))
				worker := storeOf(t, a, clock)
				was, want, asked := a.perDay(), b.perDay(), 0
				f.asked = func(what string) {
					if what == "held" {
						if asked++; asked == at {
							if _, err := worker.Remove(t.Context(), before, false, func(float64) {}); err != nil {
								t.Error(err)
							}
						}
					}
				}
				out, n := a.tries(a.rebuilder(testdb.Postgres(t), right, f), in)
				t.Logf("%d questions, %d tries: %s", asked, n, out.Summary)
				for day, total := range a.perDay() {
					if total < min(was[day], want[day])-0.001 || total > max(was[day], want[day])+0.001 {
						t.Errorf("%s has %v. Before it was %v, and right is %v", day, total, was[day], want[day])
					}
				}
				if n := a.count("SELECT count() AS n FROM half_day"); n != 0 {
					t.Error("the pages say for good that a correction is not finished")
				}
			})
		}
	}
}
