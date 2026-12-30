package spool

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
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

// The database lost batches that it had: its newest ones, those of a summary alone, or more than the spool still holds. The spool sees it at
// the next start and sends them again. What it does not hold is missing, and the coverage of the minutes until then says so.
func TestADatabaseThatForgot(t *testing.T) {
	for _, c := range []struct {
		name        string
		lose        func(*memory)
		gone        int // batches that are no longer in the spool
		flows, sums int
		says        string
		share       float32 // of the minute in which the spool begins now
	}{
		{"nothing", func(*memory) {}, 0, 700, 700, "", 1},
		{"the newest three", func(m *memory) { lose(m.flows, 4); lose(m.sums, 4) }, 0, 700, 700, "lost 3 batches", 1},
		{"one, of a summary", func(m *memory) { lose(m.sums, 6) }, 0, 700, 700, "lost 1 batch ", 1},
		{"one, and two of a summary", func(m *memory) { lose(m.flows, 6); lose(m.sums, 5) }, 0, 700, 700, "lost 2 batches", 1},
		{"all that the spool holds", func(m *memory) { lose(m.flows, 4); lose(m.sums, 4) }, 3, 700, 700, "lost 3 batches", 1},
		{"all, and the spool holds all", func(m *memory) { lose(m.flows, 1); lose(m.sums, 1) }, 0, 700, 700, "lost 6 batches", 1},
		{"more than the spool holds", func(m *memory) { lose(m.flows, 1); lose(m.sums, 1) }, 3, 400, 400, "It does not hold older ones", 0},
	} {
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
			files, err := filepath.Glob(filepath.Join(o.Directory, "*.batch"))
			for _, f := range files[:c.gone] {
				err = errors.Join(err, os.Remove(filepath.Join(o.Directory, filepath.Base(f))))
			}
			db.set(func() { c.lose(db) })
			s = open(t, o)
			stop = run(t, s)
			put(t, s, 7, 100)
			begins, _ := parseName(filepath.Base(files[c.gone]))
			health := model.Health{Coverage: []model.CoverageMinute{{Time: begins.first.Unix() / 60 * 60, Direction: model.In, Share: 1}, {Time: begins.first.Unix()/60*60 + 60, Direction: model.In, Share: 1}}}
			err = errors.Join(err, s.PutHealth(t.Context(), health))
			time.Sleep(5 * time.Second)
			synctest.Wait()
			if err != nil {
				t.Fatal(err)
			}
			sums := 0
			for _, n := range db.sums {
				sums += n
			}
			if faults := strings.Join(s.Faults(), " "); db.stored() != c.flows || sums != c.sums || !strings.Contains(faults, c.says) || (c.says == "") != (faults == "") {
				t.Errorf("%s: the database has %d and %d flows, want %d and %d, and the faults are %q", c.name, db.stored(), sums, c.flows, c.sums, faults)
			}
			if got := db.measures[len(db.measures)-1].Coverage; got[0].Share != c.share || got[1].Share != 1 {
				t.Errorf("%s: the measures of the minutes around the first batch are %+v, want %v and 1", c.name, got, c.share)
			}
			stop()
		})
	}
}

// A quiet minute has a batch with measures of the routers alone. The database cannot say whether it has that one. After a loss it comes
// again with the first lost flows: without it the time would count as not measured for good.
func TestMeasuresWithoutFlowsComeBack(t *testing.T) {
	// Batch 1 and 3 have measures alone, 2 and 4 have flows.
	for from, want := range map[uint64]int{1: 2, 4: 1} {
		synctest.Test(t, func(t *testing.T) {
			db := newMemory()
			o := options(t.TempDir(), small, db)
			s := open(t, o)
			stop := run(t, s)
			for i := range uint64(2) {
				quiet := model.Health{Coverage: []model.CoverageMinute{{Time: int64(60 * i), Direction: model.In, Share: 1}}}
				if err := errors.Join(s.PutHealth(t.Context(), quiet), s.Drain(t.Context())); err != nil {
					t.Fatal(err)
				}
				put(t, s, i, 100)
				if err := s.Drain(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			stop()
			db.set(func() {
				lose(db.flows, from)
				lose(db.sums, from)
				db.measures = nil
			})
			s = open(t, o)
			stop = run(t, s)
			put(t, s, 7, 100) // flod looks back when a new batch comes
			time.Sleep(5 * time.Second)
			synctest.Wait()
			stop()
			came := 0
			for _, h := range db.measures {
				came += len(h.Coverage)
			}
			if came != want || db.stored() != 300 {
				t.Errorf("lost from batch %d on: %d measures came again, want %d, and the database has %d flows", from, came, want, db.stored())
			}
		})
	}
}

// The days of the last batches went early, because a person removed them, and one batch after them is lost. Only that one goes again.
func TestWhatWentEarlyIsNotLost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db, dir := newMemory(), t.TempDir()
		o := options(dir, small, db)
		s := open(t, o)
		stop := run(t, s)
		for i := range uint64(4) {
			put(t, s, i, 100)
			time.Sleep(5 * time.Second)
		}
		stop()
		lost := maps.Clone(db.flows)
		db.set(func() { lose(db.flows, 0); lose(db.sums, 0); db.gone = 3 })
		s = open(t, o)
		stop = run(t, s)
		put(t, s, 7, 100)
		time.Sleep(5 * time.Second)
		stop()
		if len(lost) != 4 || db.stored() != 200 || db.flows[4] != 100 || !strings.Contains(strings.Join(s.Faults(), " "), "lost 1 batch that it had") {
			t.Errorf("the database has %v of %v, and flod says %q", db.flows, lost, s.Faults())
		}
	})
}

// lose takes the batches from a number on.
func lose(batches map[uint64]int, from uint64) {
	maps.DeleteFunc(batches, func(n uint64, _ int) bool { return n >= from })
}

func TestMeasure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		db.disk = Disk{Used: 30, All: 100, LimitBy: "max_size", LimitBytes: 40, LimitUsed: 25, Records: 15, Summaries: 10, Days: 3, Notes: []string{"A day went early."}}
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
		if m.LimitBy != "max_size" || m.LimitBytes != 40 || m.LimitUsed != 25 || m.RecordBytes != 15 || m.SummaryBytes != 10 || m.RecordDays != 3 {
			t.Errorf("of the limit: %+v", m)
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
