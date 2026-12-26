package spool

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

func TestAHoldStopsTheDelivery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		s := open(t, options(t.TempDir(), small, db))
		stop := run(t, s)
		put(t, s, 1, 100)
		synctest.Wait()
		h, err := s.Hold(t.Context(), time.Minute)
		if err != nil || !h.Ends.Equal(time.Now().Add(time.Minute)) {
			t.Fatalf("the hold is %+v (%v)", h, err)
		}
		if _, err := s.Hold(t.Context(), time.Minute); err == nil {
			t.Error("two holds at once")
		}
		put(t, s, 2, 100)
		time.Sleep(30 * time.Second)
		if got := db.stored(); got != 100 {
			t.Errorf("during the hold the database got %d flows, want 100", got)
		}
		if st := s.Status(); st.Hold == nil || st.Hold.ID != h.ID || st.Records != 100 {
			t.Errorf("the status is %+v", st)
		}
		if err := s.Release(t.Context(), "another"); err == nil {
			t.Error("a hold was released by a wrong ID")
		}
		if held, err := s.Held(t.Context(), h.ID); err != nil || held.ID != h.ID {
			t.Errorf("the hold is not in force: %v", err)
		}
		if err := s.Release(t.Context(), h.ID); err != nil {
			t.Error(err)
		}
		synctest.Wait()
		if got := db.stored(); got != 200 {
			t.Errorf("after the hold the database has %d flows, want 200", got)
		}
		if _, err := s.Held(t.Context(), h.ID); err == nil {
			t.Error("a released hold is still in force")
		}

		h, err = s.Hold(t.Context(), time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		put(t, s, 3, 100)
		time.Sleep(time.Minute + time.Second) // the job died
		synctest.Wait()
		if _, err := s.Held(t.Context(), h.ID); err == nil || db.stored() != 300 {
			t.Errorf("a hold did not end by itself: %d flows, want 300", db.stored())
		}
		stop()
	})
}

// A rebuild must never see half a batch. So a hold waits for the one on its way, and for one that failed.
func TestAHoldWaitsForAWholeBatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		db.slow = make(chan struct{})
		s := open(t, options(t.TempDir(), small, db))
		stop := run(t, s)
		put(t, s, 1, 100)
		synctest.Wait()
		granted := make(chan error)
		hold := func() {
			ctx, cancel := context.WithTimeout(t.Context(), 9*time.Second)
			defer cancel()
			h, err := s.Hold(ctx, time.Minute)
			if err == nil {
				err = s.Release(t.Context(), h.ID)
			}
			granted <- err
		}
		go hold()
		synctest.Wait()
		select {
		case err := <-granted:
			t.Fatalf("a hold was given in the middle of a batch (%v)", err)
		default:
		}
		db.set(func() { db.away = true })
		db.slow <- struct{}{}
		if err := <-granted; err == nil || !strings.Contains(err.Error(), "only in part") {
			t.Errorf("a hold beside half a batch gives %v", err)
		}
		db.set(func() { db.away = false })
		close(db.slow)
		go hold()
		if err := <-granted; err != nil || db.stored() != 100 {
			t.Errorf("a hold after the batch: %v, with %d flows", err, db.stored())
		}
		stop()
	})
}

// Many batches wait. A hold does not have to wait for all of them.
func TestAHoldGoesFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		db.slow = make(chan struct{})
		s := open(t, options(t.TempDir(), small, db))
		stop := run(t, s)
		for i := range uint64(5) {
			put(t, s, i, 100)
		}
		db.slow <- struct{}{} // now the delivery is sure, and the second batch is on its way
		synctest.Wait()
		go func() { db.slow <- struct{}{}; db.slow <- struct{}{} }()
		if _, err := s.Hold(t.Context(), time.Minute); err != nil || db.stored() != 200 {
			t.Errorf("the hold came after %d flows, want 200 (%v)", db.stored(), err)
		}
		<-db.slow
		stop()
	})
}

func TestDrain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		db.away = true
		s := open(t, options(t.TempDir(), small, db))
		stop := run(t, s)
		if err := s.Drain(t.Context()); err != nil {
			t.Errorf("an empty spool: %v", err)
		}
		put(t, s, 1, 130)
		put(t, s, 2, 30)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		if err := s.Drain(ctx); err == nil || !strings.Contains(err.Error(), "160 flows still wait") {
			t.Errorf("a drain without a database gives %v", err)
		}
		db.set(func() { db.away = false })
		if err := s.Drain(t.Context()); err != nil || db.stored() != 160 {
			t.Errorf("a drain gives %v, and the database has %d flows, want 160", err, db.stored())
		}
		stop()
	})
}

func TestAReplayFillsWhatIsMissing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		o := options(t.TempDir(), small, db)
		clock := o.Clock.(*model.TestClock)
		s := open(t, o)
		stop := run(t, s)
		for i := range uint64(5) {
			put(t, s, i, 100)
			clock.Add(time.Minute)
			synctest.Wait()
		}
		if err := s.Replay(t.Context(), ten.Add(-time.Second)); err == nil || !strings.Contains(err.Error(), "2026-12-26T10:00:00Z") {
			t.Errorf("a time before the oldest batch gives %v", err)
		}
		again := func(from time.Time) {
			t.Helper()
			if err := s.Replay(t.Context(), from); err != nil {
				t.Fatal(err)
			}
			time.Sleep(5 * time.Second)
			synctest.Wait()
			if got := db.stored(); got != 500 {
				t.Errorf("after a replay the database has %d flows, want 500", got)
			}
		}
		again(ten) // all of it is there
		db.set(func() { delete(db.flows, 4); delete(db.flows, 5) })
		again(ten.Add(3*time.Minute + 30*time.Second)) // in the middle of batch 4
		stop()
	})
}

// A replay in the middle of a batch: the batch is stored, and the feed goes back all the same.
func TestAReplayDuringADelivery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		s := open(t, options(t.TempDir(), small, db))
		stop := run(t, s)
		put(t, s, 1, 100)
		put(t, s, 2, 100)
		time.Sleep(time.Second)
		db.set(func() { db.slow = make(chan struct{}) })
		put(t, s, 3, 100)
		synctest.Wait()
		if err := s.Replay(t.Context(), ten); err != nil {
			t.Fatal(err)
		}
		db.slow <- struct{}{}
		synctest.Wait()
		if st := s.Status(); st.Databases[0].Stored != 0 {
			t.Errorf("the replay is forgotten: the cursor is %d", st.Databases[0].Stored)
		}
		close(db.slow)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if got := db.stored(); got != 300 || s.Status().Records != 0 {
			t.Errorf("the database has %d flows, want 300", got)
		}
		stop()
	})
}

// The database lost its newest batches, such as with its disk. The spool sees it and sends them again.
func TestADatabaseThatForgot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		o := options(t.TempDir(), small, db)
		s := open(t, o)
		stop := run(t, s)
		for i := range uint64(6) {
			put(t, s, i, 100)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		stop()
		db.set(func() { delete(db.flows, 4); delete(db.flows, 5); delete(db.flows, 6) })
		s = open(t, o)
		stop = run(t, s)
		put(t, s, 7, 100)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if faults := strings.Join(s.Faults(), " "); db.stored() != 700 || !strings.Contains(faults, "lost 3 batches") {
			t.Errorf("the database has %d flows, want 700, and the faults are %q", db.stored(), faults)
		}
		stop()
	})
}

func TestMeasure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		db.disk = Disk{Used: 30, All: 100, Early: []string{"A day went early."}}
		o := options(t.TempDir(), small, db)
		o.Clock.(*model.TestClock).Add(5 * time.Second)
		s := open(t, o)
		stop := run(t, s)
		put(t, s, 1, 100)
		synctest.Wait()
		var m model.CollectorMinute
		s.Measure(&m)
		if m.SearchableMs < 2_000 || m.SearchableMs > 5_000 || m.SpoolLimit != 10<<20 || m.SpoolRecords != 0 || m.DiskUsed != 30 || m.DiskAll != 100 {
			t.Errorf("after one batch: %+v", m)
		}
		if faults := s.Faults(); len(faults) != 1 || faults[0] != "A day went early." {
			t.Errorf("the faults are %q", faults)
		}
		db.set(func() { db.away = true })
		put(t, s, 2, 120)
		o.Clock.(*model.TestClock).Add(time.Minute)
		m = model.CollectorMinute{}
		s.Measure(&m)
		if m.SearchableMs != 0 || m.SpoolRecords != 120 || m.OldestMs != 60_000 || m.SpoolBytes == 0 || m.DiskAll != 100 {
			t.Errorf("while a batch waits: %+v", m)
		}
		stop()
	})
}
