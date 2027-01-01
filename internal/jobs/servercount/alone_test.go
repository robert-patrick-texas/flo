package servercount

import (
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/servers"
	"github.com/robert-patrick-texas/flo/internal/tally"
	"github.com/robert-patrick-texas/flo/internal/tunnels"
)

// space takes the space on the disk from a table, or gives it back.
func (w *world) space(table string, there bool) {
	w.t.Helper()
	change := "MODIFY SETTING min_free_disk_bytes_to_perform_insert = 1000000000000000000"
	if there {
		change = "RESET SETTING min_free_disk_bytes_to_perform_insert"
	}
	must(w.t, chdb.Exec(w.t.Context(), w.db, "ALTER TABLE "+table+" "+change))
}

func (w *world) full() {
	w.t.Helper()
	if err := w.c.Tick(w.t.Context()); !ch.IsErr(err, proto.ErrNotEnoughSpace) {
		w.t.Fatalf("a table has no space, and the tick says %v", err)
	}
}

// Two kinds stop at different batches. The one that can go on again does not wait for the other one, and a change of the servers gets its job.
func TestTwoKindsThatStopped(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	next := w.fill(1, 1, 1000)
	w.tick()
	w.count()
	more := func() {
		w.put(1, next, several(1010+next, 1000, newYear.Add(-time.Second)))
		next++
	}
	w.space("host_pair_1h", false)
	more()
	w.full()
	w.space("tunnel_5m", false)
	more()
	w.full()
	w.space("tunnel_5m", true)
	w.servers.table = network(t, servers.Entry{Server: 106, Range: netip.MustParsePrefix("198.18.64.0/20"), Own: true})
	more()
	w.full()
	w.right("the tunnels again", w.plain(w.servers.table, nil).of("tunnel_5m", "tunnel_1h"))
	if n := w.jobsOf(Kind); n != 1 {
		t.Errorf("the servers changed, and %d jobs count them again", n)
	}
	w.run(Kind)
	w.space("host_pair_1h", true)
	w.tick()
	w.right("Host pairs again", w.plain(w.servers.table, nil))
}

// Nobody can write down where one kind begins. The others begin.
func TestAKindThatCannotBegin(t *testing.T) {
	t.Parallel()
	for table, want := range map[string]string{"server_counted": "count-pairs count-tunnels", "counted": "count-servers"} {
		t.Run(table, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.put(1, 1, several(1050, 500, newYear))
			w.space(table, false)
			w.full()
			if got := w.waiting(); got != want {
				t.Errorf("these jobs wait: %q, want %q", got, want)
			}
		})
	}
}

// One kind is so many batches behind that a look does not see the newest one. The others were further than that, and do not go back.
func TestAKindThatIsFarBehind(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.put(1, 1, several(1060, 500, newYear))
	w.tick()
	w.count()
	was := w.states()[1].Until
	w.clock.Add(24 * time.Hour)
	must(t, chdb.Exec(t.Context(), w.db, fmt.Sprintf("INSERT INTO flow (batch, collector, time, stored, mark) SELECT 2 + number, 1, toDateTime(%d), toDateTime(%d), 2 FROM numbers(%d)", newYear.Unix(), was+3600, mostBatches+1)))
	w.flod.status.Spool.Databases[0].Stored = mostBatches + 2
	must(t, chdb.Exec(t.Context(), w.db, fmt.Sprintf("INSERT INTO server_counted SELECT * REPLACE (%[1]d AS batch, %[1]d AS taken, toDateTime(%[2]d) AS until, version + 1 AS version) FROM server_counted FINAL", mostBatches+2, was+7200)))
	until := func(what string, servers, pairs int64) {
		t.Helper()
		w.tick()
		if s, p := int64(w.states()[1].Until), int64(w.statesOf(tally.Pairs)[1].Until); s != servers || p != pairs {
			t.Errorf("%s: the servers are counted up to %d and Host pairs up to %d, want %d and %d", what, s, p, servers, pairs)
		}
	}
	until("the first look", int64(was)+7200, int64(was)+3600)
	until("the second look", w.clock.Now().Unix(), w.clock.Now().Unix())
}

// A list of connections can have more addresses than one question may name. All kinds count then too, in new batches and in the job.
func TestManyGateways(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	next := w.fill(1, 1, 1070)
	w.tick()
	w.count()
	many := tunnels.Tunnel{Number: 600, Anybody: true}
	for i := range 6000 {
		many.Outside = append(many.Outside, netip.AddrFrom4([4]byte{198, 19, byte(i >> 8), byte(i)}))
	}
	w.tunnels = gateways(t, many)
	w.put(1, next, several(1080, 1000, newYear))
	w.tick()
	w.run(KindTunnels)
	w.right("6,000 addresses", w.plain(w.servers.table, nil))
}
