package chstore

import (
	"context"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/spread/madeup"
)

// One table refuses its part of a batch. The measures of that batch wait too: they would call minutes complete whose flows
// are not in the database.
func TestMeasuresComeAfterTheirFlows(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	s := newStore(t, o)
	for _, table := range []string{"flow", "outside_1h"} {
		if err := execute(t, db, "ALTER TABLE "+table+" ADD CONSTRAINT refuse CHECK 0"); err != nil {
			t.Fatal(err)
		}
		b := batch(1, 1_000, ten)
		b.Health = []model.Health{health(0)}
		send := s.Prepare(b)
		if err := send(t.Context(), false); err == nil {
			t.Fatalf("%s took the batch", table)
		}
		if n := count(t, db, "SELECT count() AS n FROM coverage_1m"); n != 0 {
			t.Errorf("%s has no flows of the batch, and the coverage has %d rows", table, n)
		}
		if err := execute(t, db, "ALTER TABLE "+table+" DROP CONSTRAINT refuse"); err != nil {
			t.Fatal(err)
		}
		if err := send(t.Context(), true); err != nil {
			t.Fatal(err)
		}
		if n := count(t, db, "SELECT count() AS n FROM coverage_1m"); n == 0 {
			t.Error("the coverage of the batch is missing after the second try")
		}
		for _, table := range []string{"flow", "outside_1h", "interface_1m", "interface_1h", "site_pair_1m", "site_pair_1h", "range_pair_5m", "range_pair_1h", "outside_5m", "host_5m", "coverage_1m"} {
			if err := execute(t, db, "TRUNCATE TABLE "+table); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// A spool folder comes back after flod used another one: all that waited in it is stored, and once.
func TestASpoolThatComesBack(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	var all []model.Flow
	use := func(dir string, feed bool, at time.Time, batches ...int) *spool.Spool {
		t.Helper()
		s, err := spool.Open(t.Context(), spoolOptions(dir, newStore(t, o)))
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		stop := func() { cancel(); _ = s.Run(ctx) }
		if feed {
			stop = runSpool(t, s)
		}
		for i, n := range batches {
			flows := madeup.Flows(uint64(len(all)+i), n, at)
			all = append(all, flows...)
			if err := s.Put(t.Context(), flows); err != nil {
				t.Fatal(err)
			}
		}
		if feed {
			if err := s.Drain(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		stop()
		return s
	}
	disk, other := t.TempDir(), t.TempDir()
	use(disk, true, ten, 300)
	use(disk, false, ten.Add(time.Minute), 5_000, 500)
	use(other, true, ten.Add(time.Hour), 5_000, 5_000, 100)
	s := use(disk, true, ten.Add(2*time.Hour), 200)
	if len(s.Faults()) > 0 {
		t.Errorf("the faults are %q", s.Faults())
	}
	checkRecords(t, db, all)
	checkSummaries(t, db)
}

func TestWhoseABatchIs(t *testing.T) {
	t.Parallel()
	_, o := database(t)
	s := newStore(t, o)
	b := batch(7, 100, ten)
	if err := s.Prepare(b)(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	from, to := b.Flows[0].Received, b.Flows[0].Received
	for _, f := range b.Flows {
		from, to = min(from, f.Received), max(to, f.Received)
	}
	const day = 24 * 3600 * 1000
	for _, c := range []struct {
		name         string
		batch        uint64
		from, to     int64
		mine, others bool
	}{
		{"the same", 7, from, to, true, false}, {"later flows", 7, to + 1, to + 9, false, true}, {"earlier flows", 7, from - 9, from - 1, false, true},
		{"no such batch", 8, from, to, false, false}, {"a day that may be gone", 6, from - 2*day, to - 2*day, true, false},
	} {
		mine, others, err := s.Whose(t.Context(), 1, c.batch, c.from, c.to)
		if mine != c.mine || others != c.others || err != nil {
			t.Errorf("%s: mine %v, others %v (%v)", c.name, mine, others, err)
		}
	}
}
