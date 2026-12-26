package spool

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// A place on the disk that cannot be read is damage: the flows behind it do not wait for good. Here a folder has the name of the
// batch: it opens, and gives an error when it is read. A file that flod may not open waits, and the fault says what to do.
func TestABatchThatCannotBeRead(t *testing.T) {
	for _, c := range []struct {
		name   string
		spoil  func(path string) error
		stored int
		fault  string
	}{
		{"a bad place", func(path string) error { return errors.Join(os.Remove(path), os.Mkdir(path, 0o700)) }, 400, "100 of its 100 flows are lost"},
		{"no right to read", func(path string) error { return os.Chmod(path, 0) }, 100, "permission denied: let the user of flod read this file, or move it away"},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				db := newMemory()
				o := options(t.TempDir(), small, db)
				s := open(t, o)
				for i := range uint64(5) {
					put(t, s, i+1, 100)
				}
				if err := c.spoil(filepath.Join(o.Directory, s.sealed[1].name())); err != nil {
					t.Fatal(err)
				}
				stop := run(t, s)
				time.Sleep(time.Minute)
				synctest.Wait()
				if got := strings.Join(s.Faults(), " "); db.stored() != c.stored || !strings.Contains(got, c.fault) {
					t.Errorf("%d flows are stored, want %d, and the faults are %q", db.stored(), c.stored, got)
				}
				stop()
			})
		})
	}
}

// Flows that a damaged file took are missing in the coverage of their minutes, also when the measures come much later, and
// after another start.
func TestLostFlowsLowerTheCoverage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		o := options(t.TempDir(), small, db)
		clock := o.Clock.(*model.TestClock)
		s := open(t, o)
		health := func(minutes ...int) {
			t.Helper()
			var h model.Health
			for _, m := range minutes {
				at := ten.Unix() + int64(m)*60
				h.Coverage = append(h.Coverage, model.CoverageMinute{Time: at, Site: 101, Direction: model.Out, Expected: 1, Reporting: 1, Share: 1})
				h.Routers = append(h.Routers, model.RouterMinute{Time: at, Router: 301, Reporting: true, Records: 100})
			}
			if err := s.PutHealth(t.Context(), h); err != nil {
				t.Fatal(err)
			}
		}
		put(t, s, 1, 60)
		put(t, s, 2, 40)
		clock.Set(ten.Add(time.Minute)) // the damaged batch ends here
		put(t, s, 3, 100)
		clock.Set(ten.Add(5 * time.Minute))
		health(0, 1, 2)
		change(t, filepath.Join(o.Directory, s.sealed[0].name()), func(b []byte) { b[len(b)-5] ^= 1 })
		check := func(what string, want ...float32) {
			t.Helper()
			stop := run(t, s)
			if err := s.Drain(t.Context()); err != nil {
				t.Fatal(err)
			}
			stop()
			got := db.measures[len(db.measures)-1]
			for i, share := range want {
				r := model.RouterCoverage(got.Routers[i : i+1])
				if got.Coverage[i].Share != share || math.Abs(r-float64(share)) > 0.001 {
					t.Errorf("%s, minute %d: the share of the site is %v and that of the router %v, want %v", what, i, got.Coverage[i].Share, r, share)
				}
			}
		}
		check("at once", 0.6, 0.6, 1)
		s = open(t, o)
		clock.Set(ten.Add(3 * time.Hour))
		health(0, 1, 2)
		check("after a start", 0.6, 0.6, 1)
	})
}
