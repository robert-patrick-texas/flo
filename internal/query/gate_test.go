package query

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robert-patrick-texas/flo/internal/config"
)

// TestGate lets 3 run at once and 2 of one account. The others wait in line, and those of another account pass them.
func TestGate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var g gate
		enter := func(key string) (func(), chan func()) {
			got := make(chan func(), 1)
			go func() {
				if leave, err := g.enter(t.Context(), key, 3, 2); err == nil {
					got <- leave
				}
			}()
			synctest.Wait()
			select {
			case leave := <-got:
				return leave, nil
			default:
				return nil, got
			}
		}
		a1, _ := enter("a")
		a2, _ := enter("a")
		a3, line := enter("a")
		if a1 == nil || a2 == nil || a3 != nil {
			t.Fatal("a third question of one account runs, or a first one waits")
		}
		b1, _ := enter("b")
		if b1 == nil {
			t.Fatal("another account waits behind the first one")
		}
		c1, waits := enter("c")
		if c1 != nil {
			t.Fatal("a fourth question runs")
		}
		b1()
		synctest.Wait()
		select {
		case leave := <-waits:
			leave()
		default:
			t.Fatal("the place that b left is not given on")
		}
		a1()
		synctest.Wait()
		(<-line)()
		a2()
		if g.all != 0 || len(g.running) != 0 || len(g.line) != 0 {
			t.Errorf("%d run, %v, %d wait", g.all, g.running, len(g.line))
		}
	})
}

// TestLimitsFrom reads the defaults of the options.
func TestLimitsFrom(t *testing.T) {
	c, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if l := LimitsFrom(c); l.Timeout != 20*time.Second || l.Memory != 4<<30 || l.ReadRecords != 5e9 || l.AtOnce != 16 || l.PerAccount != 6 || l.ExportRows != 1e7 || l.ExportSize != 2<<30 {
		t.Errorf("%+v", l)
	}
}

// TestTheLineHasAnEnd refuses the question after 50 of one account, and gives up waiting with the context.
func TestTheLineHasAnEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var g gate
		leave, err := g.enter(t.Context(), "a", 1, 1)
		if err != nil {
			t.Fatal(err)
		}
		ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
		defer stop()
		ends := make(chan error, maxWaiting)
		for range maxWaiting {
			go func() {
				_, err := g.enter(ctx, "a", 1, 1)
				ends <- err
			}()
		}
		synctest.Wait()
		if _, err := g.enter(ctx, "a", 1, 1); problem(err).Status != 429 {
			t.Errorf("one more gives %v", err)
		}
		gone, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := g.enter(gone, "b", 1, 1); !errors.Is(err, context.Canceled) {
			t.Errorf("a person who left gets %v", err)
		}
		time.Sleep(21 * time.Second) // of the fake clock
		for range maxWaiting {
			if err := <-ends; problem(err).Status != 503 {
				t.Errorf("after the time limit: %v", err)
			}
		}
		if len(g.line) != 0 {
			t.Errorf("%d still wait", len(g.line))
		}
		leave()
	})
}
