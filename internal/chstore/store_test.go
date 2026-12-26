package chstore

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/spread/madeup"
)

// midnight splits each batch over two days and two months, so that each table gets two inserts.
var midnight = time.Date(2027, 1, 1, 0, 0, 1, 0, time.UTC)

func batch(number uint64, n int, at time.Time) *spool.Batch {
	return &spool.Batch{Number: number, Collector: 1, Flows: madeup.Flows(number, n, at)}
}

func TestSummariesEqualTheRecords(t *testing.T) {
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
		for _, pieces := range dies.pieces(b) {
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

// An insert makes one part, also with the largest batch that the options allow. So it is stored whole or not at all.
func TestAnInsertIsOnePart(t *testing.T) {
	db, o := database(t)
	s := newStore(t, o)
	flows := madeup.Flows(1, 250_000, ten)
	for len(flows) < 1_000_000 {
		flows = append(flows, flows[:250_000]...)
	}
	if err := s.Prepare(&spool.Batch{Number: 1, Collector: 1, Flows: flows})(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		sql := fmt.Sprintf("SELECT max(c) AS n FROM (SELECT count() AS c FROM system.part_log WHERE database = currentDatabase() AND table = '%s' AND event_type = 'NewPart' GROUP BY partition_id)", table.name)
		if err := execute(t, db, "SYSTEM FLUSH LOGS part_log"); err != nil {
			t.Fatal(err)
		}
		if n := count(t, db, sql); n != 1 {
			t.Errorf("an insert into %s made %d parts", table.name, n)
		}
	}
}

// The spool counts a batch as stored when the server answers. So the server must have it on disk by then.
func TestEveryTableOfABatchIsFlushed(t *testing.T) {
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
	db, o := database(t)
	b := batch(1, 1, ten)
	f := &b.Flows[0]
	f.Mark, f.Tags, f.App, f.ClockShift = model.Kept, []uint32{100, 105}, "ms-teams", -90_500
	if err := newStore(t, o).Prepare(b)(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	got := text(t, db, `SELECT toString(tuple(router, domain, collector, batch, toUnixTimestamp64Milli(start), toUnixTimestamp64Milli(end), toUnixTimestamp64Milli(exported),
		toUnixTimestamp64Milli(received), toUnixTimestamp(stored), clock_shift, src_port, dst_port, src_range, dst_range, src_site, dst_site, src_scope, dst_scope, src_class, dst_class,
		src_as, dst_as, ip_version, protocol, tcp_flags, dscp, vrf, bytes, packets, in_if, out_if, in_role, category, rule, router_app, initiator, tags, mark, settings)) AS n FROM flow`)
	s, d := f.SrcFacts, f.DstFacts
	want := fmt.Sprintf("(%d,%d,1,1,%d,%d,%d,%d,%d,-90500,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,4,6,%d,%d,%d,%d,%d,%d,%d,2,%d,101,'ms-teams',%d,[100,105],2,57)",
		f.Router, f.Domain, f.Start, f.End, f.Exported, f.Received, ten.Unix(), f.SrcPort, f.DstPort, s.Range, d.Range, s.Site, d.Site, s.Scope, d.Scope, s.Class, d.Class,
		s.AS, d.AS, f.TCPFlags, f.DSCP, f.VRF, f.Bytes, f.Packets, f.InIf, f.OutIf, f.Category, f.Initiator)
	if got != want {
		t.Errorf("the record is\n%s\nwant\n%s", got, want)
	}
	if got, want := text(t, db, "SELECT IPv6NumToString(src_addr) AS n FROM flow"), "::ffff:"+f.Src.String(); got != want {
		t.Errorf("the source is %s, want %s", got, want)
	}
}

// A minute that is sent again replaces itself, and of two rows in one batch the later one stays.
func TestAMeasureReplacesItself(t *testing.T) {
	db, o := database(t)
	s := newStore(t, o)
	minute := func(reporting bool, share float32) model.Health {
		at := ten.Unix()
		return model.Health{Collector: model.CollectorMinute{Time: at, Name: "flo1", Records: 5},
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
	if got := text(t, db, "SELECT concat(toString(reporting), ' ', toString(share)) AS n FROM router_1m AS r FINAL, (SELECT share FROM coverage_1m FINAL) AS c"); got != "false 0" {
		t.Errorf("the correction is %q, want the later row", got)
	}
}

func TestCounters(t *testing.T) {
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
	if got := text(t, db, "SELECT toString(tuple(router, interface, seconds, in_bytes, out_bytes, source)) AS n FROM interface_counter FINAL"); got != "(100,3,300,7,NULL,'snmp')" {
		t.Errorf("the counters are %s", got)
	}
}

func TestTidy(t *testing.T) {
	db, o := database(t)
	keep := Keep{Flows: 2, Minutes: 3, Hours: 40, RangeHours: 10, Health: 60, DiskPercent: 100}
	o.Keep = func() Keep { return keep }
	clock := o.Clock.(*model.TestClock)
	s := newStore(t, o)
	for i, day := range []int{0, 1, 2, 3, 4, 45, 100} { // days ago
		b := batch(uint64(100-i), 2_000, ten.AddDate(0, 0, -day))
		b.Health = []model.Health{{Collector: model.CollectorMinute{Time: ten.AddDate(0, 0, -day).Unix()}}}
		if err := s.Prepare(b)(t.Context(), false); err != nil {
			t.Fatal(err)
		}
	}
	clock.Set(ten)
	if _, err := s.Tidy(t.Context()); err != nil {
		t.Fatal(err)
	}
	days := func(table string) string {
		return text(t, db, "SELECT arrayStringConcat(arraySort(groupUniqArray(partition)), ' ') AS n FROM system.parts WHERE database = currentDatabase() AND active AND table = '"+table+"'")
	}
	for table, want := range map[string]string{
		"flow": "20261224 20261225 20261226", "interface_1m": "20261223 20261224 20261225 20261226", "host_5m": "20261223 20261224 20261225 20261226",
		"site_pair_1h": "202611 202612", "range_pair_1h": "202612", "collector_1m": "202611 202612",
	} {
		if got := days(table); got != want {
			t.Errorf("%s keeps %q, want %q", table, got, want)
		}
	}
	keep.DiskPercent = 0 // so the disk is too full
	for _, c := range []struct {
		wait bool // since the last day that went early
		left string
	}{{true, "20261225 20261226"}, {false, "20261225 20261226"}, {true, "20261226"}, {true, "20261226"}} {
		if c.wait {
			s.early = time.Time{}
		}
		before := days("flow")
		disk, err := s.Tidy(t.Context())
		if err != nil || disk.All == 0 || disk.Used == 0 {
			t.Fatalf("the disk is %+v (%v)", disk, err)
		}
		if got := days("flow"); got != c.left || (len(disk.Early) > 0) != (got != before) {
			t.Errorf("a full disk leaves %q and says %q, want %q", got, disk.Early, c.left)
		}
	}
	if got := days("interface_1m"); got != "20261223 20261224 20261225 20261226" {
		t.Errorf("a full disk took a summary: %q stays", got)
	}
}

// rights are what the user of flod and flo-worker needs beside those on its own database. flo setup gives them.
var rights = []string{"SELECT ON system.parts", "SELECT ON system.disks", "SELECT ON system.processes"}

func TestTheRightsOfFlod(t *testing.T) {
	db, o := database(t)
	user := o.Database // each test has a name of its own, and flo_test_ begins it
	do := func(sql string) {
		t.Helper()
		if err := execute(t, db, sql); err != nil {
			t.Fatal(err)
		}
	}
	do("CREATE USER " + user)
	defer do("DROP USER " + user)
	do("GRANT CREATE DATABASE, CREATE TABLE, SELECT, INSERT, ALTER ON " + o.Database + ".* TO " + user)
	for _, r := range rights {
		do("GRANT " + r + " TO " + user)
	}
	o.User = user
	keep := keepAll()
	keep.Flows, keep.DiskPercent = 1, 0
	o.Keep = func() Keep { return keep }
	s := newStore(t, o)
	b := batch(1, 1_000, ten.AddDate(0, 0, -5))
	b.Health = []model.Health{health(0)}
	if err := s.Prepare(b)(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if err := s.Begin(t.Context(), 1); err != nil {
		t.Error(err)
	}
	if n, err := s.Highest(t.Context(), 1, 1); n != 1 || err != nil {
		t.Errorf("the highest batch is %d (%v)", n, err)
	}
	disk, err := s.Tidy(t.Context())
	if err != nil || disk.All == 0 || count(t, db, "SELECT count() AS n FROM flow") != 0 {
		t.Errorf("after a clean-up the disk is %+v (%v)", disk, err)
	}
}
