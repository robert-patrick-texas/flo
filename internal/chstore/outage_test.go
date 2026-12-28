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

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/spread"
	"github.com/robert-patrick-texas/flo/internal/spread/madeup"
	"github.com/robert-patrick-texas/flo/internal/testdb"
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

// check holds every table against what was put into the spool.
func (l *load) check(t *testing.T, db *chpool.Pool) {
	const counted, outside = "flow WHERE mark = 1", "flow WHERE mark = 3 OR (mark = 1 AND (src_scope = 5 OR dst_scope = 5))"
	var sum model.Amount
	for minute, want := range l.minutes {
		sum.Add(want)
		if got := amount(t, db, "sum(flows)", fmt.Sprintf("site_pair_1m WHERE time = fromUnixTimestamp(%d)", minute)); got != want {
			t.Errorf("the minute %s adds up to %+v, want %+v", time.Unix(minute, 0).UTC(), got, want)
		}
	}
	for _, c := range []struct {
		flows, from string
		want        model.Amount
	}{
		{"count()", "flow", l.flows}, {"count()", counted, sum},
		{"sum(flows)", "site_pair_1h", sum}, {"sum(flows)", "range_pair_5m", sum}, {"sum(flows)", "range_pair_1h", sum},
		{"sum(flows)", "outside_5m", amount(t, db, "count()", outside)}, {"sum(flows)", "outside_1h", amount(t, db, "count()", outside)},
		{"sum(flows)", "interface_1m", double(amount(t, db, "count()", "flow WHERE mark != 4"))}, {"sum(flows)", "interface_1h", double(amount(t, db, "count()", "flow WHERE mark != 4"))},
		{"sum(flows)", "host_5m WHERE direction = 2", amount(t, db, "count()", counted+" AND src_scope <= 3")},
		{"sum(flows)", "host_5m WHERE direction = 1", amount(t, db, "count()", counted+" AND dst_scope <= 3")},
	} {
		if got := amount(t, db, c.flows, c.from); got != c.want {
			t.Errorf("%s adds up to %+v, want %+v", c.from, got, c.want)
		}
	}
	if n := count(t, db, "SELECT count() AS n FROM coverage_1m FINAL"); n != uint64(l.health*10) {
		t.Errorf("the coverage has %d rows, want 10 for each of %d minutes", n, l.health)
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
	o := Options{Name: "main", Keep: keepAll, Clock: model.SystemClock{},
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
	l.check(t, db)
	if err := execute(t, db, "DROP DATABASE flo_test_outage_"+strings.TrimPrefix(o.Database, "flo_test_outage_")+" SYNC"); err != nil {
		t.Error(err)
	}
}

// A part of a summary is damaged on the disk, and ClickHouse puts it away at its next start. The spool sends its batch again, and flo names
// the part: it can have had older rows.
func TestADamagedPart(t *testing.T) {
	container := os.Getenv("FLO_TEST_CONTAINER")
	if container == "" {
		t.Skip("FLO_TEST_CONTAINER names no container of ClickHouse whose files the test may change")
	}
	db, o := database(t)
	dir, store := t.TempDir(), newStore(t, o)
	s, err := spool.Open(t.Context(), spoolOptions(dir, store))
	if err != nil {
		t.Fatal(err)
	}
	stop := runSpool(t, s)
	put := func(seed uint64) {
		t.Helper()
		if err := s.Put(t.Context(), madeup.Flows(seed, 500, midnight)); err != nil {
			t.Fatal(err)
		}
		if err := s.Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if err := execute(t, db, "SYSTEM STOP MERGES site_pair_1h"); err != nil {
		t.Fatal(err)
	}
	for seed := range uint64(3) {
		put(seed)
	}
	stop()
	if disk, err := store.Tidy(t.Context()); err != nil || strings.Contains(strings.Join(disk.Notes, " "), "could not read") {
		t.Fatalf("before the damage: %q, %v", disk.Notes, err)
	}
	part := testdb.Text(t, db, "SELECT argMax(path, max_block_number) AS n FROM system.parts WHERE database = currentDatabase() AND active AND table = 'site_pair_1h'")
	docker(t, "exec", container, "find", part, "-name", "*.bin", "-exec", "truncate", "-s", "10", "{}", ";")
	for _, word := range []string{"DETACH", "ATTACH"} {
		if err := execute(t, db, word+" TABLE site_pair_1h"); err != nil {
			t.Fatal(err)
		}
	}
	if s, err = spool.Open(t.Context(), spoolOptions(dir, store)); err != nil {
		t.Fatal(err)
	}
	stop = runSpool(t, s)
	put(77)
	stop()
	if faults := strings.Join(s.Faults(), " "); !strings.Contains(faults, "lost 1 batch ") || !strings.Contains(faults, "a part of the table site_pair_1h") {
		t.Errorf("the faults are %q", faults)
	}
	checkSummaries(t, db)
}

// BenchmarkDelivery stores 5 million flows that wait in the spool: what a database can take after an outage. Run it with
// -benchtime 1x.
func BenchmarkDelivery(b *testing.B) {
	db, o := database(b)
	const batches, size = 20, 250_000
	for i := range b.N {
		b.StopTimer()
		so := spoolOptions(b.TempDir(), newStore(b, o))
		so.Limits = func() spool.Limits { return spool.Limits{Bytes: 100 << 30, Records: size, Wait: time.Second} }
		s, err := spool.Open(b.Context(), so)
		if err != nil {
			b.Fatal(err)
		}
		for n := range batches * 5 {
			if err := s.Put(b.Context(), madeup.Flows(uint64(i*1_000+n), size/5, midnight.Add(time.Duration(n)*time.Second))); err != nil {
				b.Fatal(err)
			}
		}
		b.StartTimer()
		stop := runSpool(b, s)
		if err := s.Drain(b.Context()); err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		stop()
	}
	b.ReportMetric(float64(b.N*batches*size)/b.Elapsed().Seconds(), "flows/s")
	if n := count(b, db, "SELECT count() AS n FROM flow"); n != uint64(b.N*batches*size) {
		b.Errorf("the database has %d flows, want %d", n, b.N*batches*size)
	}
}
