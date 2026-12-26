package spool

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spread/madeup"
)

// change opens a file of the spool, and writes what edit makes of it.
func change(t *testing.T, path string, edit func([]byte)) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	edit(data)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func setNeeds(n uint16) func([]byte) {
	return func(b []byte) { binary.LittleEndian.PutUint16(b[10:], n) }
}

// A batch of a newer flod waits, and all behind it. Passed over, it would be lost: no table takes it after a later one.
func TestALaterFormatWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		o := options(t.TempDir(), small, db)
		s := open(t, o)
		put(t, s, 1, 100)
		put(t, s, 2, 100)
		put(t, s, 3, 40)
		sealed, filled := filepath.Join(o.Directory, s.sealed[0].name()), filepath.Join(o.Directory, openName(3))
		kill(s)
		change(t, sealed, setNeeds(needs+1))
		change(t, filled, setNeeds(needs+1))
		s = open(t, o)
		stop := run(t, s)
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if st := s.Status(); db.stored() != 0 || st.Records != 240 || !strings.Contains(strings.Join(s.Faults(), " "), "install the newer release again") {
			t.Errorf("the older flod stored %d flows, and %d wait with the faults %q", db.stored(), st.Records, s.Faults())
		}
		stop()
		for _, e := range []entry{s.sealed[0], s.sealed[2]} { // the newer release can read them
			change(t, filepath.Join(o.Directory, e.name()), setNeeds(needs))
		}
		s = open(t, o)
		stop = run(t, s)
		if err := s.Drain(t.Context()); err != nil || db.stored() != 240 || len(s.Faults()) > 0 {
			t.Errorf("the newer flod stored %d flows, want 240 (%v, %q)", db.stored(), err, s.Faults())
		}
		stop()
	})
}

// One bad byte in the batch that was filled takes the flows of its frame, and not those behind it. flo says how many.
func TestDamageBeforeAStart(t *testing.T) {
	for _, c := range []struct {
		name   string
		at     int // from the start of the first frame of flows
		stored int
		fault  string
	}{
		{"flows", frameSize + 20, 800, "100 of its 900 flows are lost"},
		{"the size of a frame", 10, 800, "What was there is lost"},
		{"the head of the file", -headSize, 0, "900 of its 900 flows are lost"},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				db := newMemory()
				o := options(t.TempDir(), Limits{Bytes: 10 << 20, Records: 1_000, Wait: 3 * time.Second}, db)
				s := open(t, o)
				for i := range uint64(9) {
					put(t, s, i, 100)
				}
				kill(s)
				change(t, filepath.Join(o.Directory, openName(1)), func(b []byte) { b[headSize+c.at] ^= 1 })
				s = open(t, o)
				stop := run(t, s)
				if err := s.Drain(t.Context()); err != nil {
					t.Fatal(err)
				}
				stop()
				if got := strings.Join(s.Faults(), " "); db.stored() != c.stored || !strings.Contains(got, c.fault) {
					t.Errorf("the database has %d flows, want %d, and the faults are %q, want %q", db.stored(), c.stored, got, c.fault)
				}
			})
		})
	}
}

// settable are settings that change while flod runs.
type settable struct{ atomic.Pointer[model.Settings] }

func (s *settable) Current() *model.Settings { return s.Load() }

func withLists(numbers ...uint32) *model.Settings {
	s := new(model.Settings)
	for _, n := range numbers {
		s.Providers = append(s.Providers, model.Provider{Number: n})
	}
	return s
}

// The lists of providers are those of the arrival, also when a batch is sent after a change of the settings.
func TestListsStayWithTheirFlows(t *testing.T) {
	settings := new(settable) // none are loaded yet
	o := options(t.TempDir(), Limits{Bytes: 10 << 20, Records: 200, Wait: time.Hour})
	o.Settings = settings
	s := open(t, o)
	put(t, s, 1, 100)
	settings.Store(withLists(1301, 1302))
	put(t, s, 2, 50)
	settings.Store(withLists(1302, 1303)) // 1301 is gone, and flows on their way still have it
	put(t, s, 3, 50)
	put(t, s, 4, 200)
	kill(s)
	settings.Store(nil)
	s = open(t, o)
	defer kill(s)
	for i, e := range s.sealed {
		b, err := e.read(o.Directory, s.flush)
		if want := []uint32{1301, 1302, 1303}; err != nil || !slices.Equal(b.Lists, want) {
			t.Errorf("batch %d has the lists %v (%v), want %v", i+1, b.Lists, err, want)
		}
	}
}

// What a replay sends again was searchable all the time: it does not wait, and it says nothing about delay.
func TestAReplayIsNoDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		o := options(t.TempDir(), small, db)
		s := open(t, o)
		stop := run(t, s)
		put(t, s, 1, 100)
		put(t, s, 2, 100)
		time.Sleep(time.Second)
		synctest.Wait()
		var m model.CollectorMinute
		s.Measure(&m)
		o.Clock.(*model.TestClock).Add(2 * time.Hour)
		db.set(func() { db.slow = make(chan struct{}) })
		if err := s.Replay(t.Context(), ten); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		m = model.CollectorMinute{}
		if s.Measure(&m); m.SpoolRecords != 0 || m.OldestMs != 0 || !s.Status().Oldest.IsZero() {
			t.Errorf("at the start of a replay %d flows wait, the oldest for %d ms", m.SpoolRecords, m.OldestMs)
		}
		close(db.slow)
		if err := s.Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
		m = model.CollectorMinute{}
		if s.Measure(&m); m.SearchableMs != 0 {
			t.Errorf("after a replay flows are searchable after %d ms", m.SearchableMs)
		}
		stop()
	})
}

// numbered is a database that knows the batches of collector 1 only, and remembers for which collectors it waited.
type numbered struct {
	*memory
	began map[uint16]bool
}

func (d numbered) Begin(ctx context.Context, collector uint16) error {
	d.set(func() { d.began[collector] = true })
	return d.memory.Begin(ctx, collector)
}

func (d numbered) Has(ctx context.Context, collector uint16, batch uint64) (bool, error) {
	has, err := d.memory.Has(ctx, collector, batch)
	return has && collector == 1, err
}

func TestANewCollectorNumberIsNoLoss(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		flow := numbered{db, map[uint16]bool{}}
		o := options(t.TempDir(), small, flow)
		s := open(t, o)
		stop := run(t, s)
		put(t, s, 1, 100)
		time.Sleep(time.Second)
		db.set(func() { db.away = true })
		put(t, s, 2, 100)
		time.Sleep(time.Second)
		stop()
		db.set(func() { db.away = false; clear(flow.began) })
		o.Collector = 2
		s = open(t, o)
		stop = run(t, s)
		put(t, s, 3, 100)
		if err := s.Drain(t.Context()); err != nil || db.stored() != 300 || len(s.Faults()) > 0 {
			t.Errorf("the database has %d flows, want 300 (%v), and the faults are %q", db.stored(), err, s.Faults())
		}
		if !flow.began[1] || !flow.began[2] {
			t.Errorf("the spool waited for the inserts of %v, want those of the old number and the new one", flow.began)
		}
		stop()
	})
}

// broken is a file whose disk refuses. It counts how often it is flushed.
type broken struct {
	file
	write, sync error
	flushed     atomic.Int32
}

func (f *broken) WriteAt(b []byte, at int64) (int, error) {
	if f.write != nil {
		return 0, f.write
	}
	return f.file.WriteAt(b, at)
}

func (f *broken) Sync() error {
	f.flushed.Add(1)
	return f.sync
}

// The disk refuses flows. flo says so, names the disk and not the database, and stops saying it when flows go in again.
func TestADiskThatRefuses(t *testing.T) {
	s := open(t, options(t.TempDir(), small, newMemory()))
	defer kill(s)
	put(t, s, 1, 10)
	disk := &broken{file: s.filling.file}
	s.filling.file = disk
	for err, want := range map[error]string{syscall.EIO: "input/output error", syscall.ENOSPC: "the disk of the spool has no space left"} {
		disk.write = err
		if err := s.Put(t.Context(), madeup.Flows(2, 10, ten)); err == nil {
			t.Error("the flows were taken")
		}
		if got := strings.Join(s.Faults(), " "); !strings.Contains(got, want) || !strings.Contains(got, "New flows are given up") || strings.Contains(got, "database") {
			t.Errorf("the faults are %q, want %q", got, want)
		}
	}
	disk.write = nil
	put(t, s, 3, 10)
	if len(s.Faults()) > 0 {
		t.Errorf("after the trouble the faults are %q", s.Faults())
	}
}

// The batch that is filled is flushed each second. A disk that refuses is logged once, and not each second.
func TestAFlushEachSecond(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		db.away = true
		o := options(t.TempDir(), small, db)
		var log bytes.Buffer
		o.Log = slog.New(slog.NewTextHandler(&log, nil))
		s := open(t, o)
		put(t, s, 1, 10)
		disk := &broken{file: s.filling.file, sync: syscall.EIO}
		s.filling.file = disk
		stop := run(t, s)
		time.Sleep(2500 * time.Millisecond) // less than the time of a batch
		if n := disk.flushed.Load(); n != 2 {
			t.Errorf("in 2.5 seconds the file was flushed %d times, want 2", n)
		}
		stop()
		if n := strings.Count(log.String(), "look at dmesg"); n != 1 || len(s.Faults()) == 0 {
			t.Errorf("the log says it %d times, want once, and the faults are %q", n, s.Faults())
		}
	})
}

func TestABatchIsFlushedBeforeItGoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		s := open(t, options(t.TempDir(), small, db))
		var flushed atomic.Int32
		s.flush = func(f *os.File) error { flushed.Add(1); return f.Sync() }
		db.fail = func(batch uint64) (before, after error) {
			if n := flushed.Load(); n < int32(batch) {
				t.Errorf("batch %d goes to the database after %d flushes", batch, n)
			}
			return nil, nil
		}
		stop := run(t, s)
		for i := range uint64(3) {
			put(t, s, i, 100)
		}
		if err := s.Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
		stop()
	})
}

func TestStoredBatchesTakeAQuarter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limits := small
		limits.Bytes = 100_000
		s := open(t, options(t.TempDir(), limits, newMemory()))
		stop := run(t, s)
		for i := range uint64(12) {
			put(t, s, i, 100)
			synctest.Wait()
		}
		if used := onDisk(t, s); used > limits.Bytes/4 || used < limits.Bytes/8 {
			t.Errorf("stored batches take %d bytes of %d, want a quarter at most", used, limits.Bytes)
		}
		stop()
	})
}

func TestTwentyFaultsAtMost(t *testing.T) {
	s := open(t, options(t.TempDir(), small))
	defer kill(s)
	for i := range 50 {
		s.note(fmt.Sprintf("fault %d", i))
	}
	if got := s.Faults(); len(got) != 20 || got[0] != "fault 49" {
		t.Errorf("%d faults stay, and the first is %q", len(got), got[0])
	}
}

// The spool holds addresses and who talks to whom. The other services of flo are in the group of its files.
func TestOnlyFlodReadsTheSpool(t *testing.T) {
	old := syscall.Umask(0)
	defer syscall.Umask(old)
	synctest.Test(t, func(t *testing.T) {
		o := options(filepath.Join(t.TempDir(), "spool"), small, newMemory())
		s := open(t, o)
		stop := run(t, s)
		put(t, s, 1, 100) // makes a batch and a cursor
		synctest.Wait()
		put(t, s, 2, 10)
		if err := filepath.Walk(o.Directory, func(path string, f os.FileInfo, err error) error {
			if err == nil && f.Mode().Perm()&0o077 != 0 {
				t.Errorf("%s is %s", path, f.Mode())
			}
			return err
		}); err != nil {
			t.Error(err)
		}
		stop()
	})
}

func TestWhatACommandIsTold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		db.away = true
		o := options(t.TempDir(), small, db)
		s := open(t, o)
		stop := run(t, s)
		if err := s.PutHealth(t.Context(), model.Health{}); err != nil {
			t.Fatal(err)
		}
		short := func() context.Context {
			ctx, cancel := context.WithTimeout(t.Context(), 9*time.Second)
			t.Cleanup(cancel)
			return ctx
		}
		_, tooLong := s.Hold(t.Context(), 2*time.Hour)
		drain := s.Drain(short())
		_, hold := s.Hold(short(), time.Minute)
		o.Clock.(*model.TestClock).Add(90 * time.Minute)
		replay := s.Replay(t.Context(), ten.Add(-time.Hour))
		for want, err := range map[string]error{"60 minutes at most": tooLong, "only measures of the routers still wait": drain,
			"does not take flows now": hold, "ask for the last 1h30m0s at most": replay} {
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("the message is %v, want %q", err, want)
			}
		}
		stop()
	})
}
