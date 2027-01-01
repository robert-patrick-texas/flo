package servercount

import (
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/servers"
	"github.com/robert-patrick-texas/flo/internal/spool"
)

// The number of the collector changes, and no batch with the old one comes any more. Its last one counts when flod has stored a day of its own: before
// that, the rest of it can still wait in the spool.
func TestTheLastBatchOfACollector(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	next := w.fill(1, 1, 140)
	w.tick()
	w.count()
	want := w.plain(w.servers.table, nil)
	w.put(1, next, several(150, 3000, newYear.Add(50*time.Minute)))
	w.flod.status.Collector = 2
	w.flod.status.Spool.Databases[0].Stored = next - 1
	measure := func() {
		t.Helper()
		next++
		must(t, w.store.Prepare(&spool.Batch{Number: next, Collector: 2, Health: []model.Health{{Collector: model.CollectorMinute{Time: w.clock.Now().Unix() / 60 * 60}}}})(t.Context(), false))
	}
	w.clock.Add(26 * time.Hour)
	w.tick()
	w.right("flod has a new number, and has stored nothing with it", want)
	w.clock.Add(-25 * time.Hour)
	measure()
	w.tick()
	w.right("an hour after the last measure with the old number", want)
	w.clock.Add(25 * time.Hour)
	measure()
	w.tick()
	w.right("a day after it", w.plain(w.servers.table, nil))
	if s := w.states()[1]; int64(s.Until) != w.clock.Now().Unix() {
		t.Errorf("the old collector is counted up to %d, want now: %d", s.Until, w.clock.Now().Unix())
	}
}

// New batches come between any two statements of the job and of a correction, for the newest day and for days that nobody makes again. All count at
// once, but for the moments in which a table is put in place, and server_1h is copied once and not for each day.
func TestNewBatchesWhileDaysAreMadeAgain(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	next := w.fill(1, 1, 160)
	w.tick()
	w.count()
	w.clock.Set(newYear.AddDate(0, 0, 3)) // so there are old hours in the month of the new year, too
	var one sync.Mutex                    // several goroutines store rows, and Tick has steps too
	copies := 0
	o := w.options()
	o.step = func(does string) {
		if !one.TryLock() {
			return
		}
		defer one.Unlock()
		if strings.HasPrefix(does, "INSERT INTO count_server_1h SELECT * FROM server_1h") {
			if copies++; copies == 1 && len(w.c.batches.taken) > 0 {
				t.Error("no new batch counts while the old hours of a month are copied")
			}
		}
		if len(w.c.batches.taken) > 0 { // that is what Tick would find
			return
		}
		w.put(1, next, append(several(200+next, 50, newYear.Add(-25*time.Hour)), append(several(500+next, 50, newYear.Add(30*time.Minute)), several(800+next, 50, newYear.Add(5*time.Hour))...)...))
		next++
		w.tick()
	}
	w.c = New(o)
	first := next
	w.count()
	if copies != 2 { // the old hours, and the new ones
		t.Errorf("the job copies hours %d times, want 2", copies)
	}
	w.right("after the job", w.plain(w.servers.table, nil))
	copies = 0
	must(t, w.c.Again(t.Context(), newYear, newYear.Add(2*time.Hour)))
	if copies != 3 { // a late batch came while the old ones were copied
		t.Errorf("the correction copies hours %d times, want 3", copies)
	}
	w.right("after a correction", w.plain(w.servers.table, nil))
	if next-first < 15 {
		t.Errorf("only %d batches came: the test proves little", next-first)
	}
}

// A job that waits, such as for space on the disk, says so: it may wait for days, and the stored days are not counted by the servers of now.
func TestAJobThatWaitsIsNamed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for _, x := range []struct{ state, fault, says string }{
		{"done", "", ""}, {"failed", "no", "could not count"}, {"waiting", "", "could not count"}, {"waiting", "no space", "has to wait"}, {"running", "", "could not count"}, {"done", "", ""},
	} {
		_, err := w.pg.Exec(t.Context(), "INSERT INTO job (kind, unique_key, state, error) VALUES (@kind, @kind, @state, nullif(@error, ''))", pgx.NamedArgs{"kind": Kind, "state": x.state, "error": x.fault})
		must(t, err)
		if all, err := Failed(t.Context(), w.pg); err != nil || (len(all) == 0) != (x.says == "") || !strings.Contains(strings.Join(all, " "), x.says) {
			t.Errorf("%s with the error %q: %q, want %q (%v)", x.state, x.fault, all, x.says, err)
		}
		if x.state == "waiting" {
			_, err := w.pg.Exec(t.Context(), "DELETE FROM job WHERE state = 'waiting'")
			must(t, err)
		}
	}
}

// A backup has the settings and no flows. When the servers are the ones of now, no day needs another count: but the settings that came back do not know
// that these servers are counted. The new flo-worker says so, once. With other servers, the job says it at its end.
func TestOlderSettingsComeBack(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.fill(1, 1, 170)
	w.tick()
	w.count()
	first, one := w.servers.since[0], w.servers.table
	restored := func(by *servers.Table) {
		t.Helper()
		w.servers.table, w.servers.since, w.servers.by = by, nil, nil
		w.restart()
		w.tick()
		w.tick()
	}
	restored(one)
	if len(w.servers.since) != 1 || !w.servers.since[0].Equal(first) || w.servers.by[0] != one || w.jobs() != 0 {
		t.Errorf("the same servers: counted since %v with %d jobs, want %s once and no job", w.servers.since, w.jobs(), first)
	}
	restored(network(t, servers.Entry{Server: 110, Range: netip.MustParsePrefix("198.18.0.0/21"), Own: true}))
	if len(w.servers.since) != 0 || w.jobs() != 1 {
		t.Errorf("other servers: counted since %v with %d jobs, want a job alone", w.servers.since, w.jobs())
	}
	w.count()
	w.tick()
	if len(w.servers.since) != 1 {
		t.Errorf("after the job: counted since %v, want one moment", w.servers.since)
	}
}

// The job can come before the first look at the batches, such as with settings from a backup beside a new flow database. It counts nothing then, and must
// not say that it did: the servers would show zero for flows that are there.
func TestTheJobComesFirst(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.fill(1, 1, 190)
	w.count()
	if len(w.servers.since) != 0 {
		t.Errorf("nothing is counted, and the settings have %v", w.servers.since)
	}
	w.tick()
	if w.jobs() != 1 {
		t.Error("the days are still to be counted, and there is no job")
	}
	w.count()
	w.right("after the job", w.plain(w.servers.table, nil))
}

// The servers change while a correction waits for its turn, and the job is done before it. The correction follows the servers of then, and not the ones
// of its begin: nobody would count its days once more.
func TestTheJobOvertakesACorrection(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.fill(1, 1, 180)
	w.tick()
	w.count()
	job, jobs := w.c, uint32(0)
	o := w.options()
	var c *Counter
	o.step = func(does string) { // before each lock that the correction waits for, as long as the job can have both
		if does == "" && len(c.days.taken)+len(c.batches.taken) == 0 {
			jobs++
			w.servers.table = network(t, servers.Entry{Server: 110 + jobs, Range: netip.MustParsePrefix("198.18.0.0/21"), Own: true})
			w.count()
		}
	}
	c = New(o)
	job.batches.taken, job.days.taken = c.batches.taken, c.days.taken // one flo-worker has one Counter
	must(t, c.Again(t.Context(), newYear.Add(-3*time.Hour), newYear.Add(time.Hour)))
	if jobs < 2 {
		t.Fatalf("the job came %d times: the test proves little", jobs)
	}
	w.tick()
	if w.jobs() != 0 {
		t.Error("the days are counted by the servers of now, and there is a job")
	}
	w.right("after the correction", w.plain(w.servers.table, nil))
}

// 5,000 servers, and takes that are smaller than what waits.
func TestManyServersInSmallTakes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	var list []servers.Entry
	for i := range uint32(5000) {
		list = append(list, servers.Entry{Server: 1000 + i, Range: netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 18, byte(i / 120), byte(i % 120)}), 32), Own: true})
	}
	w.servers.table = network(t, list...)
	o := w.options()
	o.take = 5000
	w.c = New(o)
	next := w.fill(1, 1, 110)
	w.tick()
	w.count()
	for i := range uint64(5) {
		w.put(1, next+i, several(120+i, 3000, newYear.Add(40*time.Minute)))
	}
	w.tick()
	w.right("5,000 servers", w.plain(w.servers.table, nil))
	if s := w.states()[1]; s.Batch != next+4 {
		t.Errorf("counted up to %d, want %d", s.Batch, next+4)
	}
}

// A new number of a batch is above what is counted, also when every flow is gone. Else the batch would count as counted.
func TestTheHighestNumberKnowsWhatIsCounted(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	next := w.fill(1, 1, 130)
	w.tick()
	for _, s := range chstore.Summaries(keep()) {
		must(t, chdb.Exec(t.Context(), w.db, "TRUNCATE TABLE "+s.Table))
	}
	must(t, chdb.Exec(t.Context(), w.db, "TRUNCATE TABLE flow"))
	if n, err := w.store.Highest(t.Context(), 1, 1); err != nil || n != next-1 {
		t.Errorf("the highest number is %d, want %d (%v)", n, next-1, err)
	}
}

// A person removes records of a day while it is counted. What is left would give totals that are too small. So the old totals of that day stay, and the
// job goes on.
func TestRecordsThatGoWhileADayIsCounted(t *testing.T) {
	t.Parallel()
	for table, before := range map[string]string{
		"server_5m": "CREATE TABLE count_server_5m",                        // the day is still to be read
		"server_1h": "INSERT INTO count_server_1h SELECT * FROM server_1h", // the day is read, but for the batch that comes now
	} {
		t.Run(table, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			next := w.fill(1, 1, 210)
			w.tick()
			w.count()
			gone := false
			o := w.options()
			o.step = func(does string) {
				if gone || !strings.HasPrefix(does, before) {
					return
				}
				gone = true
				w.put(1, next, several(220, 500, newYear.Add(-2*time.Hour)))
				w.tick()
				_, err := w.store.Remove(t.Context(), newYear, false, func(float64) {})
				must(t, err)
			}
			w.c = New(o)
			w.count()
			w.right("after the records of a day went", w.plain(w.servers.table, nil))
			w.restart()
			w.count()
			w.right("after the next job", w.plain(w.servers.table, nil))
		})
	}
}

// flo-worker was off for days, and more batches wait than one look sees. Nobody has counted what is newer than the last one that it saw.
func TestMoreBatchesThanOneLookSees(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.put(1, 1, several(230, 100, newYear))
	w.tick()
	w.count()
	const last = mostBatches + 5000 // one each second
	must(t, chdb.Exec(t.Context(), w.db, fmt.Sprintf(`INSERT INTO flow (time, collector, batch, start, end, exported, received, stored, src_addr, dst_addr, ip_version, protocol, bytes, packets, mark)
		SELECT toDateTime(%[1]d + number), 1, number, at, at, at, at, toDateTime(%[1]d + number), toIPv6('198.18.0.1'), toIPv6('203.0.113.1'), 4, 6, 1000, 1, 1
		FROM (SELECT number, fromUnixTimestamp64Milli(toInt64(%[1]d + number) * 1000) AS at FROM numbers(2, %[2]d))`, newYear.Unix(), last-1)))
	w.flod.status.Spool.Databases[0].Stored = last
	w.clock.Set(newYear.Add((last + 60) * time.Second))
	for _, want := range []struct {
		batch uint64
		until time.Time
	}{{1 + mostBatches, newYear.Add((1 + mostBatches) * time.Second)}, {last, w.clock.Now()}} {
		w.tick()
		if s := w.states()[1]; s.Batch != want.batch || int64(s.Until) != want.until.Unix() {
			t.Errorf("counted to batch %d and up to %s, want %d and %s", s.Batch, time.Unix(int64(s.Until), 0).UTC(), want.batch, want.until)
		}
	}
	if n, err := chdb.Number(t.Context(), w.db, "SELECT sum(bytes) AS n FROM server_5m WHERE far_server = 0 AND site = 0"); err != nil || n < (last-1)*1000 {
		t.Errorf("%d bytes are counted, want %d or more (%v)", n, (last-1)*1000, err)
	}
}
