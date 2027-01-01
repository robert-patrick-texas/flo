package chstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/spread/madeup"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

func TestEachSummaryHasAName(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, x := range tables {
		name := SummaryName(x.name)
		if (name == "") != (x.name == "flow") || seen[name] {
			t.Errorf("%s has the name %q", x.name, name)
		}
		seen[name] = true
	}
	if len(summaryNames) != len(tables)-1 {
		t.Errorf("%d names for %d summaries", len(summaryNames), len(tables)-1)
	}
}

func nothing(float64) {}

var removals = map[string]struct {
	before        time.Time
	summaries     bool
	ends          time.Time // Removed.Before
	flow          string    // what stays of the records
	minutes, hour string    // of the summaries
}{
	"nothing is that old":         {before: ten.AddDate(0, 0, -101), ends: midnightOf(-101), flow: "20260917 20261116 20261222 20261223"},
	"no time at all":              {before: time.Time{}, summaries: true, ends: time.Time{}, flow: "20260917 20261116 20261222 20261223"},
	"in a day":                    {before: ten.AddDate(0, 0, -3), ends: midnightOf(-3), flow: "20261223"},
	"at midnight":                 {before: midnightOf(-3), summaries: true, ends: midnightOf(-3), flow: "20261223", minutes: "20261223", hour: "202612"},
	"the last second":             {before: midnightOf(-3).Add(-time.Second), ends: midnightOf(-4), flow: "20261222 20261223"},
	"in another zone":             {before: midnightOf(-3).In(time.FixedZone("", -7200)), ends: midnightOf(-3), flow: "20261223"},
	"in the future":               {before: ten.AddDate(1, 0, 0), ends: midnightOf(0), flow: ""},
	"all, the month of now stays": {before: ten, summaries: true, ends: midnightOf(0), flow: "", minutes: "", hour: "202612"},
}

// A person removes flow records: whole days that end by a moment, and never the day of now. The summaries stay unless they are asked for. No limit
// is exceeded, no router sends any more, and the clock has nothing to go by: none of that holds it back.
func TestRemove(t *testing.T) {
	t.Parallel()
	for name, c := range removals {
		t.Run(name, func(t *testing.T) {
			db, o := database(t)
			o.Keep = long
			s := newStore(t, o)
			oldPairs(t, s, 100, 40, 4, 3)
			before := everything(t, db)
			var share float64
			got, err := s.Remove(t.Context(), c.before, c.summaries, func(x float64) {
				if x <= share || x > 1 {
					t.Errorf("the share goes from %g to %g", share, x)
				}
				share = x
			})
			testdb.Must(t, err)
			after := everything(t, db)
			for _, x := range tables[1:] {
				want := before[x.name]
				if c.summaries && !c.before.IsZero() {
					want = map[bool]string{true: c.minutes, false: c.hour}[x.day]
				}
				if after[x.name] != want {
					t.Errorf("%s keeps %q, want %q", x.name, after[x.name], want)
				}
			}
			went := len(strings.Fields(before["flow"])) - len(strings.Fields(c.flow))
			if after["flow"] != c.flow || !got.Before.Equal(c.ends) || got.Days != went || got.Records != uint64(went)*1_000 {
				t.Errorf("the records of %q stay, want %q. It says %+v", after["flow"], c.flow, got)
			}
			if (went > 0) != (share == 1) || (went > 0) != !got.Oldest.IsZero() || went > 0 && !got.Newest.Before(c.ends) {
				t.Errorf("the share is %g, and it says %+v", share, got)
			}
			for _, name := range []string{"collector_1m", "coverage_1m", "router_1m"} {
				if after[name] != before[name] {
					t.Errorf("%s keeps %q of %q", name, after[name], before[name])
				}
			}
			if got := len(got.Summaries); got != map[bool]int{true: len(tables) - 1}[c.summaries && went > 0] {
				t.Errorf("%d summaries lost a part", got)
			}
			for _, x := range got.Summaries {
				if hours := strings.HasSuffix(x.Table, "by the hour"); hours && !x.Before.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) || !hours && (x.Before.After(c.ends) || x.Before.Before(c.ends.AddDate(0, 0, -3))) {
					t.Errorf("%s is whole from %v on", x.Table, x.Before)
				}
			}
		})
	}
}

func midnightOf(days int) time.Time { return time.Date(2026, 12, 26+days, 0, 0, 0, 0, time.UTC) }

// A removal is stopped after two of its parts, and begins again. The two tries together take what one would, and the records go before any summary.
func TestRemoveGoesOnAfterAStop(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	o.Keep = long
	s := newStore(t, o)
	oldPairs(t, s, 40, 12, 11, 10, 0)
	ctx, stop := context.WithCancel(t.Context())
	first, err := s.Remove(ctx, midnightOf(-9), true, func(x float64) {
		if x > 2.0/40 {
			stop()
		}
	})
	if !errors.Is(err, context.Canceled) || first.Days == 0 || first.Days == 4 || len(first.Summaries) != 0 {
		t.Fatalf("the first try took %+v (%v)", first, err)
	}
	for _, x := range tables[1:] {
		if got := partitionsOf(t, db, x.name); !strings.Contains(got, "202611") {
			t.Errorf("%s has %q before all records are gone", x.name, got)
		}
	}
	// flo-worker was killed between "written down" and "gone".
	testdb.Must(t, execute(t, db, "INSERT INTO removed_part VALUES ('flow', 20261216, '2026-12-17 00:00:00', '2026-12-26 09:59:00', 'person')"))
	second, err := newStore(t, o).Remove(t.Context(), midnightOf(-9), true, nothing)
	testdb.Must(t, err)
	if first.Days+second.Days != 4 || first.Records+second.Records != 4_000 {
		t.Errorf("the two took %d and %d days, %d and %d records", first.Days, second.Days, first.Records, second.Records)
	}
	left := everything(t, db)
	if left["flow"] != "20261226" || left["host_5m"] != "20261226" || left["site_pair_1h"] != "202612" {
		t.Errorf("these stay: %v", left)
	}
	third, err := s.Remove(t.Context(), midnightOf(-9), true, nothing)
	if err != nil || third.Days != 0 || third.Records != 0 || !third.Oldest.IsZero() || len(third.Summaries) != 0 {
		t.Errorf("with nothing left it says %+v (%v)", third, err)
	}
}

// A removal by a person neither waits for the pause of the limits nor begins one.
func TestRemoveAndTheLimits(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	keep := long()
	keep.MaxSize = 1
	o.Keep = func() Keep { return keep }
	s := newStore(t, o)
	old(t, s, 6, 5, 4, 3, 2, 1, 0)
	tidy := func(want string) {
		t.Helper()
		if _, err := s.Tidy(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := partitionsOf(t, db, "flow"); got != want {
			t.Errorf("these stay: %s, want %s", got, want)
		}
	}
	remove := func(days int) {
		t.Helper()
		if _, err := s.Remove(t.Context(), midnightOf(days), false, nothing); err != nil {
			t.Fatal(err)
		}
	}
	remove(-5)
	tidy("20261222 20261223 20261224 20261225 20261226") // at once after the person
	remove(-3)
	tidy("20261223 20261224 20261225 20261226") // the limit waits for its ten minutes
	o.Clock.(*model.TestClock).Add(earlyEvery)
	tidy("20261224 20261225 20261226")
	if got := testdb.Text(t, db, "SELECT arrayStringConcat(groupArray(concat(toString(partition), ' ', why)), ', ') AS n FROM (SELECT * FROM removed_part FINAL ORDER BY partition)"); got != "20261220 person, 20261221 limit, 20261222 person, 20261223 limit" {
		t.Errorf("written down is %s", got)
	}
}

// flo-worker removes what a full disk leaves no space for, and takes the reserve of flod for it. flod fills it again.
func TestFlodFillsTheReserveAgain(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	s := newStore(t, o)
	for range 2 {
		if _, err := s.Tidy(t.Context()); err != nil {
			t.Fatal(err)
		}
		if n := count(t, db, "SELECT count() AS n FROM reserve"); n != reserveMB {
			t.Errorf("the reserve has %d MB", n)
		}
		testdb.Must(t, execute(t, db, "TRUNCATE TABLE reserve"))
	}
}

// serve runs flod with a spool folder until all is stored, and gives what it says then.
func serve(t *testing.T, dir string, store *Store, work func(*spool.Spool)) []string {
	t.Helper()
	o := spoolOptions(dir, store)
	o.Clock = store.o.Clock
	s, err := spool.Open(t.Context(), o)
	testdb.Must(t, err)
	stop := runSpool(t, s)
	work(s)
	testdb.Must(t, s.Drain(t.Context()))
	stop()
	return s.Faults()
}

// No router has sent since yesterday, and a person removed all records. The spool still holds the batches of yesterday. After a start flod must
// not take them for lost, and send them again.
func TestTheSpoolSendsNothingThatAPersonRemoved(t *testing.T) {
	t.Parallel()
	for _, summaries := range []bool{false, true} {
		t.Run(fmt.Sprint("summaries ", summaries), func(t *testing.T) {
			db, o := database(t)
			o.Keep = long
			dir, store := t.TempDir(), newStore(t, o)
			var all []model.Flow
			yesterday := midnightOf(-1).Add(18 * time.Hour)
			o.Clock.(*model.TestClock).Set(yesterday)
			serve(t, dir, store, func(s *spool.Spool) {
				for i := range uint64(4) {
					flows := madeup.Flows(i, 500, yesterday)
					all = append(all, flows...)
					testdb.Must(t, s.Put(t.Context(), flows))
					testdb.Must(t, s.Drain(t.Context()))
				}
			})
			checkRecords(t, db, all)
			o.Clock.(*model.TestClock).Set(ten)
			got, err := store.Remove(t.Context(), ten, summaries, nothing)
			if err != nil || got.Records != 2_000 {
				t.Fatalf("it removed %+v (%v)", got, err)
			}
			before := contents(t, db, "site_pair_1h")
			faults := serve(t, dir, store, func(s *spool.Spool) { testdb.Must(t, s.PutHealth(t.Context(), health(1))) })
			if len(faults) != 0 {
				t.Errorf("flod says %q", faults)
			}
			if n := count(t, db, "SELECT count() AS n FROM flow"); n != 0 || contents(t, db, "site_pair_1h") != before {
				t.Errorf("%d records came back, or the summary changed", n)
			}
			if summaries && partitionsOf(t, db, "host_5m") != "" {
				t.Error("a summary came back")
			}
		})
	}
}

// The flow records are lost and their summaries are not, and one file of the spool cannot be read. Nothing went early. So all the other batches come
// back, also those before that one.
func TestABatchThatCannotBeReadHidesNoLoss(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	o.Keep = long
	dir, store := t.TempDir(), newStore(t, o)
	serve(t, dir, store, func(s *spool.Spool) {
		for i := range uint64(5) {
			testdb.Must(t, s.Put(t.Context(), madeup.Flows(i, 500, ten)))
			testdb.Must(t, s.Drain(t.Context()))
		}
	})
	testdb.Must(t, execute(t, db, "TRUNCATE TABLE flow"))
	files, err := filepath.Glob(filepath.Join(dir, "*.batch"))
	testdb.Must(t, err)
	testdb.Must(t, os.WriteFile(files[2], make([]byte, 4096), 0o600))
	faults := strings.Join(serve(t, dir, store, func(s *spool.Spool) { testdb.Must(t, s.PutHealth(t.Context(), health(1))) }), " ")
	if got := testdb.Text(t, db, "SELECT toString(arraySort(groupUniqArray(batch))) AS n FROM flow"); got != "[1,2,4,5]" || !strings.Contains(faults, "lost 5 batches") || !strings.Contains(faults, filepath.Base(files[2])) {
		t.Errorf("the batches %s are there, and flod says %q", got, faults)
	}
}

// The words for what went: one entry for each summary, with the end of its last part.
func TestShorten(t *testing.T) {
	t.Parallel()
	var r Removed
	for _, x := range []struct {
		name string
		day  int
	}{{"a", -9}, {"a", -8}, {"b", -9}} {
		r.shorten(x.name, midnightOf(x.day))
	}
	if !slices.Equal(r.Summaries, []apitypes.SummaryGone{{Table: "a", Before: midnightOf(-8)}, {Table: "b", Before: midnightOf(-9)}}) {
		t.Errorf("%+v", r.Summaries)
	}
}
