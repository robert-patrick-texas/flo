package spool

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// The database hangs. Each try has another local port in its error, and the log says it once.
func TestAnOutageIsLoggedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db, port := newMemory(), 40_000
		db.fail = func(uint64) (before, after error) {
			port++
			return fmt.Errorf("read tcp 127.0.0.1:%d->127.0.0.1:9000: i/o timeout", port), nil
		}
		o := options(t.TempDir(), small, db)
		var log bytes.Buffer
		o.Log = slog.New(slog.NewTextHandler(&log, nil))
		s := open(t, o)
		stop := run(t, s)
		put(t, s, 1, 100)
		time.Sleep(time.Minute)
		stop()
		if n := strings.Count(log.String(), "flows wait in the spool"); n != 1 || port < 40_005 {
			t.Errorf("after %d tries the log says it %d times, want once", port-40_000, n)
		}
	})
}

// stuck is a database whose clean-up never ends by itself.
type stuck struct{ *memory }

func (stuck) Tidy(ctx context.Context) (Disk, error) {
	<-ctx.Done()
	return Disk{}, ctx.Err()
}

func TestACleanUpThatHangsLeavesTimeForTheFlows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		s := open(t, options(t.TempDir(), small, stuck{db}))
		stop := run(t, s)
		for i := range uint64(10) {
			put(t, s, i, 100)
			time.Sleep(time.Minute)
		}
		if faults := strings.Join(s.Faults(), " "); db.stored() != 1_000 || !strings.Contains(faults, "the clean-up of the flow database main is not complete") {
			t.Errorf("%d flows are stored, want 1000, and the faults are %q", db.stored(), faults)
		}
		stop()
	})
}

// A restart of the database can fail one clean-up. The fault stays while clean-ups fail, and goes with the next one that works.
func TestACleanUpThatWorksAgainIsNoFault(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := newMemory()
		o := options(t.TempDir(), small, db)
		var log bytes.Buffer
		o.Log = slog.New(slog.NewTextHandler(&log, nil))
		s := open(t, o)
		stop := run(t, s)
		for i, c := range []struct {
			err    error
			faults int
		}{{nil, 0}, {errAway, 1}, {errAway, 1}, {nil, 0}, {errAway, 1}} {
			db.set(func() { db.untidy = c.err })
			put(t, s, uint64(i), 100)
			time.Sleep(time.Minute)
			if faults := s.Faults(); len(faults) != c.faults {
				t.Errorf("after minute %d the faults are %q, want %d", i+1, faults, c.faults)
			}
		}
		stop()
		if n := strings.Count(log.String(), "is not complete"); n != 2 {
			t.Errorf("the log says it %d times, want once each time that it begins", n)
		}
	})
}
