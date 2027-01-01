package chstore

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// Host pairs have a share of the disk of their own. Over it their oldest days go, also those that still have flow records, but never one of the
// newest 2. Nothing else goes for it, and no other removal waits for it.
func TestHostPairsKeepToTheirShare(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	keep, clock := long(), o.Clock.(*model.TestClock)
	o.Keep = func() Keep { return keep }
	s := newStore(t, o)
	s.least = 0
	oldPairs(t, s, 40, 9, 3, 2, 1, 0)
	before := everything(t, db)
	tidy := func(what string, want ...string) []string {
		t.Helper()
		d, err := s.Tidy(t.Context())
		testdb.Must(t, err)
		if got := gone(before, everything(t, db)); strings.Join(got, ", ") != strings.Join(want, ", ") {
			t.Errorf("%s: %q went, want %q", what, got, want)
		}
		return d.Notes
	}
	tidy("there is room")
	keep.PairPercent = 0 // no share of a disk is as small as these rows
	went := []string{"host_pair_1h 20261116", "host_pair_1h 20261217", "host_pair_1h 20261223", "host_pair_1h 20261224"}
	if notes := tidy("over the share", went...); len(notes) != 0 {
		t.Errorf("the share is no fault, and it says %q", notes)
	}
	if n := count(t, db, "SELECT count() AS n FROM removed_part WHERE table = 'host_pair_1h' AND why = 'share'"); n != 4 {
		t.Errorf("%d days are written down, want 4", n)
	}
	tidy("only the newest 2 days are left", went...)
	keep.MaxSize = 1
	tidy("a limit of the disk does not wait for that", append([]string{"flow 20261116"}, went...)...)
	clock.Add(earlyEvery)
	tidy("and it takes no pair of the newest 2 days", append([]string{"flow 20261116", "flow 20261217"}, went...)...)
}

// A person makes the share smaller because the disk is over a limit. The days of Host pairs that go for it can be enough, so no flow record goes with them:
// flo measures again at its next look.
func TestTheShareGoesBeforeALimit(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	keep := long()
	o.Keep = func() Keep { return keep }
	s := newStore(t, o)
	s.least = 0
	oldPairs(t, s, 40, 9, 3, 2, 1, 0)
	before := everything(t, db)
	all, err := Nearest(t.Context(), db, Keep{MaxSize: 1, DiskPercent: 100})
	testdb.Must(t, err)
	keep.MaxSize, keep.PairPercent = all.Counts-1, 0
	for range 2 {
		d, err := s.Tidy(t.Context())
		testdb.Must(t, err)
		if got := strings.Join(gone(before, everything(t, db)), ", "); got != "host_pair_1h 20261116, host_pair_1h 20261217, host_pair_1h 20261223, host_pair_1h 20261224" || len(d.Notes) != 0 {
			t.Errorf("%q went, and it says %q", got, d.Notes)
		}
	}
}

// Days of Host pairs go by their age, and later on more days are kept. What comes late for such a day is not all of it, so it goes too: nothing may take it
// for the first day of the table.
func TestALateDayOfHostPairsAfterMoreAreKept(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	keep := long()
	o.Keep = func() Keep { return keep }
	s := newStore(t, o)
	oldPairs(t, s, 40, 9, 3, 2, 1, 0)
	tidy := func(what, want string) {
		t.Helper()
		_, err := s.Tidy(t.Context())
		testdb.Must(t, err)
		if got := everything(t, db); got[HostPairs] != want || got["flow"] != "20261116 20261217 20261223 20261224 20261225 20261226" {
			t.Errorf("%s: Host pairs have %q, want %q. The records have %q", what, got[HostPairs], want, got["flow"])
		}
		if n := count(t, db, "SELECT toUInt64(toYYYYMMDD(max(until))) AS n FROM removed_part WHERE table = 'host_pair_1h'"); n != 20261224 {
			t.Errorf("%s: the table begins on %d", what, n)
		}
	}
	keep.Pairs = 2
	tidy("two days are kept", "20261224 20261225 20261226")
	keep.Pairs = 30
	byPair(t, s, batch(20, 100, ten.AddDate(0, 0, -3)))
	tidy("more are kept, and a late batch comes", "20261224 20261225 20261226")
}

// Turned off, no day of Host pairs stays, by any clock: also not the one of now, and what comes a little later.
func TestHostPairsAreTurnedOff(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	keep := long()
	o.Keep = func() Keep { return keep }
	s := newStore(t, o)
	oldPairs(t, s, 40, 0) // no flow records of the two days before now: nothing would go by its age
	keep.Pairs = 0
	for range 2 {
		d, err := s.Tidy(t.Context())
		testdb.Must(t, err)
		if left := everything(t, db); left[HostPairs] != "" || left["flow"] != "20261116 20261226" || left["server_5m"] != left["flow"] || len(d.Notes) != 0 {
			t.Errorf("Host pairs keep %q, the records %q, the servers %q, and it says %q", left[HostPairs], left["flow"], left["server_5m"], d.Notes)
		}
		b := batch(9, 100, ten)
		testdb.Must(t, s.Prepare(b)(t.Context(), false))
		byPair(t, s, b)
	}
	keep.Pairs = 3000
	for range 2 {
		if _, err := s.Tidy(t.Context()); err != nil || everything(t, db)[HostPairs] != "20261226" {
			t.Errorf("turned on again, Host pairs have %q (%v)", everything(t, db)[HostPairs], err)
		}
	}
}

// From when on a table is whole stands beside what went early. It moves on and never back, and a network without any earlier traffic has no such moment.
func TestATableThatBeginsLater(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	o.Keep = long
	s := newStore(t, o)
	oldPairs(t, s, 9, 1, 0)
	begins := func(what string, table string, since time.Time, want string) {
		t.Helper()
		testdb.Must(t, Begins(context.WithoutCancel(t.Context()), db, table, since))
		if got := testdb.Text(t, db, fmt.Sprintf("SELECT arrayStringConcat(arraySort(groupArray(concat(toString(partition), ' ', toString(until), ' ', why))), ', ') AS n FROM removed_part FINAL WHERE table = '%s'", table)); got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	day := midnightOf(-1)
	begins("no traffic before", HostPairs, midnightOf(-20), "")
	begins("at midnight", HostPairs, day, "20261224 2026-12-25 00:00:00 count")
	begins("earlier", HostPairs, day.Add(-time.Hour), "20261224 2026-12-25 00:00:00 count")
	begins("later that day", HostPairs, day.Add(time.Hour), "20261224 2026-12-25 00:00:00 count, 20261225 2026-12-25 01:00:00 count")
	begins("a table by the month", "tunnel_1h", day, "202612 2026-12-25 00:00:00 count")
	before := everything(t, db)
	if _, err := s.Tidy(t.Context()); err != nil || len(gone(before, everything(t, db))) != 0 {
		t.Errorf("%v went (%v)", gone(before, everything(t, db)), err)
	}
}
