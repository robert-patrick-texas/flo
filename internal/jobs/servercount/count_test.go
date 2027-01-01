package servercount

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/servers"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// fill stores batches from a while before the end of the year to a while after it.
func (w *world) fill(collector uint16, first uint64, seed uint64) (next uint64) {
	w.t.Helper()
	for i, at := range []time.Duration{-26 * time.Hour, -24*time.Hour + time.Second, -2 * time.Hour, -time.Minute, time.Second, 20 * time.Minute} {
		w.put(collector, first+uint64(i), several(seed+uint64(i), 3000, newYear.Add(at)))
	}
	return first + 6
}

// The whole way: the first start after an update, the count of the stored days, new batches, one that comes a day late, a second collector, and a
// change of the servers. Each time every row is that of a plain count.
func TestServersAreAPlainCountOfTheRecords(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.tick()
	if len(w.states()) != 0 || w.jobs() != 0 {
		t.Error("an empty database has a state, or a job")
	}
	next := w.fill(1, 1, 10)
	w.tick()
	if s := w.states()[1]; s.Batch != next-1 || s.Until != 0 || w.jobs() != 1 {
		t.Fatalf("the first start: %+v with %d jobs, want batch %d, nothing counted yet, and a job", s, w.jobs(), next-1)
	}
	w.right("before the first count", rows{"server_5m": {}, "server_1h": {}})
	w.count()
	want := w.plain(w.servers.table, nil)
	if len(want["server_5m"]) < 1000 {
		t.Fatalf("only %d rows: the test proves little", len(want["server_5m"]))
	}
	w.right("the first count", want)
	if s := w.states()[1]; int64(s.Until) != w.clock.Now().Unix() || s.Rule != w.servers.table.Mark() || w.jobs() != 0 {
		t.Errorf("after the first count: %+v", s)
	}
	if first := newYear.AddDate(0, 0, -2); len(w.servers.since) != 1 || !w.servers.since[0].Equal(first) {
		t.Errorf("the servers are counted since %v, want %s", w.servers.since, first)
	}

	w.put(1, next, several(20, 3000, newYear.Add(50*time.Minute)))
	w.put(1, next+1, several(21, 3000, newYear.Add(-25*time.Hour))) // a day late
	w.put(1, next+2, nil)                                           // only measures of the routers
	w.put(1, next+3, several(22, 3000, newYear.Add(50*time.Minute)))
	w.tick()
	w.right("new batches", w.plain(w.servers.table, nil))
	w.tick()
	w.right("no new batch", w.plain(w.servers.table, nil))

	w.second()
	w.others()
}

// second is a collector that comes later, and that nobody can ask.
func (w *world) second() {
	t := w.t
	t.Helper()
	w.fill(2, 1000, 30)
	w.tick()
	if w.jobs() != 1 {
		t.Error("a second collector makes no job")
	}
	w.put(2, 2000, several(40, 3000, newYear.Add(55*time.Minute)))
	w.put(2, 2001, several(41, 10, newYear.Add(55*time.Minute))) // the newest of a collector that nobody can ask: it may be there in part
	w.tick()
	w.count()
	last := w.flows[2][2001]
	delete(w.flows[2], 2001)
	w.right("a second collector", w.plain(w.servers.table, nil))
	w.flows[2][2001] = last
	w.put(2, 2002, several(42, 10, newYear.Add(55*time.Minute)))
	w.tick()
	delete(w.flows[2], 2002)
	w.right("its next batch", w.plain(w.servers.table, nil))
}

// others is a change of the servers, and then none is left.
func (w *world) others() {
	t := w.t
	t.Helper()
	w.servers.table = network(t, servers.Entry{Server: 110, Range: netip.MustParsePrefix("198.18.1.0/26"), Own: true}, servers.Entry{Server: payroll, Range: netip.MustParsePrefix("198.18.2.3/32"), Own: true})
	w.tick()
	if w.jobs() != 1 {
		t.Error("other servers make no job")
	}
	w.count()
	w.right("other servers", w.plain(w.servers.table, nil))
	w.tick()
	if w.jobs() != 0 {
		t.Error("the days are counted, and there is a job")
	}
	w.servers.table = new(servers.Table)
	w.tick()
	w.count()
	w.right("no server", rows{"server_5m": {}, "server_1h": {}})
}

// A flow between two servers has a row for each, and one between two addresses of the same server too.
func TestAFlowBetweenTwoServers(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	at := newYear.Add(10 * time.Minute)
	flow := func(src, dst string, bytes uint64) model.Flow {
		return model.Flow{Record: model.Record{Src: netip.MustParseAddr(src), Dst: netip.MustParseAddr(dst), Start: at.UnixMilli(), End: at.UnixMilli() + 1000, Received: at.UnixMilli() + 2000, SrcPort: 60_000, DstPort: 443, Protocol: tcp, Bytes: bytes, Packets: 1},
			Mark: model.Counted, Initiator: 1, Category: 101}
	}
	w.put(1, 1, []model.Flow{flow("198.18.3.3", "198.18.1.5", 100), flow("2001:db8:1::7", "198.18.1.5", 30), flow("203.0.113.7", "203.0.113.8", 5)})
	w.tick()
	w.count()
	for sql, want := range map[string]uint64{
		"direction = 2 OR far_server = 0":                                            130, // all flows with a server
		"server IN (101) AND (direction = 2 OR far_server NOT IN (101))":             130,
		"server IN (102) AND (direction = 2 OR far_server NOT IN (102))":             100,
		"server IN (101, 102) AND (direction = 2 OR far_server NOT IN (101, 102))":   130,
		"server = 101 AND (direction = 2 OR far_server != server) AND direction = 1": 100,
	} {
		for _, table := range []string{"server_5m", "server_1h"} {
			if n, err := chdb.Number(t.Context(), w.db, "SELECT sum(bytes) AS n FROM "+table+" WHERE "+sql); err != nil || n != want {
				t.Errorf("%s WHERE %s: %d bytes, want %d (%v)", table, sql, n, want, err)
			}
		}
	}
}

// A change while the count runs, and while the job runs. When it is taken back before the job has begun, some batches are counted by it all the same.
func TestAChangeOfAServerWhileFloCounts(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	next := w.fill(1, 1, 50)
	w.tick()
	w.count()
	one, two := w.servers.table, network(t, servers.Entry{Server: 110, Range: netip.MustParsePrefix("198.18.0.0/21"), Own: true})
	more := func() {
		t.Helper()
		w.put(1, next, several(60+next, 2000, newYear.Add(57*time.Minute)))
		next++
		w.tick()
	}
	// The last job failed, so the change makes none at once.
	run := func(sql string) {
		t.Helper()
		_, err := w.pg.Exec(t.Context(), sql)
		must(t, err)
	}
	run("INSERT INTO job (kind, unique_key, state, ended_at) SELECT 'count-servers', 'count-servers', 'failed', now()")
	w.servers.table = two
	more()
	w.servers.table = one
	more()
	run("UPDATE job SET ended_at = now() - interval '2 hours'")
	more()
	if w.jobs() != 1 {
		t.Fatal("some batches are counted by other servers, and nobody counts them again")
	}
	// The job begins, and then the servers change, and new flows come after each day.
	days := 0
	if _, err := w.c.stored(t.Context(), w.c.kinds[0], func(float64) { days++; w.servers.table = two; more() }); err != nil {
		t.Fatal(err)
	}
	if days < 3 {
		t.Fatalf("%d days", days)
	}
	w.right("by the servers of the begin", w.plain(one, nil))
	if by := w.servers.by[len(w.servers.by)-1]; by != one {
		t.Error("the servers that were not counted are noted as counted")
	}
	must(t, w.done())
	w.tick()
	if w.jobs() != 1 {
		t.Fatal("the servers changed while the job ran, and there is no other job")
	}
	w.count()
	w.right("by the servers of now", w.plain(two, nil))
}

func (w *world) done() error {
	_, err := w.pg.Exec(w.t.Context(), "UPDATE job SET state = 'done', started_at = now(), ended_at = now()")
	return err
}

// flod writes a batch with one insert for each table and day. Until all are there, the batch does not count: also not the part that is there.
func TestABatchThatIsThereInPart(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	next := w.fill(1, 1, 70)
	w.tick()
	w.count()
	want := w.plain(w.servers.table, nil)
	flows := several(80, 3000, newYear.Add(time.Second)) // of two days
	var today, before []model.Flow
	for _, f := range flows {
		if from, _ := f.Span(); from < newYear.UnixMilli() {
			before = append(before, f)
		} else {
			today = append(today, f)
		}
	}
	part := func(flows []model.Flow) {
		t.Helper()
		must(t, w.store.Prepare(&spool.Batch{Number: next, Collector: 1, Flows: flows})(t.Context(), false))
	}
	part(before)
	w.clock.Add(time.Minute)
	w.tick()
	w.right("half a batch", want)
	if s := w.states()[1]; int64(s.Until) != w.clock.Now().Add(-time.Minute).Unix() {
		t.Errorf("counted up to %d, and the batch that is not counted came a minute ago", s.Until)
	}
	w.count()
	w.right("half a batch, and a day again", want)
	part(today)
	w.know(1, next, flows)
	w.tick()
	w.right("the whole batch", w.plain(w.servers.table, nil))
}

// Flows wait for the flow database: they go first. And flod is away.
func TestTheCountWaitsForFlod(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	next := w.fill(1, 1, 90)
	w.tick()
	w.count()
	want := w.plain(w.servers.table, nil)
	w.put(1, next, several(91, 1000, newYear.Add(57*time.Minute)))
	w.flod.status.Spool.Bytes = 26
	w.tick()
	w.right("the spool is more than a quarter full", want)
	waits := func(what string) { // until the job has asked flod three times
		t.Helper()
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		asked, jobs := 0, len(w.servers.since)
		w.flod.asked = func() {
			if asked++; asked == 3 {
				stop()
			}
		}
		if _, err := w.c.stored(ctx, w.c.kinds[0], func(float64) {}); err == nil || len(w.servers.since) != jobs || asked < 3 {
			t.Errorf("%s, and the job does not wait: it asked %d times, and ended with %v", what, asked, err)
		}
		w.flod.asked = nil
		w.right(what, want)
	}
	waits("many flows wait")
	w.flod.status.Spool.Bytes = 25
	w.flod.away = true
	w.tick()
	w.right("nobody says that the newest batch is whole", want)
	w.flod.away = false
	w.tick()
	w.right("a quarter", w.plain(w.servers.table, nil))

	// The database lost flows, and flod sends them again.
	w.flod.status.Spool.Again = &control.Again{At: time.Now().Add(time.Second)}
	w.tick()
	if w.jobs() != 1 {
		t.Error("the flow database lost flows, and nobody counts again")
	}
	w.flod.status.Spool.Databases[0].Stored = next - 1
	want = w.plain(w.servers.table, nil)
	waits("the days lack flows")
}

// A job that failed does not come back at once.
func TestAJobThatFailed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.fill(1, 1, 95)
	w.tick()
	for _, state := range []string{"failed", "cancelled"} {
		if _, err := w.pg.Exec(t.Context(), "UPDATE job SET state = $1, ended_at = now()", state); err != nil {
			t.Fatal(err)
		}
		w.tick()
		if w.jobs() != 0 {
			t.Errorf("a job that %s is there again at once", state)
		}
	}
	if _, err := w.pg.Exec(t.Context(), "UPDATE job SET ended_at = now() - interval '2 hours'"); err != nil {
		t.Fatal(err)
	}
	w.tick()
	w.tick()
	if w.jobs() != 1 {
		t.Errorf("%d jobs wait after two hours, want 1", w.jobs())
	}
}

// The records of the oldest day are gone, by their age or early. Its totals stay, and so does what its last records left in the first hour of the next
// day.
func TestDaysThatAreNotWholeStay(t *testing.T) {
	t.Parallel()
	for _, early := range []bool{false, true} {
		w := newWorld(t)
		w.fill(1, 1, 100)
		w.tick()
		w.count()
		first := w.servers.table
		gone := newYear.AddDate(0, 0, -1)
		if early {
			_, err := w.store.Remove(t.Context(), gone, false, func(float64) {})
			must(t, err)
		} else {
			must(t, chdb.Exec(t.Context(), w.db, "ALTER TABLE flow DROP PARTITION 20261230"))
		}
		w.servers.table = network(t, servers.Entry{Server: 110, Range: netip.MustParsePrefix("198.18.0.0/21"), Own: true})
		w.tick()
		w.count()
		border := gone.Add(time.Hour)
		w.right("the oldest day is gone", w.plain(first, func(at time.Time) bool { return at.Before(border) }).and(w.plain(w.servers.table, func(at time.Time) bool { return !at.Before(border) })))
		if since := w.servers.since[1]; !since.Equal(border) {
			t.Errorf("counted since %s, want %s", since, border)
		}
	}
}

// The last records of a day leave a part in the next one, which has no records of its own yet: at midnight, or when no router sends any more. That part
// belongs to the day, also when the servers change.
func TestADayThatRunsIntoOneWithoutRecords(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	at := newYear.Add(-5 * time.Second)
	flows := several(105, 3000, at)
	for i := range flows { // all begin in the old year
		if from, _ := flows[i].Span(); from >= newYear.UnixMilli() {
			flows[i].Start -= 10_000
		}
		if i%3 == 0 {
			flows[i].End = newYear.UnixMilli() + int64(i)*100 - flows[i].ClockShift
		}
	}
	w.put(1, 1, flows)
	if n := testdb.Text(t, w.db, "SELECT toString(uniqExact(toYYYYMMDD(time))) AS n FROM flow"); n != "1" {
		t.Fatalf("the records are of %s days", n)
	}
	w.tick()
	w.count()
	want := w.plain(w.servers.table, nil)
	if after := w.plain(w.servers.table, func(at time.Time) bool { return !at.Before(newYear) }); len(after["server_5m"]) == 0 {
		t.Fatal("nothing lies in the new year")
	}
	w.right("the first count", want)
	w.servers.table = network(t, servers.Entry{Server: 110, Range: netip.MustParsePrefix("198.18.0.0/21"), Own: true})
	w.tick()
	w.count()
	w.right("other servers", w.plain(w.servers.table, nil))
}
