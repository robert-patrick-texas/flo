package chstore

import (
	crand "crypto/rand"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/spread"
	"github.com/robert-patrick-texas/flo/internal/spread/madeup"
)

// load puts flows and measures into a spool at a steady rate, and remembers what the database must hold in the end.
type load struct {
	flows   model.Amount
	minutes map[int64]model.Amount // of the counted ones
	health  int
}

func (l *load) run(t *testing.T, s *spool.Spool, rate int, end <-chan struct{}) {
	const step = 100 * time.Millisecond
	l.minutes = map[int64]model.Amount{}
	ticker := time.NewTicker(step)
	defer ticker.Stop()
	for i := uint64(1); ; i++ {
		select {
		case <-end:
			return
		case <-ticker.C:
		}
		flows := madeup.Flows(i, rate/int(time.Second/step), time.Now().Add(-3*time.Second))
		for j := range flows {
			f := &flows[j]
			l.flows.Add(model.Amount{Bytes: f.Bytes, Packets: f.Packets, Flows: 1})
			if from, to := f.Span(); f.Mark == model.Counted {
				spread.Over(from, to, model.Amount{Bytes: f.Bytes, Packets: f.Packets, Flows: 1}, spread.Minute, func(at int64, part model.Amount) {
					sum := l.minutes[at/1000]
					sum.Add(part)
					l.minutes[at/1000] = sum
				})
			}
		}
		if err := s.Put(t.Context(), flows); err != nil {
			t.Errorf("flows are lost: %v", err)
			return
		}
		if i%600 == 1 { // a minute
			h := health(l.health)
			s.Measure(&h.Collector)
			t.Logf("minute %d: %d flows wait in %d MB, the oldest for %d ms. A batch takes %d ms, and a flow is searchable after %d ms", l.health,
				h.Collector.SpoolRecords, h.Collector.SpoolBytes>>20, h.Collector.OldestMs, h.Collector.WriteMs, h.Collector.SearchableMs)
			if err := s.PutHealth(t.Context(), h); err != nil {
				t.Error(err)
			}
			l.health++
		}
	}
}

func docker(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		t.Fatalf("docker %v: %v: %s", args, err, out)
	}
}

// PT-05 with a real server. FLO_TEST_CONTAINER names the ClickHouse container of tools/ch-test.sh, such as flo-store-ch.
// It is killed 20 times at random moments, and then stopped for FLO_TEST_OUTAGE (10m), all under load. Nothing else may use it.
func TestAServerThatIsKilledAndStopped(t *testing.T) {
	container := os.Getenv("FLO_TEST_CONTAINER")
	if container == "" {
		t.Skip("set FLO_TEST_CONTAINER to a ClickHouse container that this test may kill")
	}
	outage, err := time.ParseDuration(os.Getenv("FLO_TEST_OUTAGE"))
	if err != nil {
		outage = 10 * time.Minute
	}
	// Not package testdb: its time to clean up is over after a minute, and its connections do not outlive the server.
	o := Options{Name: "main", Settings: providers(), Keep: keepAll, Clock: model.SystemClock{},
		Options: chdb.Options{Address: os.Getenv("FLO_TEST_CLICKHOUSE"), Database: "flo_test_outage_" + strings.ToLower(crand.Text()[:8]), User: "default"}}
	so := spoolOptions(t.TempDir(), newStore(t, o))
	so.Clock = model.SystemClock{}
	so.Limits = func() spool.Limits { return spool.Limits{Bytes: 100 << 30, Records: 250_000, Wait: time.Second} }
	s, err := spool.Open(t.Context(), so)
	if err != nil {
		t.Fatal(err)
	}
	stop := runSpool(t, s)
	var l load
	end := make(chan struct{})
	var all sync.WaitGroup
	all.Go(func() { l.run(t, s, 100_000, end) })
	for range 20 {
		time.Sleep(time.Duration(rand.IntN(4_000)) * time.Millisecond) // a random moment is the point here
		docker(t, "kill", container)
		docker(t, "start", container)
	}
	docker(t, "stop", container)
	time.Sleep(outage)
	docker(t, "start", container)
	time.Sleep(10 * time.Second)
	close(end)
	all.Wait()
	began := time.Now()
	if err := s.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d flows in all. The rest was stored in %s", l.flows.Flows, time.Since(began).Round(time.Second))
	stop()
	db, err := chdb.Open(t.Context(), o.Options)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	got := model.Amount{Bytes: count(t, db, "SELECT sum(bytes) AS n FROM flow"), Packets: count(t, db, "SELECT sum(packets) AS n FROM flow"), Flows: count(t, db, "SELECT count() AS n FROM flow")}
	if got != l.flows {
		t.Errorf("the records add up to %+v, want %+v", got, l.flows)
	}
	var counted model.Amount
	for minute, want := range l.minutes {
		counted.Add(want)
		where := fmt.Sprintf(" AS n FROM site_pair_1m WHERE time = fromUnixTimestamp(%d)", minute)
		got := model.Amount{Bytes: count(t, db, "SELECT sum(bytes)"+where), Packets: count(t, db, "SELECT sum(packets)"+where), Flows: count(t, db, "SELECT sum(flows)"+where)}
		if got != want {
			t.Errorf("the minute %s adds up to %+v, want %+v", time.Unix(minute, 0).UTC(), got, want)
		}
	}
	for _, table := range []string{"site_pair_1h", "range_pair_5m", "range_pair_1h"} {
		got := model.Amount{Bytes: count(t, db, "SELECT sum(bytes) AS n FROM "+table), Packets: count(t, db, "SELECT sum(packets) AS n FROM "+table), Flows: count(t, db, "SELECT sum(flows) AS n FROM "+table)}
		if got != counted {
			t.Errorf("%s adds up to %+v, want %+v", table, got, counted)
		}
	}
	for table, where := range map[string]string{"interface_1m": "mark != 4", "interface_1h": "mark != 4"} {
		if got, want := count(t, db, "SELECT sum(bytes) AS n FROM "+table), 2*count(t, db, "SELECT sum(bytes) AS n FROM flow WHERE "+where); got != want {
			t.Errorf("%s has %d bytes, want %d", table, got, want)
		}
	}
	outside := "SELECT sum(bytes) AS n FROM flow WHERE mark = 3 OR (mark = 1 AND (src_scope = 5 OR dst_scope = 5))"
	for _, table := range []string{"outside_5m", "outside_1h"} {
		if got, want := count(t, db, "SELECT sum(bytes) AS n FROM "+table), count(t, db, outside); got != want {
			t.Errorf("%s has %d bytes, want %d", table, got, want)
		}
	}
	if n := count(t, db, "SELECT count() AS n FROM coverage_1m FINAL"); n != uint64(l.health*10) {
		t.Errorf("the coverage has %d rows, want 10 for each of %d minutes", n, l.health)
	}
	if err := execute(t, db, "DROP DATABASE flo_test_outage_"+strings.TrimPrefix(o.Database, "flo_test_outage_")+" SYNC"); err != nil {
		t.Error(err)
	}
}
