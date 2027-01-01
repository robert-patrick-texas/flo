package servercount

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/tally"
	"github.com/robert-patrick-texas/flo/internal/testdb"
	"github.com/robert-patrick-texas/flo/internal/tunnels"
)

// waiting gives the jobs that wait, and takes them away.
func (w *world) waiting() string {
	w.t.Helper()
	var all string
	must(w.t, w.pg.QueryRow(w.t.Context(), "WITH gone AS (DELETE FROM job WHERE state = 'waiting' RETURNING kind) SELECT coalesce(string_agg(kind, ' ' ORDER BY kind COLLATE \"C\"), '') FROM gone").Scan(&all))
	return all
}

func (w *world) run(job string) {
	w.t.Helper()
	i := slices.IndexFunc(w.c.kinds, func(k *kind) bool { return k.job == job })
	_, err := w.c.stored(w.t.Context(), w.c.kinds[i], func(float64) {})
	must(w.t, err)
}

func (r rows) of(tables ...string) rows {
	out := rows{}
	for _, t := range tables {
		out[t] = r[t]
	}
	return out
}

// begins gives the moment from which on a table has everything, as removed_part has it.
func (w *world) begins(table string) string {
	return testdb.Text(w.t, w.db, "SELECT toString(max(until)) AS n FROM removed_part WHERE table = '"+table+"'")
}

// An update from a release that counts servers alone: only the two new kinds count the stored days. Then each change makes the job of its own kind.
func TestEachKindHasItsOwnJob(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.tick()
	w.count()
	for _, k := range w.c.kinds {
		if n := len(w.statesOf(k.what)); n != 0 || w.waiting() != "" {
			t.Errorf("an empty database has %d states of the %s, or a job", n, k.words)
		}
	}
	next := w.fill(1, 1, 800)
	all := w.c.kinds
	w.c.kinds = all[:1]
	w.tick()
	w.count()
	w.put(1, next, several(810, 1000, newYear.Add(30*time.Minute)))
	w.c.kinds = all
	w.tick()
	if got := w.waiting(); got != "count-pairs count-tunnels" {
		t.Errorf("after the update these jobs wait: %q", got)
	}
	servers, others := []string{"server_5m", "server_1h"}, []string{"host_pair_1h", "tunnel_5m", "tunnel_1h"}
	plain := w.plain(w.servers.table, nil)
	w.right("the servers go on", plain.of(servers...))
	w.right("the others wait for their jobs", rows{"host_pair_1h": {}, "tunnel_5m": {}, "tunnel_1h": {}})
	w.run(KindPairs)
	w.run(KindTunnels)
	w.right("the first count", plain.of(others...))
	for _, what := range []tally.What{tally.Pairs, tally.Tunnels} {
		if s := w.statesOf(what)[1]; s.Batch != next || int64(s.Until) != w.clock.Now().Unix() {
			t.Errorf("%s: %+v, want all up to %d", what, s, next)
		}
	}
	w.tick()
	if got := w.waiting(); got != "" {
		t.Errorf("all is counted, and these jobs wait: %q", got)
	}

	w.tunnels = gateways(t, tunnels.Tunnel{Number: 504, Outside: []netip.Addr{netip.MustParseAddr("198.51.100.3")}, Anybody: true})
	w.tick()
	if got := w.waiting(); got != "count-tunnels" {
		t.Errorf("a new tunnel makes these jobs: %q", got)
	}
	w.run(KindTunnels)
	w.right("a new tunnel", w.plain(w.servers.table, nil))
	w.tunnels = new(tunnels.Table)
	w.put(1, next+1, several(820, 1000, newYear.Add(40*time.Minute)))
	w.tick()
	if got := w.waiting(); got != "" {
		t.Errorf("without a tunnel there is nothing to count, and these jobs wait: %q", got)
	}
}

// A network where the first days were never counted: its tables begin with the oldest day that still has all of its flow records.
func TestTheTablesSayWhenTheyBegin(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	next := w.fill(1, 1, 830)
	must(t, chdb.Exec(t.Context(), w.db, "ALTER TABLE flow DROP PARTITION 20261230"))
	w.tick()
	w.count()
	for table, want := range map[string]string{"host_pair_1h": "2026-12-31 01:00:00", "tunnel_5m": "2026-12-31 01:00:00", "tunnel_1h": "2026-12-31 01:00:00", "server_5m": "1970-01-01 00:00:00"} {
		if got := w.begins(table); got != want {
			t.Errorf("%s begins at %s, want %s", table, got, want)
		}
	}
	first := newYear.Add(-23 * time.Hour)
	w.right("from then on", w.plain(w.servers.table, func(at time.Time) bool { return !at.Before(first) }))
	// Another count of the same days moves nothing: older ones stay as they were counted.
	must(t, chdb.Exec(t.Context(), w.db, "ALTER TABLE flow DROP PARTITION 20261231"))
	w.put(1, next, several(840, 1000, newYear.Add(40*time.Minute)))
	w.tick()
	w.count()
	if got := w.begins("host_pair_1h"); got != "2026-12-31 01:00:00" {
		t.Errorf("after another count Host pairs begin at %s", got)
	}
}

// A person turns Host pairs off, and later on again. No new batch counts in between, and then flo counts the stored days again as after an update. A job
// that runs in that time must not call its days counted.
func TestHostPairsOffAndOn(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	next := w.fill(1, 1, 850)
	w.tick()
	w.count()
	pairs := func() tally.State { return w.statesOf(tally.Pairs)[1] }
	more := func() {
		t.Helper()
		w.put(1, next, several(860+next, 1000, newYear.Add(40*time.Minute)))
		next++
		w.tick()
	}
	w.keep.Pairs = 0
	more()
	if _, err := w.store.Tidy(t.Context()); err != nil {
		t.Fatal(err)
	}
	more()
	w.right("turned off", rows{"host_pair_1h": {}})
	w.right("the others go on", w.plain(w.servers.table, nil).of("server_5m", "server_1h", "tunnel_5m", "tunnel_1h"))
	if s := pairs(); s.Batch != 0 || s.Until != 0 || s.Rule != 0 {
		t.Errorf("turned off, and the state is %+v", s)
	}
	w.run(KindPairs)
	must(t, w.c.Again(t.Context(), newYear.Add(-3*time.Hour), newYear.Add(time.Hour)))
	w.right("a job and a correction while it is off", rows{"host_pair_1h": {}})

	w.keep.Pairs = 30
	more()
	if s := pairs(); s.Batch != next-1 || s.Until != 0 || !strings.Contains(w.waiting(), KindPairs) {
		t.Errorf("turned on again: %+v, want batch %d and a job", s, next-1)
	}
	looks := 0
	_, err := w.c.stored(t.Context(), w.c.kinds[1], func(float64) {
		if looks++; looks == 1 { // off, and on again before the job looks
			w.keep.Pairs = 0
			more()
			w.keep.Pairs = 30
			more()
		}
	})
	must(t, err)
	if s := pairs(); s.Until != 0 || s.Rule != 0 {
		t.Errorf("the job lost its ground, and the days are called counted: %+v", s)
	}
	more()
	w.run(KindPairs)
	w.right("on again", w.plain(w.servers.table, nil))
	if s := pairs(); int64(s.Until) != w.clock.Now().Unix() || s.Rule != 1 {
		t.Errorf("on again: %+v", s)
	}
}

// Host pairs may take a part of the disk only. The job leaves out what flod would remove at once: one that is too old, and all that comes after the share is
// full. It also leaves out a day that went early, and those before it: no page reads them.
func TestTheJobLeavesOutWhatWouldGo(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for i := range uint64(5) { // one batch for each day from December 28 on, at noon
		w.put(1, 1+i, several(870+i, 500, newYear.AddDate(0, 0, int(i)-4).Add(12*time.Hour)))
	}
	w.clock.Set(newYear.Add(13 * time.Hour))
	w.tick()
	days := func(what, want string) {
		t.Helper()
		if got := testdb.Text(t, w.db, "SELECT arrayStringConcat(arraySort(groupUniqArray(toString(toYYYYMMDD(time)))), ' ') AS n FROM host_pair_1h"); got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	w.keep.Pairs = 2
	w.run(KindPairs)
	days("two days are kept", "20261230 20261231 20270101")
	w.keep.Pairs = 30
	must(t, chdb.Exec(t.Context(), w.db, "INSERT INTO removed_part VALUES ('host_pair_1h', 20261229, '2026-12-30 00:00:00', '2026-12-31 00:00:00', 'share')"))
	w.run(KindPairs)
	days("a day went early", "20261230 20261231 20270101")
	must(t, chdb.Exec(t.Context(), w.db, "TRUNCATE TABLE host_pair_1h"))
	w.keep.PairPercent = 0
	w.run(KindPairs)
	days("no share of the disk, but the newest 2 days always stay", "20261231 20270101")
}

// One kind that cannot count does not stop the others, and it goes on where it stopped.
func TestAKindThatFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	next := w.fill(1, 1, 880)
	w.tick()
	w.count()
	o := w.options()
	broken := errors.New("two tunnels take the same records")
	o.Tunnels = func(context.Context) (*tunnels.Table, error) {
		if broken != nil {
			return nil, broken
		}
		return w.tunnels, nil
	}
	w.c = New(o)
	before := w.plain(w.servers.table, nil)
	for i := range uint64(3) {
		w.put(1, next+i, several(890+i, 1000, newYear.Add(40*time.Minute)))
		if err := w.c.Tick(t.Context()); !errors.Is(err, broken) {
			t.Fatalf("the tick says %v", err)
		}
	}
	w.right("the tunnels stand still", before.of("tunnel_5m", "tunnel_1h"))
	w.right("the others", w.plain(w.servers.table, nil).of("server_5m", "server_1h", "host_pair_1h"))
	broken = nil
	w.put(1, next+3, several(895, 1000, newYear.Add(45*time.Minute)))
	w.tick()
	w.right("the tunnels again", w.plain(w.servers.table, nil))
}

// Both directions of a conversation are in one row, with the host that began as the client. Without that, the lower address is the client.
func TestWhoIsTheClient(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	at := newYear.Add(-time.Second) // over the end of an hour, a day, a month and a year
	flow := func(src, dst string, bytes uint64, began model.Initiator) model.Flow {
		return model.Flow{Record: model.Record{Src: netip.MustParseAddr(src), Dst: netip.MustParseAddr(dst), Start: at.UnixMilli(), End: at.UnixMilli() + 4000, Received: at.UnixMilli() + 5000, SrcPort: 60_000, DstPort: 443, Protocol: tcp, Bytes: bytes, Packets: 1},
			Mark: model.Counted, Initiator: began, Category: 101}
	}
	w.put(1, 1, []model.Flow{flow("198.18.3.3", "198.18.1.5", 100, 1), flow("198.18.1.5", "198.18.3.3", 1000, 2), flow("198.18.3.3", "198.18.1.5", 40, 3), flow("198.18.1.5", "198.18.3.3", 8, 3), flow("198.18.1.5", "198.18.3.3", 2, 1)})
	w.tick()
	w.count()
	got := testdb.Text(t, w.db, `SELECT arrayStringConcat(arraySort(groupArray(concat(toString(time), ' ', toString(client), ' ', toString(known), ' ', toString(sent), ' ', toString(received), ' ', toString(sent_records), ' ', toString(received_records)))), '\n') AS n FROM host_pair_1h`)
	want := ""
	for _, x := range []struct {
		at    string
		times uint64 // of a quarter
	}{{"2026-12-31 23:00:00", 1}, {"2027-01-01 00:00:00", 3}} {
		want += fmt.Sprintf("%[1]s ::ffff:198.18.1.5 0 %[2]d %[3]d 1 1\n%[1]s ::ffff:198.18.1.5 1 %[4]d 0 1 0\n%[1]s ::ffff:198.18.3.3 1 %[5]d %[6]d 1 1\n", x.at, 2*x.times, 10*x.times, []uint64{0, 0, 0, 2}[x.times], 25*x.times, 250*x.times)
	}
	if got != strings.TrimSpace(want) {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// The disk has no space for one of the tables, or for the note of how far the count is. The other kinds go on. When there is space again, nothing
// is missing and nothing counts twice.
func TestADiskThatIsFull(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	next := w.fill(1, 1, 900)
	w.tick()
	w.count()
	servers, pairs, outside := []string{"server_5m", "server_1h"}, []string{"host_pair_1h"}, []string{"tunnel_5m", "tunnel_1h"}
	others := map[string][]string{"server_1h": append(pairs, outside...), "tunnel_5m": append(servers, pairs...), "host_pair_1h": append(servers, outside...), "counted": servers, "server_counted": append(pairs, outside...)}
	for _, table := range []string{"server_1h", "tunnel_5m", "host_pair_1h", "counted", "server_counted"} {
		must(t, chdb.Exec(t.Context(), w.db, "ALTER TABLE "+table+" MODIFY SETTING min_free_disk_bytes_to_perform_insert = 1000000000000000000"))
		for range 2 {
			w.put(1, next, several(910+next, 1000, newYear.Add(-time.Second)))
			next++
			if err := w.c.Tick(t.Context()); !ch.IsErr(err, proto.ErrNotEnoughSpace) {
				t.Fatalf("%s has no space, and the tick says %v", table, err)
			}
			w.right(table+" has no space", w.plain(w.servers.table, nil).of(others[table]...))
		}
		// A correction needs no note when no batch is open.
		if err := w.c.Again(t.Context(), newYear.Add(-3*time.Hour), newYear.Add(time.Hour)); (err == nil) != strings.HasSuffix(table, "counted") {
			t.Errorf("%s has no space, and a correction says %v", table, err)
		}
		must(t, chdb.Exec(t.Context(), w.db, "ALTER TABLE "+table+" RESET SETTING min_free_disk_bytes_to_perform_insert"))
		if table != "host_pair_1h" {
			w.restart()
		}
		w.tick()
		w.right(table+" has space again", w.plain(w.servers.table, nil))
	}
	must(t, w.c.Again(t.Context(), newYear.Add(-3*time.Hour), newYear.Add(time.Hour)))
	w.right("a correction after that", w.plain(w.servers.table, nil))
}
