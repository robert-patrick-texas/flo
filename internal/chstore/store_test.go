package chstore

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/spread/madeup"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// midnight splits each batch over two days and two months, so that each table gets two inserts.
var midnight = time.Date(2027, 1, 1, 0, 0, 1, 0, time.UTC)

func batch(number uint64, n int, at time.Time) *spool.Batch {
	b := &spool.Batch{Number: number, Collector: 1, Flows: madeup.Flows(number, n, at)}
	for _, p := range providers().S.Providers {
		b.Lists = append(b.Lists, p.Number)
	}
	return b
}

func TestSummariesEqualTheRecords(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	s := newStore(t, o)
	var all []model.Flow
	for i := range uint64(3) {
		b := batch(i+1, 20_000, midnight.Add(time.Duration(i)*3*time.Second))
		all = append(all, b.Flows...)
		if err := s.Prepare(b)(t.Context(), false); err != nil {
			t.Fatal(err)
		}
	}
	checkRecords(t, db, all)
	checkSummaries(t, db)
	for _, mark := range []string{"1", "2", "3", "4"} { // else the check above proves too little
		if count(t, db, "SELECT count() AS n FROM flow WHERE mark = "+mark) == 0 {
			t.Errorf("no record has the mark %s", mark)
		}
	}
}

// The writer is killed after each number of inserts, and another one goes on with the same batch.
func TestAKillAfterEachInsert(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	var all []model.Flow
	steps := 1
	for k := 0; k <= steps; k++ {
		b := batch(uint64(k+1), 500, midnight)
		all = append(all, b.Flows...)
		dies := newStore(t, o)
		pool, err := dies.db(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var inserts []piece
		for _, pieces := range pieces(b) {
			inserts = append(inserts, pieces...)
		}
		steps = len(inserts)
		rand.New(rand.NewPCG(uint64(k), 1)).Shuffle(steps, func(i, j int) { inserts[i], inserts[j] = inserts[j], inserts[i] })
		for _, p := range inserts[:k] {
			if err := dies.send(t.Context(), pool, b, p, false); err != nil {
				t.Fatal(err)
			}
		}
		next := newStore(t, o)
		if err := next.Begin(t.Context(), 1); err != nil {
			t.Fatal(err)
		}
		if err := next.Prepare(b)(t.Context(), true); err != nil {
			t.Fatal(err)
		}
	}
	if steps != 20 {
		t.Errorf("a batch over midnight has %d inserts, want 20: two for each of ten tables", steps)
	}
	checkRecords(t, db, all)
	checkSummaries(t, db)
	if n := count(t, db, "SELECT count() AS n FROM system.parts WHERE database = currentDatabase() AND active AND table = 'flow' AND partition NOT IN ('20261231', '20270101')"); n != 0 {
		t.Errorf("%d parts are in other partitions than those of the test", n)
	}
}

// An insert makes one part, also with the largest batch that the options allow, where each flow has hosts of its own. So
// it is stored whole or not at all. A block of the server has 1,048,449 rows: host_5m gets more in one insert.
func TestAnInsertIsOnePart(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	s := newStore(t, o)
	flows := madeup.Flows(1, 250_000, ten)
	for len(flows) < 1_000_000 {
		flows = append(flows, flows[:250_000]...)
	}
	for i := range flows {
		f, a, b := &flows[i], [4]byte{198, 18}, [4]byte{198, 19}
		binary.BigEndian.PutUint16(a[2:], uint16(i))
		binary.BigEndian.PutUint16(b[2:], uint16(i))
		f.Src, f.Dst, f.Mark = netip.AddrFrom4(a), netip.AddrFrom4(b), model.Counted
		f.SrcFacts.Site, f.DstFacts.Site = uint32(100+i>>16), uint32(200+i>>16) // the same host at another site is another row
		f.SrcFacts.Scope, f.DstFacts.Scope = model.ScopePrivate, model.ScopePrivate
	}
	if err := s.Prepare(&spool.Batch{Number: 1, Collector: 1, Flows: flows})(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	byServer(t, s, &spool.Batch{Number: 1, Collector: 1, Flows: flows})
	byPair(t, s, &spool.Batch{Number: 1, Collector: 1, Flows: flows})
	if err := execute(t, db, "SYSTEM FLUSH LOGS part_log"); err != nil {
		t.Fatal(err)
	}
	const parts = " FROM (SELECT count() AS c, sum(rows) AS r FROM system.part_log WHERE database = currentDatabase() AND table = '%s' AND event_type = 'NewPart' GROUP BY partition_id)"
	for _, table := range tables {
		if n := count(t, db, fmt.Sprintf("SELECT max(c) AS n"+parts, table.name)); n > 1 || (n == 0 && !strings.HasPrefix(table.name, "outside")) {
			t.Errorf("an insert into %s made %d parts", table.name, n)
		}
	}
	for _, table := range []string{"host_5m", "server_5m", HostPairs} {
		if n := count(t, db, fmt.Sprintf("SELECT max(r) AS n"+parts, table)); n <= 1_048_449 {
			t.Errorf("the largest insert into %s has %d rows: the test proves too little", table, n)
		}
	}
}

// The spool counts a batch as stored when the server answers. So the server must have it on disk by then.
func TestEveryTableOfABatchIsFlushed(t *testing.T) {
	t.Parallel()
	db, _ := database(t)
	names := []string{"router_1m", "coverage_1m", "collector_1m", "sender_1m", "router_state", "router_event", "router_interface"}
	for _, t := range tables {
		names = append(names, t.name)
	}
	for _, name := range names {
		if count(t, db, "SELECT count() AS n FROM system.tables WHERE database = currentDatabase() AND name = '"+name+
			"' AND engine_full LIKE '%fsync_after_insert = 1%' AND engine_full LIKE '%fsync_part_directory = 1%'") != 1 {
			t.Errorf("an insert into %s is not flushed to disk", name)
		}
	}
}

func TestHighestAndHas(t *testing.T) {
	t.Parallel()
	_, o := database(t)
	s := newStore(t, o)
	ctx := t.Context()
	if n, err := s.Highest(ctx, 1, 1); n != 0 || err != nil {
		t.Errorf("an empty database has batch %d (%v)", n, err)
	}
	for _, n := range []uint64{7, 1_798_279_200_000} {
		if err := s.Prepare(batch(n, 100, ten))(ctx, false); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		collector uint16
		from      uint64
		highest   uint64
		has       bool
	}{{1, 1, 1_798_279_200_000, true}, {1, 1_798_279_200_000, 1_798_279_200_000, true}, {1, 1_798_279_200_001, 0, false}, {2, 1, 0, false}} {
		highest, err := s.Highest(ctx, c.collector, c.from)
		if err != nil || highest != c.highest {
			t.Errorf("collector %d from %d: the highest is %d (%v), want %d", c.collector, c.from, highest, err, c.highest)
		}
		if has, err := s.Has(ctx, c.collector, c.from); err != nil || has != c.has {
			t.Errorf("collector %d has batch %d: %v (%v), want %v", c.collector, c.from, has, err, c.has)
		}
	}
}

// Two collectors number their batches each for itself, and write to one database.
func TestTwoCollectors(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	s := newStore(t, o)
	var all []model.Flow
	for _, collector := range []uint16{1, 2} {
		b := batch(uint64(collector), 5_000, midnight)
		b.Number, b.Collector = 7, collector
		all = append(all, b.Flows...)
		for range 2 {
			if err := s.Prepare(b)(t.Context(), true); err != nil {
				t.Fatal(err)
			}
		}
	}
	checkRecords(t, db, all)
	checkSummaries(t, db)
}

// R-11: four times, and every other field, arrive as they were.
func TestARecordKeepsItsFields(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	b := batch(1, 1, ten)
	f := &b.Flows[0]
	f.Mark, f.Leaving, f.Tags, f.App, f.ClockShift = model.Kept, true, []uint32{100, 105}, "ms-teams", -90_500
	if err := newStore(t, o).Prepare(b)(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	got := testdb.Text(t, db, `SELECT toString(tuple(router, domain, collector, batch, toUnixTimestamp64Milli(start), toUnixTimestamp64Milli(end), toUnixTimestamp64Milli(exported),
		toUnixTimestamp64Milli(received), toUnixTimestamp(stored), clock_shift, src_port, dst_port, src_range, dst_range, src_site, dst_site, src_scope, dst_scope, src_class, dst_class,
		src_as, dst_as, ip_version, protocol, tcp_flags, dscp, vrf, bytes, packets, in_if, out_if, in_role, category, rule, router_app, initiator, tags, mark, leaving, settings)) AS n FROM flow`)
	s, d := f.SrcFacts, f.DstFacts
	want := fmt.Sprintf("(%d,%d,1,1,%d,%d,%d,%d,%d,-90500,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,4,6,%d,%d,%d,%d,%d,%d,%d,2,%d,101,'ms-teams',%d,[100,105],2,1,57)",
		f.Router, f.Domain, f.Start, f.End, f.Exported, f.Received, ten.Unix(), f.SrcPort, f.DstPort, s.Range, d.Range, s.Site, d.Site, s.Scope, d.Scope, s.Class, d.Class,
		s.AS, d.AS, f.TCPFlags, f.DSCP, f.VRF, f.Bytes, f.Packets, f.InIf, f.OutIf, f.Category, f.Initiator)
	if got != want {
		t.Errorf("the record is\n%s\nwant\n%s", got, want)
	}
	if got, want := testdb.Text(t, db, "SELECT IPv6NumToString(src_addr) AS n FROM flow"), "::ffff:"+f.Src.String(); got != want {
		t.Errorf("the source is %s, want %s", got, want)
	}
}

// A minute that is sent again replaces itself, and of two rows in one batch the later one stays.
func TestAMeasureReplacesItself(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	s := newStore(t, o)
	minute := func(reporting bool, share float32) model.Health {
		at := ten.Unix()
		return model.Health{Collector: model.CollectorMinute{Time: at, Name: "flo1", Records: 5, LimitBy: "max_size", LimitBytes: 90, LimitUsed: 80, RecordBytes: 50, SummaryBytes: 30, RecordDays: 4},
			Routers:    []model.RouterMinute{{Time: at, Router: 100, Site: 100, Reporting: reporting, Records: 5, ClockMs: -3}},
			Coverage:   []model.CoverageMinute{{Time: at, Site: 100, Direction: model.Out, Expected: 1, Reporting: 1, Share: share}},
			Senders:    []model.Sender{{Time: at, Address: madeup.Flows(1, 1, ten)[0].Src, Format: "ipfix", Packets: 3}},
			States:     []model.RouterState{{Router: 100, Format: "ipfix", Last: ten}},
			Events:     []model.RouterEvent{{Time: at, Router: 100, Kind: model.EventSilent, Detail: "silent"}},
			Interfaces: []model.RouterInterface{{Time: at, Router: 100, Index: 3, Name: "Te0/0/3"}}}
	}
	for i, health := range [][]model.Health{{minute(true, 1)}, {minute(true, 1), minute(false, 0)}, {minute(true, 1), minute(false, 0)}} {
		if err := s.Prepare(&spool.Batch{Number: uint64(i + 1), Collector: 1, Health: health})(t.Context(), false); err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range []string{"collector_1m", "router_1m", "coverage_1m", "sender_1m", "router_state", "router_event", "router_interface"} {
		if n := count(t, db, "SELECT count() AS n FROM "+table+" FINAL"); n != 1 {
			t.Errorf("%s has %d rows, want 1", table, n)
		}
	}
	if got := testdb.Text(t, db, "SELECT concat(toString(reporting), ' ', toString(share)) AS n FROM router_1m AS r FINAL, (SELECT share FROM coverage_1m FINAL) AS c"); got != "false 0" {
		t.Errorf("the correction is %q, want the later row", got)
	}
	if got := testdb.Text(t, db, "SELECT toString(tuple(limit_by, limit_bytes, limit_used, record_bytes, summary_bytes, record_days)) AS n FROM collector_1m FINAL"); got != "('max_size',90,80,50,30,4)" {
		t.Errorf("the limit of the disk is %s", got)
	}
}

func TestCounters(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	seven := uint64(7)
	c := []model.InterfaceCounters{{Time: ten.Unix(), Router: 100, Index: 3, Seconds: 300, InBytes: &seven, Source: "snmp"}}
	s := newStore(t, o)
	for range 2 {
		if err := s.PutCounters(t.Context(), c); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.PutCounters(t.Context(), nil); err != nil {
		t.Error(err)
	}
	if got := testdb.Text(t, db, "SELECT toString(tuple(router, interface, seconds, in_bytes, out_bytes, source)) AS n FROM interface_counter FINAL"); got != "(100,3,300,7,NULL,'snmp')" {
		t.Errorf("the counters are %s", got)
	}
}

// The measures of a batch have a name too, so that Begin finds an insert whose answer was lost.
func TestEveryInsertHasAName(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	b := batch(1, 1_000, ten)
	b.Health = []model.Health{health(0)}
	if err := newStore(t, o).Prepare(b)(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if err := execute(t, db, "SYSTEM FLUSH LOGS query_log"); err != nil {
		t.Fatal(err)
	}
	const inserts = "SELECT count() AS n FROM system.query_log WHERE current_database = currentDatabase() AND type = 'QueryFinish' AND query_kind = 'Insert' AND query NOT LIKE '%migration%' AND query NOT LIKE '%FROM removed_day%'" // both are of the start
	all := count(t, db, inserts)
	if named := count(t, db, inserts+" AND startsWith(query_id, 'flod-"+o.Database+"-1-')"); named != all || named < 13 {
		t.Errorf("%d of %d inserts have a name, want all, and 13 or more", named, all)
	}
}

// flo-worker wrote the coverage of a minute again. A replay must not put the old one back.
func TestAReplayLeavesCorrectedCoverage(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	so := spoolOptions(t.TempDir(), newStore(t, o))
	s, err := spool.Open(t.Context(), so)
	if err != nil {
		t.Fatal(err)
	}
	stop := runSpool(t, s)
	for minute := range 2 {
		h := model.Health{Collector: model.CollectorMinute{Time: ten.Unix()}}
		if minute == 0 {
			h.Coverage = []model.CoverageMinute{{Time: ten.Unix(), Site: 100, Direction: model.Out}}
		}
		if err := s.PutHealth(t.Context(), h); err != nil {
			t.Fatal(err)
		}
		if err := s.Put(t.Context(), madeup.Flows(uint64(minute), 100, ten)); err != nil {
			t.Fatal(err)
		}
		if err := s.Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	coverage := func() string {
		return testdb.Text(t, db, "SELECT concat(toString(expected), ' expected, share ', toString(share)) AS n FROM coverage_1m FINAL")
	}
	if got := coverage(); got != "0 expected, share 0" {
		t.Fatalf("flod wrote %q", got)
	}
	if err := execute(t, db, "INSERT INTO coverage_1m (time, site, direction, collector, expected, reporting, share) VALUES ('2026-12-26 10:00:00', 100, 2, 1, 1, 1, 1)"); err != nil {
		t.Fatal(err)
	}
	if err := s.Replay(t.Context(), so.Clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	stop()
	if got := coverage(); got != "1 expected, share 1" {
		t.Errorf("after a replay the coverage is %q", got)
	}
}

// The settings change between two tries. The lists of providers are in the batch, so every table gets the same ones.
func TestAProviderThatGoes(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	settings := providers()
	db2 := &dies{Store: newStore(t, o), after: "outside_5m"}
	so := spoolOptions(t.TempDir(), db2)
	so.Settings = settings
	s, err := spool.Open(t.Context(), so)
	if err != nil {
		t.Fatal(err)
	}
	flows := madeup.Flows(1, 5_000, ten)
	if err := s.Put(t.Context(), flows); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	db2.died = cancel
	if err := s.Run(ctx); err != nil {
		t.Fatal(err)
	}
	so.Settings, so.Databases = fake.Settings{S: new(model.Settings)}, []spool.Database{newStore(t, o)}
	if s, err = spool.Open(t.Context(), so); err != nil {
		t.Fatal(err)
	}
	stop := runSpool(t, s)
	if err := s.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	stop()
	checkRecords(t, db, flows)
	checkSummaries(t, db)
}

// dies stores one table of its first batch, and then no more.
type dies struct {
	*Store
	after string
	died  func()
}

func (d *dies) Prepare(b *spool.Batch) func(context.Context, bool) error {
	return func(ctx context.Context, _ bool) error {
		defer d.died()
		db, err := d.db(ctx)
		if err != nil {
			return err
		}
		for _, p := range slices.Concat(pieces(b)...) {
			if p.table.name == d.after {
				err = errors.Join(err, d.send(ctx, db, b, p, false))
			}
		}
		return errors.Join(err, errors.New("the writer died"))
	}
}
