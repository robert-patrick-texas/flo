package chstore

import (
	"strings"
	"testing"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/model"
)

func partitionsOf(t *testing.T, db *chpool.Pool, table string) string {
	t.Helper()
	return text(t, db, "SELECT arrayStringConcat(arraySort(groupUniqArray(partition)), ' ') AS n FROM system.parts WHERE database = currentDatabase() AND active AND table = '"+table+"'")
}

func TestTidy(t *testing.T) {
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
	if _, err := s.Tidy(t.Context()); err != nil {
		t.Fatal(err)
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
	}{{true, "20261225 20261226"}, {false, "20261225 20261226"}, {true, "20261226"}, {true, "20261226"}} {
		if c.wait {
			clock.Add(earlyEvery)
		}
		before := days("flow")
		disk, err := s.Tidy(t.Context())
		if err != nil || disk.All == 0 || disk.Used == 0 {
			t.Fatalf("the disk is %+v (%v)", disk, err)
		}
		if got := days("flow"); got != c.left || (len(disk.Notes) > 0) != (got != before) {
			t.Errorf("a full disk leaves %q and says %q, want %q", got, disk.Notes, c.left)
		}
	}
	if got := days("interface_1m"); got != "20261223 20261224 20261225 20261226" {
		t.Errorf("a full disk took a summary: %q stays", got)
	}
}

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
	if got := text(t, db, "SELECT concat(toString(day), ' ', toString(removed), ' ', toString(disk_percent > 0)) AS n FROM removed_day FINAL"); got != "2026-12-25 2026-12-26 10:00:00 1" {
		t.Errorf("the table removed_day says %q", got)
	}
}

// Other files fill the disk. To remove the flow records would take the history and give back nothing.
func TestOthersFillTheDisk(t *testing.T) {
	db, o := database(t)
	s := week(t, &o, 3)
	s.least = leastShare
	disk, err := s.Tidy(t.Context())
	if err != nil || len(disk.Notes) != 1 || !strings.Contains(disk.Notes[0], "removes none") {
		t.Errorf("a disk that others fill gives %q (%v)", disk.Notes, err)
	}
	if got := partitionsOf(t, db, "flow"); got != "20261224 20261225 20261226" {
		t.Errorf("these days are left: %s", got)
	}
}

// ClickHouse refuses to remove a partition above 50 GB, unless the statement says otherwise. And one that it refuses all
// the same stops neither the others nor the look at the disk.
func TestTidyGoesOn(t *testing.T) {
	db, o := database(t)
	user := o.Database
	for _, sql := range []string{
		"CREATE USER " + user + " SETTINGS max_partition_size_to_drop = 1",
		"GRANT CREATE DATABASE, CREATE TABLE, SELECT, INSERT, ALTER ON " + o.Database + ".* TO " + user,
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
	disk, err := s.Tidy(t.Context())
	if err == nil || !strings.Contains(err.Error(), "of flow cannot be removed") || strings.Contains(err.Error(), "host_5m") {
		t.Errorf("the clean-up says %v", err)
	}
	if disk.All == 0 {
		t.Error("after an error nobody looked at the disk")
	}
	if got := partitionsOf(t, db, "flow") + "/" + partitionsOf(t, db, "interface_1m") + partitionsOf(t, db, "host_5m"); got != "20261221/" {
		t.Errorf("these partitions are left: %s", got)
	}
}
