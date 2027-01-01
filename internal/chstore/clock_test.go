package chstore

import (
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// The clock is some days ahead over a midnight while a limit is exceeded, so a day goes that is still to come. Then the clock is right again. That
// day is collected, and it stays. The pages hear that the records are whole from the next hour on: those of this morning went too.
func TestADayThatWentWhileTheClockWasAheadComes(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	keep, clock := long(), o.Clock.(*model.TestClock)
	keep.MaxSize = 1
	o.Keep = func() Keep { return keep }
	s := newStore(t, o)
	old(t, s, 2, 1, 0)
	n := uint64(100)
	day := func(ahead, looks int) {
		clock.Set(ten.AddDate(0, 0, ahead))
		n++
		testdb.Must(t, s.Prepare(batch(n, 1_000, clock.Now()))(t.Context(), false))
		for range looks {
			_, err := s.Tidy(t.Context())
			testdb.Must(t, err)
			clock.Add(earlyEvery)
		}
	}
	day(3, 4)
	day(4, 2)
	const list = "SELECT arrayStringConcat(arraySort(groupArray(concat(toString(partition), ' ', toString(until)))), ', ') AS n FROM (SELECT partition, max(until) AS until FROM removed_part GROUP BY partition)"
	if got := testdb.Text(t, db, list); got != "20261224 2026-12-25 00:00:00, 20261225 2026-12-26 00:00:00, 20261226 2026-12-27 00:00:00, 20261229 2026-12-30 00:00:00" {
		t.Fatalf("while the clock was ahead these went: %s", got)
	}
	keep.MaxSize = 0
	day(0, 1)
	if got := testdb.Text(t, db, list); got != "20261224 2026-12-25 00:00:00, 20261225 2026-12-26 00:00:00, 20261226 2026-12-26 11:00:00, 20261229 2026-12-30 00:00:00" {
		t.Errorf("with the clock right again, these are written down: %s", got)
	}
	for ahead := range 5 {
		day(ahead, 1)
	}
	if got := partitionsOf(t, db, "flow"); got != "20261226 20261227 20261228 20261229 20261230" {
		t.Errorf("these days are there: %s", got)
	}
	keep.MaxSize = 1
	day(5, 4) // each of them can go early once more
	if got := partitionsOf(t, db, "flow"); got != "20261230 20261231" {
		t.Errorf("after the limit these days are there: %s", got)
	}
}

// A limit took a day while the clock was ahead. With the clock right again it waits its ten minutes between two days, as always.
func TestThePauseAfterAClockThatWasAhead(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	keep, clock := long(), o.Clock.(*model.TestClock)
	keep.MaxSize = 1
	o.Keep = func() Keep { return keep }
	s := newStore(t, o)
	old(t, s, 6, 5, 4, 3, 2, 1, 0)
	for _, x := range []struct {
		at   time.Time
		left string
	}{
		{ten.AddDate(0, 0, 40), "20261221 20261222 20261223 20261224 20261225 20261226"},
		{ten.Add(time.Minute), "20261222 20261223 20261224 20261225 20261226"},
		{ten.Add(2 * time.Minute), "20261222 20261223 20261224 20261225 20261226"},
		{ten.Add(-5 * time.Minute), "20261222 20261223 20261224 20261225 20261226"}, // a small step back is no reason either
		{ten.Add(10 * time.Minute), "20261222 20261223 20261224 20261225 20261226"},
		{ten.Add(11 * time.Minute), "20261223 20261224 20261225 20261226"},
	} {
		clock.Set(x.at)
		_, err := s.Tidy(t.Context())
		testdb.Must(t, err)
		if got := partitionsOf(t, db, "flow"); got != x.left {
			t.Errorf("at %s these days are left: %s", x.at.Format(time.DateTime), got)
		}
	}
}

// The clock of the server is behind for a minute, until the time service sets it. What is gone stays gone: a record that comes late for such a day
// goes at the next clean-up, and no correction takes it for the whole day.
func TestTheRemovedDaysAfterAClockThatWasBehind(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	clock := o.Clock.(*model.TestClock)
	s := newStore(t, o)
	old(t, s, 6, 5, 4, 3, 2, 1, 0)
	_, err := s.Remove(t.Context(), ten.AddDate(0, 0, -1), true, func(float64) {})
	testdb.Must(t, err)
	const list = "SELECT toString(arraySort(groupArray(tuple(table, partition, until)))) AS n FROM removed_part FINAL"
	before := testdb.Text(t, db, list)
	for i, at := range []time.Time{time.Date(2020, 1, 1, 0, 1, 0, 0, time.UTC), ten.AddDate(0, -7, 0), ten.AddDate(0, 0, -8), ten} {
		clock.Set(at)
		testdb.Must(t, s.Prepare(batch(uint64(100+i), 10, ten.AddDate(0, 0, -3)))(t.Context(), false))
		_, err := s.Tidy(t.Context())
		testdb.Must(t, err)
		if got := testdb.Text(t, db, list); got != before {
			t.Errorf("at %s these are gone: %s, and before %s", at.Format(time.DateTime), got, before)
		}
	}
	if got := partitionsOf(t, db, "flow"); got != "20261225 20261226" {
		t.Errorf("after the clean-up these days are there: %s", got)
	}
}
