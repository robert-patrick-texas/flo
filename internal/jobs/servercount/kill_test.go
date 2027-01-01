package servercount

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/tunnels"
)

// The work is stopped before each statement that writes, one after the other, and a new flo-worker goes on. In the first round only the count of new
// batches runs then, and in the second one a day is made again first. No batch counts twice, and none is missing. The statements are shared out over
// some databases: each one takes a while.
func TestAStopBeforeEachStatement(t *testing.T) {
	t.Parallel()
	const shares = 4
	for _, first := range []string{"new batches", "a day again"} {
		for share := 1; share <= shares; share++ {
			t.Run(fmt.Sprintf("%s, from statement %d on", first, share), func(t *testing.T) {
				t.Parallel()
				w := newWorld(t)
				w.fill(1, 1, 200)
				w.tick()
				w.count()
				for nth := share; w.stopBefore(nth, first); nth += shares {
					if nth > 400 {
						t.Fatal("the work never comes to its end")
					}
				}
			})
		}
	}
}

// stopBefore stops the work before a statement, and lets a new flo-worker end it. false: there are not so many statements.
func (w *world) stopBefore(nth int, first string) bool {
	t := w.t
	t.Helper()
	correct := func(ctx context.Context) error {
		return w.c.Again(ctx, newYear.Add(-3*time.Hour), newYear.Add(time.Hour))
	}
	// Of the hours that are made again, and of one after them in the same month.
	next := uint64(len(w.flows[1]) + 1)
	w.put(1, next, append(several(300+next, 400, newYear.Add(time.Second)), several(900+next, 100, newYear.Add(100*time.Minute))...))
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	o := w.options()
	var steps atomic.Int64 // the two tables are written side by side
	o.step = func(string) {
		if steps.Add(1) == int64(nth) {
			stop()
		}
	}
	w.c = New(o)
	err := w.c.Tick(ctx)
	if err == nil {
		err = correct(ctx)
	}
	stopped := ctx.Err() != nil
	if err != nil && !stopped { // a stop while the tables beside go is no error: the work is done, and the next one removes them
		t.Fatalf("%s: statement %d: %v", first, nth, err)
	}
	w.restart()
	if first == "a day again" {
		must(t, correct(t.Context()))
	}
	w.tick()
	w.right(fmt.Sprintf("%s after a stop before statement %d", first, nth), w.plain(w.servers.table, nil))
	if !stopped && nth < 50 {
		t.Errorf("%d statements: the test proves little", nth)
	}
	return stopped
}

// TestWorkerProcess is not a test. TestKills starts this program again with it: it counts new batches and all days, again and again, until it is
// killed.
func TestWorkerProcess(t *testing.T) {
	t.Parallel()
	where := os.Getenv("FLO_TEST_WORKER")
	if where == "" {
		t.Skip("only TestKills starts this")
	}
	pg, err := pgxpool.New(t.Context(), where)
	must(t, err)
	db, err := chdb.Open(t.Context(), chdb.Options{Address: os.Getenv("FLO_TEST_CLICKHOUSE"), Database: os.Getenv("FLO_TEST_DATABASE"), User: "default"})
	must(t, err)
	clock := new(model.TestClock)
	clock.Set(newYear.Add(time.Hour))
	c := New(Options{Flows: func(context.Context) (*chpool.Pool, error) { return db, nil }, DB: pg, Servers: &settings{table: network(t)}, Keep: keep,
		Tunnels:   func(context.Context) (*tunnels.Table, error) { return gateways(t), nil },
		Collector: &collector{away: true}, Clock: clock}) // so the newest batch does not count: it may be there in part
	go func() {
		for t.Context().Err() == nil {
			if err := c.Tick(t.Context()); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	for n := 0; t.Context().Err() == nil; n++ {
		if _, err := c.stored(t.Context(), c.kinds[n%3], func(float64) {}); err != nil {
			t.Error(err)
			return
		}
	}
}

// kills is how often the tests of this file kill something at a random moment.
func kills() int {
	if n, err := strconv.Atoi(os.Getenv("FLO_TEST_KILLS")); err == nil {
		return n
	}
	return 20
}

// flo-worker is killed with SIGKILL at random moments while flod stores one batch after the other.
func TestKills(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	next := w.fill(1, 1, 400)
	w.tick()
	w.count()
	for range kills() {
		c := exec.Command(os.Args[0], "-test.run=^TestWorkerProcess$")
		c.Env = append(os.Environ(), "FLO_TEST_WORKER="+w.pg.Config().ConnString()+" dbname="+w.pg.Config().ConnConfig.Database, "FLO_TEST_DATABASE="+w.reach.Database)
		must(t, c.Start())
		ended := make(chan struct{})
		time.AfterFunc(time.Duration(300+rand.IntN(1500))*time.Millisecond, func() { close(ended) }) // a random moment is the point here
		for going := true; going; {
			w.put(1, next, several(500+next, 300, newYear.Add(time.Second)))
			next++
			select {
			case <-ended:
				going = false
			default:
			}
		}
		if err := c.Process.Kill(); err != nil {
			t.Fatalf("the worker ended by itself: %v", err)
		}
		if err := c.Wait(); err == nil || c.ProcessState.Exited() {
			t.Fatalf("the worker ended by itself: %v", c.ProcessState)
		}
		w.restart()
		w.tick()
		w.right(fmt.Sprintf("after a kill, up to batch %d", next-1), w.plain(w.servers.table, nil))
	}
	t.Logf("%d kills, %d batches", kills(), next-1)
}

// ClickHouse is killed at random moments, half of them while new batches are counted and half while days are. FLO_TEST_CONTAINER names the
// container, as in package chstore. Nothing else may use it.
func TestAServerThatIsKilledWhileFloCounts(t *testing.T) {
	container := os.Getenv("FLO_TEST_CONTAINER")
	if container == "" {
		t.Skip("set FLO_TEST_CONTAINER to a ClickHouse container that this test may kill")
	}
	docker := func(args ...string) {
		if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
			t.Errorf("docker %v: %v: %s", args, err, out)
		}
	}
	w := newWorld(t)
	t.Cleanup(w.forget(w.db))
	next := w.fill(1, 1, 600)
	w.tick()
	w.count()
	hits := 0
	for n := range kills() {
		w.put(1, next, several(700+next, 2000, newYear.Add(time.Second)))
		next++
		gone := make(chan struct{})
		time.AfterFunc(time.Duration(rand.IntN(120))*time.Millisecond, func() { docker("kill", container); close(gone) })
		err := error(nil)
		for err == nil {
			if n%2 == 0 {
				err = w.c.Tick(t.Context())
			} else {
				err = w.c.Again(t.Context(), newYear.Add(-3*time.Hour), newYear.Add(time.Hour))
			}
		}
		<-gone
		hits++
		docker("start", container)
		w.reopen()
		must(t, w.store.Begin(t.Context(), 1)) // flod connects again
		w.restart()
		if n%2 == 1 { // the correction begins again
			must(t, w.c.Again(t.Context(), newYear.Add(-3*time.Hour), newYear.Add(time.Hour)))
		}
		w.tick()
		w.right(fmt.Sprintf("after kill %d", n+1), w.plain(w.servers.table, nil))
	}
	t.Logf("%d kills, %d batches", hits, next-1)
}

// forget uses up the connections of a pool that a kill has ended: package testdb removes the database with it.
func (w *world) forget(p *chpool.Pool) func() {
	return func() {
		for range 20 {
			if _, err := chdb.Number(context.WithoutCancel(w.t.Context()), p, "SELECT toUInt64(1) AS n"); err == nil {
				return
			}
		}
	}
}

// reopen waits until the flow database is back.
func (w *world) reopen() {
	w.t.Helper()
	for end := time.Now().Add(time.Minute); ; time.Sleep(100 * time.Millisecond) {
		p, err := chdb.Open(w.t.Context(), w.reach)
		if err == nil {
			if _, err = chdb.Number(w.t.Context(), p, "SELECT toUInt64(1) AS n"); err == nil {
				w.t.Cleanup(p.Close)
				w.db = p
				return
			}
			p.Close()
		}
		if time.Now().After(end) {
			w.t.Fatal(err)
		}
	}
}
