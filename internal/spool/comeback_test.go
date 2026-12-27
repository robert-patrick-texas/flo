package spool

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spread/madeup"
)

// away is a folder in which batches wait since ten. Another folder was in use an hour later.
func away(t *testing.T, db *memory, stored, waiting int) (o Options, later time.Time) {
	t.Helper()
	o = options(t.TempDir(), small, db)
	s := open(t, o)
	stop := run(t, s)
	for i := range stored {
		put(t, s, uint64(i), 100)
	}
	if err := s.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	stop()
	s = open(t, o)
	for i := range waiting {
		put(t, s, uint64(100+i), 100)
	}
	kill(s)
	return o, ten.Add(time.Hour)
}

// fill stores batches through a folder.
func fill(t *testing.T, o Options, at time.Time, batches int) {
	t.Helper()
	s := open(t, o)
	stop := run(t, s)
	for i := range batches {
		if err := s.Put(t.Context(), madeup.Flows(uint64(200+i), 100, at)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	stop()
}

// The disk of the spool was not there at a start, so flod used another folder. When it is back, the flows that wait in it
// are stored, though the database has later batches.
func TestAFolderThatComesBack(t *testing.T) {
	for _, c := range []struct {
		name    string
		new     bool // the database was away at the start with the new folder: its numbers begin at the time
		batches int
		lost    int
	}{{"same numbers", false, 5, 0}, {"one batch", false, 1, 0}, {"numbers from the time", true, 5, 100}} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				db := newMemory()
				o, later := away(t, db, 3, 4)
				other := options(t.TempDir(), small, db)
				if c.new {
					db.away = true
					kill(open(t, other))
					if err := os.WriteFile(cursorPath(other.Directory, "main"), []byte("1798279200000\n"), 0o600); err != nil {
						t.Fatal(err)
					}
					db.away = false
				}
				fill(t, other, later, c.batches)
				s := open(t, o)
				stop := run(t, s)
				put(t, s, 300, 50)
				if err := s.Drain(t.Context()); err != nil {
					t.Fatal(err)
				}
				stop()
				faults := strings.Join(s.Faults(), " ")
				if want := 750 + 100*c.batches - c.lost; db.stored() != want || strings.Contains(faults, "100 flows that waited in this one") != (c.lost > 0) {
					t.Errorf("the database has %d flows, want %d, and the faults are %q", db.stored(), want, faults)
				}
				before := db.stored()
				fill(t, o, later.Add(time.Hour), 1) // and the folder goes on as before
				if db.stored() != before+100 {
					t.Errorf("after another start the database has %d flows, want %d", db.stored(), before+100)
				}
			})
		})
	}
}

// An older copy of the folder has batches that were stored since. They are not stored again under new numbers.
func TestAnOlderCopyOfTheFolder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		o, later := away(t, db, 3, 4)
		older := o
		older.Directory = filepath.Join(t.TempDir(), "copy")
		if err := os.CopyFS(older.Directory, os.DirFS(o.Directory)); err != nil {
			t.Fatal(err)
		}
		fill(t, o, later, 5)
		fill(t, older, later.Add(time.Hour), 1)
		if got := db.stored(); got != 1_300 {
			t.Errorf("the database has %d flows, want 1300", got)
		}
	})
}

// With a new folder the database is up to date from the first moment: flo spool status says so.
func TestANewFolderIsNotBehind(t *testing.T) {
	db := newMemory()
	db.flows[8] = 100
	s := open(t, options(t.TempDir(), small, db))
	defer kill(s)
	if st := s.Status(); st.Batch != 8 || st.Databases[0].Stored != 8 {
		t.Errorf("batch %d of %d is stored, want 8 of 8", st.Databases[0].Stored, st.Batch)
	}
}

// A file that cannot be read stops no start: flod takes new flows, says what is wrong, and the flows of the file wait.
func TestAStartWithFilesThatCannotBeRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		o := options(t.TempDir(), small, db)
		s := open(t, o)
		stop := run(t, s)
		put(t, s, 1, 100)
		time.Sleep(time.Second)
		stop()
		s = open(t, o)
		put(t, s, 2, 60)
		kill(s)
		filled := filepath.Join(o.Directory, openName(2))
		for _, path := range []string{filled, cursorPath(o.Directory, "main")} {
			if err := os.Chmod(path, 0); err != nil {
				t.Fatal(err)
			}
		}
		snapshot := filepath.Join(o.Directory, ".snapshot", "a")
		if err := os.MkdirAll(snapshot, 0o700); err != nil {
			t.Fatal(err)
		}
		s = open(t, o)
		stop = run(t, s)
		put(t, s, 3, 100)
		if err := s.PutHealth(t.Context(), model.Health{}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Second)
		synctest.Wait()
		faults := strings.Join(s.Faults(), " ")
		if db.stored() != 100 || !strings.Contains(faults, "let the user of flod read this file") || !strings.Contains(faults, "cannot read what is stored") {
			t.Errorf("%d flows are stored, want 100, and the faults are %q", db.stored(), faults)
		}
		for _, e := range s.sealed {
			if err := os.Chmod(filepath.Join(o.Directory, e.name()), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
		stop()
		if faults := strings.Join(s.Faults(), " "); db.stored() != 260 || strings.Contains(faults, "lost") {
			t.Errorf("then %d flows are stored, want 260, and the faults are %q", db.stored(), faults)
		}
		if _, err := os.Stat(snapshot); err != nil {
			t.Error(err)
		}
	})
}
