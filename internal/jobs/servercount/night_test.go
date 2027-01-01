package servercount

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/servers"
)

// The job runs over midnight, and flod removes the oldest day of flow records by its age, as each night. The job goes on with the other days. Those that
// it made follow the servers of now, and what is older stays as it was counted.
func TestTheJobRunsOverMidnight(t *testing.T) {
	t.Parallel()
	first := newYear.AddDate(0, 0, -11) // 10 whole days as shipped, and the one of now
	for made, since := range map[int]time.Time{
		1:  first.Add(25 * time.Hour), // the first hour of the next day has a part of the records that went
		10: first.Add(24 * time.Hour), // that day was made while they were there
		11: first,                     // all days were made, and server_1h is still to come
	} {
		t.Run(fmt.Sprint(made, " days before midnight"), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			for i := range uint64(11) {
				day := first.AddDate(0, 0, int(i))
				w.put(1, 1+i, append(several(700+i, 200, day.Add(12*time.Hour)), several(720+i, 200, day.Add(time.Duration(i)*2*time.Minute))...)) // some begin on the day before
			}
			w.clock.Set(newYear.Add(-30 * time.Minute))
			w.tick()
			w.count()
			before := w.plain(w.servers.table, func(at time.Time) bool { return at.Before(since) })
			w.servers.table = network(t, servers.Entry{Server: 110, Range: netip.MustParsePrefix("198.18.0.0/21"), Own: true})
			o, days := w.options(), 0
			o.step = func(does string) {
				if !strings.HasPrefix(does, "EXCHANGE TABLES server_5m") {
					return
				}
				if days++; days == made {
					w.clock.Set(newYear.Add(5 * time.Minute))
					if disk, err := w.store.Tidy(t.Context()); err != nil || disk.Days != 10 {
						t.Errorf("%d whole days of records are left, want 10 (%v)", disk.Days, err)
					}
				}
			}
			w.c = New(o)
			w.count()
			w.right("after the job", w.plain(w.servers.table, func(at time.Time) bool { return !at.Before(since) }).and(before))
			if told := w.servers.since; len(told) != 2 || !told[1].Equal(since) {
				t.Errorf("counted since %v, want %s", told, since)
			}
			w.tick()
			if w.jobs() != 0 {
				t.Error("every day with flow records is counted by the servers of now, and there is a job")
			}
		})
	}
}

// flo-worker is off, and flow records that nobody counted go by their age. When it is back, the servers are counted from then on: before, they would show
// no traffic for a time in which there was some. When no traffic is missing, or only late, nothing moves.
func TestFlowRecordsGoBeforeTheyAreCounted(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	day := func(n int) time.Time { return newYear.AddDate(0, 0, n) }
	w.put(1, 1, several(1, 500, day(0).Add(12*time.Hour)))
	w.clock.Set(day(0).Add(13 * time.Hour))
	w.tick()
	w.count()
	back := func(at time.Time, what string, want ...time.Time) {
		t.Helper()
		w.clock.Set(at)
		if _, err := w.store.Tidy(t.Context()); err != nil {
			t.Fatal(err)
		}
		w.servers.from = nil
		w.restart()
		w.tick()
		w.tick()
		if !slices.EqualFunc(w.servers.from, want, time.Time.Equal) {
			t.Errorf("%s: the servers are counted from %v on, want %v", what, w.servers.from, want)
		}
	}
	w.put(1, 2, several(2, 500, day(1).Add(12*time.Hour)))
	back(day(2), "all records are there")
	next := uint64(3)
	for n := 2; n <= 14; n++ { // off from day 2 on. On day 15 the records of days 0 to 4 are gone
		w.put(1, next, several(next, 200, day(n).Add(12*time.Hour)))
		next++
	}
	back(day(15), "records went that nobody counted", day(5))
	w.right("what was counted, and what is left", w.plain(w.servers.table, func(at time.Time) bool { return at.Before(day(2)) || !at.Before(day(5)) }))
	w.put(1, next, several(next, 200, day(15).Add(12*time.Hour)))
	back(day(16), "a day later")
}
