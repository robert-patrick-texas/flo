package chstore

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

func partitionsOf(t *testing.T, db *chpool.Pool, table string) string {
	t.Helper()
	return testdb.Text(t, db, "SELECT arrayStringConcat(arraySort(groupUniqArray(partition)), ' ') AS n FROM system.parts WHERE database = currentDatabase() AND active AND table = '"+table+"'")
}

func TestTidy(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	keep := Keep{Flows: 2, Minutes: 3, Hours: 40, RangeHours: 10, Health: 60, DiskPercent: 100}
	o.Keep = func() Keep { return keep }
	clock := o.Clock.(*model.TestClock)
	s := newStore(t, o)
	s.least = 0
	for i, day := range []int{0, 1, 2, 3, 4, 45, 100} { // days ago
		b := batch(uint64(100-i), 2_000, ten.AddDate(0, 0, -day))
		b.Health = []model.Health{{Collector: model.CollectorMinute{Time: ten.AddDate(0, 0, -day).Unix()}}}
		if err := s.Prepare(b)(t.Context(), false); err != nil {
			t.Fatal(err)
		}
	}
	clock.Set(ten)
	if d, err := s.Tidy(t.Context()); err != nil || int(d.Days) != keep.Flows {
		t.Fatalf("flo keeps %d days of flow records (%v), and %d are wanted", d.Days, err, keep.Flows)
	}
	days := func(table string) string { return partitionsOf(t, db, table) }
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
		says string // of the note
	}{{true, "20261225 20261226", "2026-12-24"}, {false, "20261225 20261226", ""}, {true, "20261226", "2026-12-25"}, {true, "20261226", "remove nothing more"}} {
		if c.wait {
			clock.Add(earlyEvery)
		}
		disk, err := s.Tidy(t.Context())
		if err != nil || disk.All == 0 || disk.Used == 0 {
			t.Fatalf("the disk is %+v (%v)", disk, err)
		}
		if got, notes := days("flow"), strings.Join(disk.Notes, " "); got != c.left || (notes == "") != (c.says == "") || !strings.Contains(notes, c.says) {
			t.Errorf("a full disk leaves %q and says %q, want %q and %q", got, disk.Notes, c.left, c.says)
		}
	}
	if got := days("interface_1m"); got != "20261223 20261224 20261225 20261226" {
		t.Errorf("a full disk took a summary: %q stays", got)
	}
}

func TestTheRightsOfFlod(t *testing.T) {
	t.Parallel()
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
	do("GRANT CREATE DATABASE, CREATE TABLE, SELECT, INSERT, ALTER, TRUNCATE ON " + o.Database + ".* TO " + user)
	for _, r := range Rights {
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
	lately(t, s)
	if err := s.Begin(t.Context(), 1); err != nil {
		t.Error(err)
	}
	if n, err := s.Highest(t.Context(), 1, 1); n != 3 || err != nil {
		t.Errorf("the highest batch is %d (%v)", n, err)
	}
	disk, err := s.Tidy(t.Context())
	if got := partitionsOf(t, db, "flow"); err != nil || disk.All == 0 || got != "20261225" {
		t.Errorf("after a clean-up the disk is %+v (%v), and %s stays", disk, err, got)
	}
	full := true
	if err := s.makeRoom(t.Context(), db, func() error { return fullOnce(&full) }); err != nil {
		t.Error(err)
	}
}

// lately stores a few flows of the two days before, as a flod that runs does. Without them no age counts.
func lately(t *testing.T, s *Store) {
	t.Helper()
	for i := range 2 {
		if err := s.Prepare(batch(uint64(i+2), 10, ten.AddDate(0, 0, i-2)))(t.Context(), false); err != nil {
			t.Fatal(err)
		}
	}
}

// fullOnce is a step that a full disk refuses the first time.
func fullOnce(full *bool) error {
	if *full {
		*full = false
		return fmt.Errorf("a step: %w", &ch.Exception{Code: proto.ErrNotEnoughSpace, Message: "Cannot reserve 1.00 MiB, not enough space"})
	}
	return nil
}

// The clock of the server is ahead. By it every flow is too old, and so is all history: nothing goes, and flo says why. Once
// the clock is right again, what is too old goes.
func TestAClockThatIsAheadRemovesNothing(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	clock := o.Clock.(*model.TestClock)
	s := newStore(t, o)
	for i, day := range []int{20, 2, 1, 0} {
		if err := s.Prepare(batch(uint64(i+1), 1_000, ten.AddDate(0, 0, -day)))(t.Context(), false); err != nil {
			t.Fatal(err)
		}
	}
	for _, months := range []int{2, 36} {
		clock.Set(ten.AddDate(0, months, 0))
		if err := s.Prepare(batch(uint64(100+months), 1_000, clock.Now()))(t.Context(), false); err != nil { // flows go on
			t.Fatal(err)
		}
		disk, err := s.Tidy(t.Context())
		if err != nil || len(disk.Notes) != 1 || !strings.Contains(disk.Notes[0], "the clock of this server may be wrong") {
			t.Errorf("%d months ahead: flo says %q (%v)", months, disk.Notes, err)
		}
		if got := partitionsOf(t, db, "flow"); !strings.HasPrefix(got, "20261206 20261224 20261225 20261226 ") {
			t.Errorf("%d months ahead: %s stays", months, got)
		}
		if got := partitionsOf(t, db, "site_pair_1h"); !strings.HasPrefix(got, "202612 ") {
			t.Errorf("%d months ahead: %s stays of the hours", months, got)
		}
	}
	clock.Set(ten)
	disk, err := s.Tidy(t.Context())
	if got := partitionsOf(t, db, "flow"); err != nil || len(disk.Notes) > 0 || !strings.HasPrefix(got, "20261224 20261225 20261226 ") {
		t.Errorf("with the clock right again %s stays, and flo says %q (%v)", got, disk.Notes, err)
	}
}

// The routers have moved away, and the clock is right. Old data stays, so flo must not blame the clock alone.
func TestNoFlowsRemoveNothing(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	s := newStore(t, o)
	for i := range 3 {
		if err := s.Prepare(batch(uint64(i+1), 100, ten.AddDate(0, 0, i-2)))(t.Context(), false); err != nil {
			t.Fatal(err)
		}
	}
	o.Clock.(*model.TestClock).Set(ten.AddDate(0, 0, 40))
	disk, err := s.Tidy(t.Context())
	if got := partitionsOf(t, db, "flow"); err != nil || got != "20261224 20261225 20261226" || len(disk.Notes) != 1 || !strings.Contains(disk.Notes[0], "No router sent any, or the clock") {
		t.Errorf("without new flows %s stays, and flo says %q (%v)", got, disk.Notes, err)
	}
}

// ClickHouse cannot even remove data while its disk is full. So flo keeps some space, gives it up then, and takes it again.
func TestTheReserveGoesFirst(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	s := newStore(t, o)
	rows := func() uint64 { return count(t, db, "SELECT count() AS n FROM reserve") }
	tidy := func() {
		t.Helper()
		if _, err := s.Tidy(t.Context()); err != nil || rows() != reserveMB {
			t.Fatalf("the reserve has %d MB (%v)", rows(), err)
		}
	}
	tidy()
	full, left := true, uint64(0)
	err := s.makeRoom(t.Context(), db, func() error {
		left = rows()
		return fullOnce(&full)
	})
	if err != nil || left != 0 {
		t.Errorf("the second try had %d MB of the reserve still there (%v)", left, err)
	}
	tidy()
	err = s.makeRoom(t.Context(), db, func() error { again := true; return fullOnce(&again) })
	if err == nil || !strings.Contains(err.Error(), "Remove other files from it") {
		t.Errorf("a disk that stays full says %v", err)
	}
}

// week stores the flows of each of the last days, and gives a store that finds its disk too full.
func week(t *testing.T, o *Options, days int) *Store {
	t.Helper()
	keep := keepAll()
	keep.DiskPercent = 0
	o.Keep = func() Keep { return keep }
	s := newStore(t, *o)
	s.least = 0
	for i := range days {
		if err := s.Prepare(batch(uint64(i+1), 1_000, ten.AddDate(0, 0, i+1-days)))(t.Context(), false); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// flod starts again and again while the disk is too full. That takes one day, and not one with each start.
func TestAStartTakesNoOtherDay(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	week(t, &o, 4)
	for range 5 {
		s := newStore(t, o)
		s.least = 0
		if _, err := s.Tidy(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if got := partitionsOf(t, db, "flow"); got != "20261224 20261225 20261226" {
		t.Errorf("after 5 starts these days are left: %s", got)
	}
}

// Late flows of a day that went early would look like the whole day.
func TestARemovedDayStaysAway(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	s := week(t, &o, 2)
	if disk, err := s.Tidy(t.Context()); err != nil || len(disk.Notes) != 1 || !strings.Contains(disk.Notes[0], "2026-12-25") {
		t.Fatalf("a full disk says %q (%v)", disk.Notes, err)
	}
	if err := s.Prepare(batch(9, 10, ten.AddDate(0, 0, -1)))(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Tidy(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := partitionsOf(t, db, "flow"); got != "20261226" {
		t.Errorf("these days are left: %s", got)
	}
	if got := testdb.Text(t, db, "SELECT arrayStringConcat([toString(table), toString(partition), toString(until), toString(removed), toString(why)], ', ') AS n FROM removed_part FINAL"); got != "flow, 20261225, 2026-12-26 00:00:00, 2026-12-26 10:00:00, limit" {
		t.Errorf("the table removed_part says %q", got)
	}
	if n := count(t, db, "SELECT count() AS n FROM removed_day"); n != 0 {
		t.Errorf("the table removed_day got %d rows", n)
	}
}

// Other files fill the disk. To remove the flow records would take the history and give back nothing.
func TestOthersFillTheDisk(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	s := week(t, &o, 3)
	s.least = leastShare
	disk, err := s.Tidy(t.Context())
	if err != nil || len(disk.Notes) != 1 || !strings.Contains(disk.Notes[0], "removes nothing early") {
		t.Errorf("a disk that others fill gives %q (%v)", disk.Notes, err)
	}
	if got := partitionsOf(t, db, "flow"); got != "20261224 20261225 20261226" {
		t.Errorf("these days are left: %s", got)
	}
	keep := o.Keep() // flo itself takes too much as well, by its own limit
	keep.MaxSize = 1
	s.o.Keep = func() Keep { return keep }
	disk, err = s.Tidy(t.Context())
	if got := partitionsOf(t, db, "flow"); err != nil || len(disk.Notes) != 1 || !strings.Contains(disk.Notes[0], "larger than retention.max_size") || got != "20261225 20261226" {
		t.Errorf("over its own limit too, flo says %q (%v), and %s stays", disk.Notes, err, got)
	}
}

// ClickHouse refuses to remove a partition above 50 GB, unless the statement says otherwise. And one that it refuses all
// the same stops neither the others nor the look at the disk.
func TestTidyGoesOn(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	user := o.Database
	for _, sql := range []string{
		"CREATE USER " + user + " SETTINGS max_partition_size_to_drop = 1",
		"GRANT CREATE DATABASE, CREATE TABLE, SELECT, INSERT, ALTER, TRUNCATE ON " + o.Database + ".* TO " + user,
		"GRANT " + strings.Join(Rights, ", ") + " TO " + user,
		"REVOKE ALTER DELETE ON " + o.Database + ".flow FROM " + user,
	} {
		if err := execute(t, db, sql); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		if err := execute(t, db, "DROP USER "+user); err != nil {
			t.Error(err)
		}
	}()
	o.User = user
	keep := keepAll()
	keep.Flows, keep.Minutes = 1, 1
	o.Keep = func() Keep { return keep }
	s := newStore(t, o)
	if err := s.Prepare(batch(1, 1_000, ten.AddDate(0, 0, -5)))(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	lately(t, s)
	disk, err := s.Tidy(t.Context())
	if err == nil || !strings.Contains(err.Error(), "of flow cannot be removed") || strings.Contains(err.Error(), "host_5m") {
		t.Errorf("the clean-up says %v", err)
	}
	if disk.All == 0 {
		t.Error("after an error nobody looked at the disk")
	}
	if got := partitionsOf(t, db, "flow") + "/" + partitionsOf(t, db, "interface_1m") + partitionsOf(t, db, "host_5m"); got != "20261221 20261224 20261225/2026122520261225" {
		t.Errorf("these partitions are left: %s", got)
	}
}

// The clock of flod was a year ahead for a minute. What it said of a router then must not win over what comes later.
func TestTheStateOfAClockThatWasAhead(t *testing.T) {
	t.Parallel()
	db, o := database(t)
	s := newStore(t, o)
	put := func(n uint64, at time.Time, active int64, name string) {
		h := model.Health{Collector: model.CollectorMinute{Time: at.Unix()}, States: []model.RouterState{{Router: 100, Last: at, ActiveMs: active}},
			Interfaces: []model.RouterInterface{{Time: at.Unix(), Router: 100, Index: 3, Name: name}}}
		if err := s.Prepare(&spool.Batch{Number: n, Collector: 1, Health: []model.Health{h}})(t.Context(), false); err != nil {
			t.Fatal(err)
		}
	}
	put(1, ten.AddDate(1, 0, 0), 60_000, "Te0/0/3")
	put(2, ten, 1_800_000, "Te0/0/9")
	o.Clock.(*model.TestClock).Set(ten)
	if _, err := s.Tidy(t.Context()); err != nil {
		t.Fatal(err)
	}
	put(3, ten.Add(5*time.Minute), 1_800_000, "Te0/0/9")
	if got := testdb.Text(t, db, "SELECT toString(JSONExtractInt(state, 'active_ms')) AS n FROM router_state FINAL"); got != "1800000" {
		t.Errorf("the active timeout is %s", got)
	}
	if got := testdb.Text(t, db, "SELECT argMax(name, time) AS n FROM router_interface FINAL"); got != "Te0/0/9" {
		t.Errorf("the name of the interface is %s", got)
	}
}
