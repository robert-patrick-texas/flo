package chstore

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/spread"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

var ten = time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)

// providers are the lists that package madeup names.
func providers() fake.Settings {
	s := new(model.Settings)
	for n := uint32(1301); n <= 1310; n++ {
		s.Providers = append(s.Providers, model.Provider{Number: n})
	}
	return fake.Settings{S: s}
}

func keepAll() Keep {
	return Keep{Flows: 10, Minutes: 30, Hours: 400, RangeHours: 90, Health: 400, DiskPercent: 95}
}

// database makes a database for one test, and the options to reach it.
func database(t testing.TB) (*chpool.Pool, Options) {
	t.Helper()
	pool := testdb.ClickHouse(t)
	return pool, Options{Name: "main", Keep: keepAll, Clock: testClock(ten),
		Options: testdb.Reach(t, pool)}
}

func newStore(t testing.TB, o Options) *Store {
	s := New(o)
	t.Cleanup(s.Close)
	return s
}

func count(t testing.TB, db *chpool.Pool, sql string) uint64 {
	t.Helper()
	n, err := chdb.Number(t.Context(), db, sql)
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// spreadSQL is the rule of package spread, written a second time and in another language: the parts of each stored
// record in one step. Each summary below takes its rows from here.
const spreadSQL = `SELECT *, slot * step / 1000 AS at,
	toUInt64(least(to_ms, (slot + 1) * step) - from_ms) AS upto, toUInt64(greatest(from_ms, slot * step) - from_ms) AS before, toUInt64(to_ms - from_ms) AS whole,
	if(whole = 0, bytes, toUInt64(intDiv(toUInt128(bytes) * upto, whole) - intDiv(toUInt128(bytes) * before, whole))) AS b,
	if(whole = 0, packets, toUInt64(intDiv(toUInt128(packets) * upto, whole) - intDiv(toUInt128(packets) * before, whole))) AS p,
	toUInt64(slot = intDiv(from_ms, step)) AS f
	FROM (SELECT *, from_ms, to_ms, toInt64(%d) AS step,
		arrayJoin(range(toUInt64(intDiv(from_ms, step)), toUInt64(intDiv(greatest(from_ms, to_ms - 1), step) + 1))) AS slot FROM flow WHERE %s)`

const listSQL = "if(%[1]s BETWEEN 1301 AND 1310, %[1]s, 1)"

// summarySQL says for each summary what its keys are, in the words of the table flow.
var summarySQL = []struct {
	table, where string
	step         int64
	keys, from   []string
	join         string
}{
	{table: "interface_1m", where: "mark != 4", step: 60_000, keys: []string{"router", "interface", "direction", "category", "dscp"},
		from: []string{"router", "side.1", "side.2", "category", "dscp"}, join: "ARRAY JOIN [(in_if, 1), (out_if, 2)] AS side"},
	{table: "site_pair_1m", where: "mark = 1", step: 60_000, keys: []string{"src_site", "dst_site", "category", "initiator"}},
	{table: "range_pair_5m", where: "mark = 1", step: 300_000,
		keys: []string{"src_range", "dst_range", "src_site", "dst_site", "src_scope", "dst_scope", "src_class", "dst_class", "category", "initiator"}},
	{table: "outside_5m", where: "mark = 3 OR (mark = 1 AND (src_scope = 5 OR dst_scope = 5))", step: 300_000,
		keys: []string{"mark", "site", "direction", "provider", "asn", "category"},
		from: []string{"mark", "if(inward, dst_site, src_site)", "if(inward, 1, 2)", fmt.Sprintf(listSQL, "if(inward, src_range, dst_range)"), "if(inward, src_as, dst_as)", "category"},
		join: "ARRAY JOIN [dst_scope != 5 AND src_scope = 5] AS inward"},
	{table: "host_5m", where: "mark = 1", step: 300_000, keys: []string{"site", "far_site", "host", "direction"},
		from: []string{"end.1", "end.2", "end.3", "end.4"},
		join: "ARRAY JOIN arrayFilter(e -> e.5 BETWEEN 1 AND 3, [(src_site, dst_site, src_addr, 2, src_scope), (dst_site, src_site, dst_addr, 1, dst_scope)]) AS end"},
}

// checkSummaries holds every row of all nine summaries against the stored records.
func checkSummaries(t testing.TB, db *chpool.Pool) {
	t.Helper()
	for _, s := range summarySQL {
		from := s.from
		if from == nil {
			from = s.keys
		}
		tables := map[string]int64{s.table: s.step}
		if s.table != "host_5m" {
			tables[strings.TrimRight(s.table, "15m")+"1h"] = 3_600_000
		}
		for table, step := range tables {
			var fields []string
			for i := range s.keys {
				fields = append(fields, from[i]+" AS k"+fmt.Sprint(i))
			}
			sums := "sum(b) AS b, sum(p) AS p, sum(f) AS f"
			sql := fmt.Sprintf("SELECT toUInt64(count()) AS n FROM (SELECT * FROM (SELECT toUInt32(at) AS at, %s, %s FROM ("+spreadSQL+") %s GROUP BY ALL) AS a "+
				"FULL OUTER JOIN (SELECT toUnixTimestamp(time) AS at, %s, sum(bytes) AS b, sum(packets) AS p, sum(flows) AS f FROM %s GROUP BY ALL) AS b USING (at, %s) "+
				"WHERE a.b != b.b OR a.p != b.p OR a.f != b.f)",
				strings.Join(fields, ", "), sums, step, s.where, s.join, strings.Join(plain(s.keys), ", "), table, strings.Join(numbered(len(s.keys)), ", "))
			if n := count(t, db, sql); n > 0 {
				t.Errorf("%s: %d rows differ from the records", table, n)
			}
			if count(t, db, "SELECT count() AS n FROM "+table) == 0 {
				t.Errorf("%s is empty", table)
			}
		}
	}
}

func plain(keys []string) (out []string) {
	for i, k := range keys {
		out = append(out, k+" AS k"+fmt.Sprint(i))
	}
	return out
}

func numbered(n int) (out []string) {
	for i := range n {
		out = append(out, "k"+fmt.Sprint(i))
	}
	return out
}

// checkRecords holds the table of records against the flows that were given to it.
func checkRecords(t testing.TB, db *chpool.Pool, flows []model.Flow) {
	t.Helper()
	var want model.Amount
	for i := range flows {
		want.Add(model.Amount{Bytes: flows[i].Bytes, Packets: flows[i].Packets, Flows: 1})
	}
	got := amount(t, db, "count()", "flow")
	if got != want {
		t.Errorf("the records add up to %+v, want %+v", got, want)
	}
}

// quiet is a log for tests that make many errors on purpose.
func quiet() *slog.Logger { return slog.New(slog.DiscardHandler) }

func execute(t testing.TB, db *chpool.Pool, sql string) error { return chdb.Exec(t.Context(), db, sql) }

// amount gives the sums of a table. count is what counts a flow there: count() for records, sum(flows) for a summary.
func amount(t testing.TB, db *chpool.Pool, flows, from string) model.Amount {
	t.Helper()
	return model.Amount{Bytes: count(t, db, "SELECT sum(bytes) AS n FROM "+from), Packets: count(t, db, "SELECT sum(packets) AS n FROM "+from), Flows: count(t, db, "SELECT "+flows+" AS n FROM "+from)}
}

func double(a model.Amount) model.Amount {
	a.Add(a)
	return a
}

// contents says how many rows a table has, and gives a number for what is in them.
func contents(t *testing.T, db *chpool.Pool, table string) string {
	t.Helper()
	if err := execute(t, db, "OPTIMIZE TABLE "+table+" FINAL"); err != nil {
		t.Fatal(err)
	}
	return testdb.Text(t, db, "SELECT concat(toString(count()), ' rows, ', toString(groupBitXor(cityHash64(*)))) AS n FROM "+table)
}

// byServer stores the rows of a batch by server and by tunnel, as flo-worker does. Each address is a server here, and each source port a tunnel.
func byServer(t testing.TB, s *Store, b *spool.Batch) {
	t.Helper()
	sum, tunnels := spread.NewServers(0, 0), spread.NewTunnels(0, 0)
	for i := range b.Flows {
		f := &b.Flows[i]
		from, to := f.Span()
		src, dst := f.Src.As16(), f.Dst.As16()
		sum.Add(from, to, model.Amount{Bytes: f.Bytes, Packets: f.Packets, Flows: 1}, spread.Ends{SrcServer: 1 + binary.BigEndian.Uint32(src[12:]), DstServer: 1 + binary.BigEndian.Uint32(dst[12:]),
			SrcSite: f.SrcFacts.Site, DstSite: f.DstFacts.Site, Category: f.Category, Initiator: f.Initiator})
		tunnels.Add(from, to, model.Amount{Bytes: f.Bytes, Packets: f.Packets, Flows: 1}, spread.Tunnel{Tunnel: uint32(f.SrcPort), Direction: model.Out, Wrap: 1, IPVersion: 4})
	}
	fine, byHour := spread.Together(true, sum.Sum)
	tunnelFine, tunnelHours := spread.Together(true, tunnels.Sum)
	putPieces(t, s, ServerPieces("server_5m", fine, b.Collector, b.Number), ServerPieces("server_1h", byHour, b.Collector, b.Number),
		TunnelPieces("tunnel_5m", tunnelFine, b.Collector, b.Number), TunnelPieces("tunnel_1h", tunnelHours, b.Collector, b.Number))
}

// byPair does the same for Host pairs.
func byPair(t testing.TB, s *Store, b *spool.Batch) {
	t.Helper()
	pairs := spread.NewPairs(0, 0)
	for i := range b.Flows {
		f := &b.Flows[i]
		from, to := f.Span()
		pairs.Add(from, to, model.Amount{Bytes: f.Bytes}, spread.PairEnd{Host: f.Src.As16(), Site: f.SrcFacts.Site}, spread.PairEnd{Host: f.Dst.As16(), Site: f.DstFacts.Site}, f.Category, f.Initiator)
	}
	putPieces(t, s, PairPieces(HostPairs, pairs.Rows(), b.Collector, b.Number))
}

func putPieces(t testing.TB, s *Store, lists ...[]Piece) {
	t.Helper()
	db, err := s.db(t.Context())
	testdb.Must(t, err)
	for _, p := range slices.Concat(lists...) {
		testdb.Must(t, p.Store(t.Context(), db, p.Table(), "test-"+rand.Text(), false))
	}
}

// flod never sent anything to the tables that flo-worker fills. It must not wait for a batch there, and not send one again for it. But a new number is above what
// is counted.
func TestFlodDoesNotWaitForTheCounts(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	s := newStore(t, o)
	b := batch(7, 1_000, ten)
	testdb.Must(t, s.Prepare(b)(t.Context(), false))
	if lacks, err := s.Lacks(t.Context(), b); lacks || err != nil {
		t.Errorf("a batch that is there lacks something (%v)", err)
	}
	ends, err := s.Ends(t.Context(), 1, 1)
	testdb.Must(t, err)
	if len(ends) != len(tables)-5 || slices.Min(ends) != 7 {
		t.Errorf("the tables end at %v, want 7 in each of %d", ends, len(tables)-5)
	}
	for _, list := range pieces(b) {
		for _, p := range list {
			if p.table.apart {
				t.Errorf("flod writes %s", p.table.name)
			}
		}
	}
	testdb.Must(t, execute(t, db, "INSERT INTO server_counted (collector, batch, taken, version) SELECT 1, 9, 9, 1"))
	if n, err := s.Highest(t.Context(), 1, 1); n != 9 || err != nil {
		t.Errorf("the highest number is %d, want 9 (%v)", n, err)
	}
	testdb.Must(t, execute(t, db, "INSERT INTO counted (what, collector, batch, taken, version) SELECT 'pairs', 1, 11, 11, 1"))
	if n, err := s.Highest(t.Context(), 1, 1); n != 11 || err != nil {
		t.Errorf("the highest number is %d, want 11 (%v)", n, err)
	}
}

// everything gives the partitions of each table of the flow database.
func everything(t *testing.T, db *chpool.Pool) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, x := range append(slices.Clone(tables), table{name: "collector_1m"}, table{name: "coverage_1m"}, table{name: "router_1m"}) {
		out[x.name] = partitionsOf(t, db, x.name)
	}
	return out
}

// gone names what one step took: "table partition".
func gone(before, after map[string]string) (out []string) {
	for _, table := range slices.Sorted(maps.Keys(before)) {
		for _, p := range strings.Fields(before[table]) {
			if !strings.Contains(after[table], p) {
				out = append(out, table+" "+p)
			}
		}
	}
	return out
}
