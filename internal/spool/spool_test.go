package spool

import (
	"context"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spread/madeup"
)

var small = Limits{Bytes: 10 << 20, Records: 100, Wait: 3 * time.Second}

func TestLimitsComeFromTheOptions(t *testing.T) {
	c, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := LimitsFrom(c), (Limits{Bytes: 100 << 30, Records: 250_000, Wait: 3 * time.Second}); got != want {
		t.Errorf("the defaults give %+v, want %+v", got, want)
	}
}

func TestABatchGoesWhenItIsFullOrItsTimeIsOver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		s := open(t, options(t.TempDir(), small, db))
		stop := run(t, s)
		put(t, s, 1, 99)
		put(t, s, 2, 1) // full
		put(t, s, 3, 60)
		put(t, s, 4, 60) // does not fit: a batch has 100 at most
		time.Sleep(time.Second)
		synctest.Wait()
		if got := db.stored(); got != 160 {
			t.Errorf("after a second the database has %d flows, want 160", got)
		}
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if got := db.stored(); got != 220 || !slices.Equal(db.order, []uint64{1, 2, 3}) {
			t.Errorf("after the time of a batch the database has %d flows in %v, want 220 in 3 batches", got, db.order)
		}
		if st := s.Status(); st.Records != 0 || st.Bytes != 0 || !st.Oldest.IsZero() || st.Batch != 3 || st.Databases[0].Stored != 3 {
			t.Errorf("the status of an empty spool is %+v", st)
		}
		stop()
	})
}

// The disk is nearly full, by whatever is on it. Stored batches go, the oldest first and only as many as it takes, before the spool
// writes anything else. What waits stays.
func TestStoredBatchesLeaveAFullDisk(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		s := open(t, options(t.TempDir(), small, db))
		var need atomic.Int64
		s.lacking = func(string) int64 { return need.Load() }
		stop := run(t, s)
		for i := range uint64(5) {
			put(t, s, i, 100)
			time.Sleep(time.Second)
		}
		one := onDisk(t, s) / 5
		need.Store(2*one + one/2)
		put(t, s, 5, 100)
		time.Sleep(time.Second)
		if left := onDisk(t, s) / one; left != 3 || db.stored() != 600 {
			t.Errorf("%d batches are left of 6, want 3, and %d flows are stored", left, db.stored())
		}
		db.set(func() { db.away = true })
		need.Store(100 * one)
		put(t, s, 6, 100)
		put(t, s, 7, 100)
		time.Sleep(time.Second)
		if s.Status().Records != 200 {
			t.Errorf("%d flows wait, want 200", s.Status().Records)
		}
		db.set(func() { db.away = false })
		time.Sleep(time.Minute)
		if db.stored() != 800 || onDisk(t, s) != 0 {
			t.Errorf("%d flows are stored, and the disk still has %d bytes", db.stored(), onDisk(t, s))
		}
		stop()
	})
}

// While the database is away, small amounts gather in large batches, and all of them arrive in order.
func TestAnOutage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		db.away = true
		s := open(t, options(t.TempDir(), small, db))
		stop := run(t, s)
		for i := range uint64(60) { // 10 minutes
			put(t, s, i, 10)
			if err := s.PutHealth(t.Context(), model.Health{}); err != nil {
				t.Fatal(err)
			}
			time.Sleep(10 * time.Second)
		}
		st := s.Status()
		if st.Records != 600 || st.Databases[0].Error == "" || !strings.Contains(strings.Join(s.Faults(), " "), errAway.Error()) {
			t.Errorf("during the outage the status is %+v with the faults %q", st, s.Faults())
		}
		db.set(func() { db.away = false })
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if db.stored() != 600 || db.health != 60 || !slices.IsSorted(db.order) || len(db.order) > 8 {
			t.Errorf("after the outage: %d flows and %d measures in the batches %v, want 600 and 60 in about 7", db.stored(), db.health, db.order)
		}
		if st := s.Status(); st.Records != 0 || len(s.Faults()) > 0 {
			t.Errorf("after the outage the status is %+v with the faults %q", st, s.Faults())
		}
		stop()
	})
}

// Every way to fail, at random, with a kill now and then. Each flow is stored once.
func TestOnceInSpiteOfFaults(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db, dir := newMemory(), t.TempDir()
		r := rand.New(rand.NewPCG(1, 1))
		faults := rand.New(rand.NewPCG(2, 2))
		db.fail = func(uint64) (before, after error) {
			switch faults.IntN(4) {
			case 0:
				return errAway, nil
			case 1:
				return nil, errors.New("the answer is lost")
			}
			return nil, nil
		}
		total := 0
		for i := range uint64(200) {
			s := open(t, options(dir, small, db))
			ctx, cancel := context.WithCancel(t.Context())
			for _, f := range s.feeds { // Run without its end: a killed flod seals nothing
				f.work.Go(func() { s.feed(ctx, f) })
			}
			for range r.IntN(5) {
				n := 1 + r.IntN(90)
				put(t, s, i, n)
				total += n
			}
			time.Sleep(time.Duration(r.IntN(10_000)) * time.Millisecond)
			cancel()
			s.feeds[0].work.Wait()
			kill(s)
		}
		db.set(func() { db.fail = nil })
		s := open(t, options(dir, small, db))
		stop := run(t, s)
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := db.stored(); got != total || !slices.IsSorted(db.order) {
			t.Errorf("the database has %d flows, want %d, in order", got, total)
		}
		stop()
	})
}

func TestAFullSpool(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		db.away = true
		limits := small
		limits.Bytes = 100_000
		s := open(t, options(t.TempDir(), limits, db))
		stop := run(t, s)
		total := 0
		fill := func() (flows int) {
			for _, n := range []int{50, 1} { // to the last flow that fits
				var err error
				for i := uint64(0); err == nil; i++ {
					if err = s.Put(t.Context(), madeup.Flows(i, n, ten)); err == nil {
						flows += n
					}
				}
				if !errors.Is(err, model.ErrSpoolFull) {
					t.Fatalf("after %d flows: %v", flows, err)
				}
			}
			total += flows
			return flows
		}
		if n := fill(); n < 1_000 || n > 1_250 {
			t.Errorf("%d bytes hold %d flows, want about 1,150", limits.Bytes, n)
		}
		if err := s.PutHealth(t.Context(), model.Health{}); err != nil {
			t.Errorf("a full spool refuses the measures that say so: %v", err)
		}
		if faults := s.Faults(); len(faults) == 0 || !strings.Contains(faults[0], "full") {
			t.Errorf("the faults are %q", faults)
		}
		db.set(func() { db.away = false })
		time.Sleep(10 * time.Second)
		synctest.Wait()
		db.set(func() { db.away = true })
		if n := fill(); n < 1_000 { // stored batches make place
			t.Errorf("the second outage has place for %d flows only", n)
		}
		db.set(func() { db.away = false })
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if got := db.stored(); got != total {
			t.Errorf("the database has %d flows, want %d", got, total)
		}
		if used := onDisk(t, s); used > limits.Bytes || used != s.size {
			t.Errorf("the spool uses %d bytes of %d, and counts %d", used, limits.Bytes, s.size)
		}
		stop()
	})
}

// tight is a disk with little space: each write needs a stored batch to go first, as long as there is one.
type tight struct {
	file
	s      *Spool
	before int64
}

func (d *tight) WriteAt(b []byte, at int64) (int, error) {
	if d.s.size >= d.before {
		_, _ = d.file.WriteAt(b[:len(b)/2], at) // half of it fits
		return len(b) / 2, syscall.ENOSPC
	}
	return d.file.WriteAt(b, at)
}

func TestAFullDisk(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		o := options(t.TempDir(), small, db)
		s := open(t, o)
		stop := run(t, s)
		put(t, s, 1, 100)
		time.Sleep(time.Second)
		db.set(func() { db.away = true })
		put(t, s, 2, 10)
		swap := func(f file) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.filling.file = f
		}
		disk := &tight{s.filling.file, s, s.size}
		swap(disk)
		put(t, s, 3, 10) // the stored batch goes
		if len(s.sealed) != 0 {
			t.Errorf("%d stored batches are still there", len(s.sealed))
		}
		disk.before = 0
		if err := s.Put(t.Context(), madeup.Flows(4, 10, ten)); !errors.Is(err, model.ErrSpoolFull) {
			t.Errorf("a full disk gives %v", err)
		}
		swap(disk.file)
		put(t, s, 5, 10)
		db.set(func() { db.away = false })
		if err := s.Drain(t.Context()); err != nil || db.stored() != 130 || len(s.Faults()) > 0 {
			t.Errorf("the database has %d flows, want 130 (%v), and the faults are %q", db.stored(), err, s.Faults())
		}
		stop()
	})
}

func TestStoredBatchesGoAfterADay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		o := options(t.TempDir(), small, db)
		s := open(t, o)
		stop := run(t, s)
		put(t, s, 1, 100)
		time.Sleep(5 * time.Second)
		o.Clock.(*model.TestClock).Add(keepFor + time.Second)
		put(t, s, 2, 100)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		stop()
		files, err := filepath.Glob(filepath.Join(o.Directory, "*.batch"))
		if err != nil || len(files) != 1 || !strings.Contains(files[0], "00000002-") {
			t.Errorf("these batches stay: %v (%v), want the second one only", files, err)
		}
	})
}

// A new number is above every one that a database has seen, also with a new or an older spool.
func TestNumbersNeverBeginAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		db.flows[500] = 1
		o := options(t.TempDir(), small, db)
		s := open(t, o)
		if s.next != 501 {
			t.Errorf("a new spool begins with %d, want 501", s.next)
		}
		kill(s)
		db.away = true
		s = open(t, options(t.TempDir(), small, db))
		if s.next != uint64(time.Now().UnixMilli())+1 {
			t.Errorf("a new spool without a database begins with %d, want the time in ms", s.next)
		}
		kill(s)
		if err := os.WriteFile(cursorPath(o.Directory, "main"), []byte("700\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		db.away = false
		if s = open(t, o); s.next != 701 {
			t.Errorf("a spool with the cursor 700 goes on with %d, want 701", s.next)
		}
		kill(s)
	})
}

func TestOneFlodAtATime(t *testing.T) {
	o := options(t.TempDir(), small)
	s := open(t, o)
	if _, err := Open(t.Context(), o); err == nil || !strings.Contains(err.Error(), "another flod") {
		t.Errorf("a second flod gets %v", err)
	}
	kill(s)
	kill(open(t, o))
}

// A batch that cannot be read whole stops nothing, and flo says how many flows are lost.
func TestADamagedBatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		o := options(t.TempDir(), small, db)
		s := open(t, o)
		put(t, s, 1, 60)
		put(t, s, 2, 40)
		put(t, s, 3, 100)
		path := filepath.Join(o.Directory, s.sealed[0].name())
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		data[len(data)-5] ^= 1
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		put(t, s, 4, 100)
		if err := os.Remove(filepath.Join(o.Directory, s.sealed[2].name())); err != nil {
			t.Fatal(err)
		}
		put(t, s, 5, 100)
		stop := run(t, s)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		faults := strings.Join(s.Faults(), " ")
		if db.stored() != 260 || !strings.Contains(faults, "40 of its 100 flows are lost") || !strings.Contains(faults, "the file is gone. 100 of its 100 flows are lost") {
			t.Errorf("the database has %d flows, want 260, and the faults are %q", db.stored(), faults)
		}
		stop()
	})
}

func TestPutRefusesTooMany(t *testing.T) {
	s := open(t, options(t.TempDir(), small))
	defer kill(s)
	if err := s.Put(t.Context(), make([]model.Flow, maxPut+1)); err == nil {
		t.Error("a frame that is too large was taken")
	}
	if err := s.Put(t.Context(), nil); err != nil || s.filling != nil {
		t.Errorf("no flows at all: %v", err)
	}
}
