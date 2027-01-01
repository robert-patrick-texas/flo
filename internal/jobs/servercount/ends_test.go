package servercount

import (
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/tally"
	"github.com/robert-patrick-texas/flo/internal/testdb"
	"github.com/robert-patrick-texas/flo/internal/tunnels"
)

// This file is about jobs that could go on for ever, and about what a job leaves when no other one comes after it.

// fits lets the job of Host pairs find room for so many days, and then no more.
func (w *world) fits(days int) {
	o := w.options()
	var pairs *kind
	full := func() {
		if days == 0 {
			pairs.least = 1 << 60
		}
		days--
	}
	o.step = func(does string) {
		if strings.HasPrefix(does, "EXCHANGE TABLES host_pair_1h") {
			full()
		}
	}
	w.c = New(o)
	pairs = w.c.kinds[1]
	full()
}

// The disk has no room for the Host pairs of each stored day, and never will: a day of flow records is larger than what is free. The first count ends with the days
// that fit, and says from when on there are Host pairs. Else no page would ever use them.
func TestTheFirstCountEndsWhereTheDiskIsFull(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		what   string
		days   int
		begins string
		from   time.Time
	}{
		{"two days fit", 2, "2026-12-31 00:00:00", newYear.AddDate(0, 0, -1)},
		{"one day fits, and a part of the day before is there", 1, "2027-01-01 00:00:00", newYear},
		{"no day fits", 0, "2027-01-01 13:00:00", newYear.Add(13 * time.Hour)},
	} {
		t.Run(x.what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			for i := range uint64(5) { // one batch for each day from December 28 on, at noon
				w.put(1, 1+i, several(930+i, 500, newYear.AddDate(0, 0, int(i)-4).Add(12*time.Hour)))
				if i > 1 { // the job waits since December 30
					w.tick()
				}
			}
			w.clock.Set(newYear.Add(13 * time.Hour))
			w.fits(x.days)
			out, err := w.c.run(t.Context(), w.c.kinds[1], func(float64) {})
			if err != nil {
				t.Fatalf("the job does not end: %v", err)
			}
			if text := out.(jobs.Result).Summary; !strings.Contains(text, "no room for the Host pairs of older days") {
				t.Errorf("the job says %q", text)
			}
			if got := w.begins("host_pair_1h"); got != x.begins {
				t.Errorf("Host pairs begin at %s, want %s", got, x.begins)
			}
			if s := w.statesOf(tally.Pairs)[1]; s.Batch != 5 || int64(s.Until) != w.clock.Now().Unix() || s.Rule != 1 {
				t.Errorf("the count is %+v, so no page uses Host pairs", s)
			}
			w.put(1, 6, several(936, 1000, newYear.Add(15*time.Hour)))
			w.clock.Set(newYear.Add(16 * time.Hour))
			w.waiting()
			w.tick()
			want, got := w.plain(w.servers.table, nil)["host_pair_1h"], w.stored("host_pair_1h")
			for _, all := range []map[any]model.Amount{want, got} {
				maps.DeleteFunc(all, func(k any, _ model.Amount) bool { return timeOf(k).Before(x.from) })
			}
			if len(want) == 0 || !maps.Equal(got, want) {
				t.Errorf("from then on there are %d rows, and not the %d of a plain count", len(got), len(want))
			}
			if got := w.waiting(); strings.Contains(got, KindPairs) {
				t.Errorf("these jobs wait: %q", got)
			}
			w.fits(max(x.days, 1)) // another count, such as after a loss, needs no day from before: no page reads it
			if _, err := w.c.run(t.Context(), w.c.kinds[1], func(float64) {}); err != nil {
				t.Errorf("another count does not end: %v", err)
			}
		})
	}
}

// Another count of Host pairs, such as after a loss, goes on waiting for room: the days are there, and each page would show what they lack as no traffic.
func TestAnotherCountWaitsForRoom(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.fill(1, 1, 940)
	w.tick()
	w.count()
	w.fits(1)
	_, err := w.c.run(t.Context(), w.c.kinds[1], func(float64) {})
	if err == nil || !strings.Contains(err.Error(), "free space") || !strings.Contains(err.Error(), "retention.flow_days") {
		t.Errorf("the job says %v", err)
	}
	w.right("after that", w.plain(w.servers.table, nil))
}

// A job failed, and then nothing is left for it to do. No other one comes, so the fault must go by itself.
func TestAFaultGoesWhenNothingIsLeftToCount(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.fill(1, 1, 950)
	w.tick()
	failed := func(kind string) {
		t.Helper()
		_, err := w.pg.Exec(t.Context(), "WITH gone AS (DELETE FROM job) INSERT INTO job (kind, unique_key, state, error, started_at, ended_at) VALUES ($1, $1, 'failed', 'no memory', now() - interval '2 hours', now() - interval '10 minutes')", kind)
		must(t, err)
	}
	says := func(what string, fault bool) {
		t.Helper()
		w.tick()
		if all, err := Failed(t.Context(), w.pg); err != nil || (len(all) > 0) != fault {
			t.Errorf("%s: the pages say %q (%v)", what, all, err)
		}
	}
	failed(KindPairs)
	says("the stored days are still to be counted", true)
	w.keep.Pairs = 0
	says("Host pairs are turned off", false)
	w.keep.Pairs = 30
	w.tick()
	failed(KindTunnels)
	says("the tunnels are still to be counted", true)
	w.tunnels = new(tunnels.Table)
	says("the connections are deleted", false)
	w.count()
	failed(KindPairs)
	says("a backup from before the count came back", false)
	failed(KindPairs)
	w.flod.status.Spool.Again = &control.Again{At: time.Now().Add(-time.Minute)}
	says("the days lack flows since", true)
	w.flod.away = true
	says("flod does not say whether flows were lost", true)
}

// flo-worker was killed in a count, and then Host pairs are turned off. What it had made must go too: it says who talked to whom.
func TestHostPairsTurnedOffAfterAKill(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.fill(1, 1, 960)
	w.tick()
	w.count()
	beside := func() string {
		return testdb.Text(t, w.db, "SELECT toString(count()) AS n FROM system.tables WHERE database = currentDatabase() AND name = 'count_host_pair_1h'")
	}
	must(t, w.c.empty(t.Context(), w.db, "host_pair_1h"))
	must(t, w.c.copy(t.Context(), w.db, "host_pair_1h", "1"))
	w.keep.Pairs = 0
	w.restart()
	must(t, w.c.days.take(t.Context(), w.db)) // a correction is at work
	w.tick()
	if beside() != "1" {
		t.Error("the table went while somebody worked with it")
	}
	w.c.days.free()
	w.tick()
	if beside() != "0" {
		t.Error("the copy of Host pairs stays")
	}
}
