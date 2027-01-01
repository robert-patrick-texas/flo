package chstore

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// old stores flows of some days, each so many days before the day of now, and the measures of a minute. The oldest one comes first.
func old(t *testing.T, s *Store, ago ...int) {
	t.Helper()
	for _, b := range stored(t, s, ago...) {
		byServer(t, s, b)
	}
}

// oldPairs is old with Host pairs too. A limit takes them before the flow records.
func oldPairs(t *testing.T, s *Store, ago ...int) {
	t.Helper()
	for _, b := range stored(t, s, ago...) {
		byServer(t, s, b)
		byPair(t, s, b)
	}
}

func stored(t *testing.T, s *Store, ago ...int) (out []*spool.Batch) {
	t.Helper()
	slices.Sort(ago)
	for i, day := range slices.Backward(ago) {
		b := batch(uint64(len(ago)-i), 1_000, ten.AddDate(0, 0, -day))
		b.Health = []model.Health{health(0)}
		b.Health[0].Collector.Time = ten.AddDate(0, 0, -day).Unix()
		testdb.Must(t, s.Prepare(b)(t.Context(), false))
		out = append(out, b)
	}
	return out
}

// long keeps all for years, so that only a limit removes anything.
func long() Keep {
	return Keep{Flows: 3000, Minutes: 3000, Hours: 3000, RangeHours: 3000, Health: 3000, Pairs: 3000, PairPercent: 100, DiskPercent: 100}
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

// Each limit alone removes the oldest day of the records, once, and nothing else. One of 0 GB removes nothing, and so does one that has space left.
func TestEachLimitRemovesTheOldestDay(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(*Keep)
		took bool
	}{
		"disk_percent":                    {func(k *Keep) { k.DiskPercent = 0 }, true},
		"disk_free":                       {func(k *Keep) { k.DiskFree = 1 << 62 }, true}, // the test makes it a little less than the disk
		"max_size":                        {func(k *Keep) { k.MaxSize = 1 }, true},
		"all three":                       {func(k *Keep) { k.DiskPercent, k.DiskFree, k.MaxSize = 95, 1<<30, 1 }, true},
		"no limit":                        {func(*Keep) {}, false},
		"space left":                      {func(k *Keep) { k.DiskPercent, k.DiskFree, k.MaxSize = 100, 1<<20, 1<<40 }, false},
		"more free space than a disk has": {func(k *Keep) { k.DiskFree = 1 << 63 }, false},
	} {
		t.Run(name, func(t *testing.T) {
			db, o := database(t)
			keep := long()
			c.set(&keep)
			if keep.DiskFree == 1<<62 {
				_, all, err := disk(t.Context(), db)
				testdb.Must(t, err)
				keep.DiskFree = all - 1
			}
			o.Keep = func() Keep { return keep }
			s := newStore(t, o)
			s.least = 0
			old(t, s, 40, 2, 1, 0)
			before := everything(t, db)
			for i := range 3 {
				d, err := s.Tidy(t.Context())
				testdb.Must(t, err)
				if want := map[bool]string{true: "flow 20261116"}[c.took]; strings.Join(gone(before, everything(t, db)), ", ") != want {
					t.Fatalf("after look %d these are gone: %v, want %q", i, gone(before, everything(t, db)), want)
				}
				if said := strings.Contains(strings.Join(d.Notes, " "), "the flow records of 2026-11-16 before their time"); said != (c.took && i == 0) {
					t.Errorf("look %d says %q", i, d.Notes)
				}
				if over := spool.Size(d.LimitUsed-d.LimitBytes) + " over the limit of " + spool.Size(d.LimitBytes) + "."; c.took && i == 0 && !strings.Contains(d.Notes[0], over) {
					t.Errorf("the note does not say %q: %q", over, d.Notes)
				}
				if keep.DiskFree == 1<<63 && !strings.Contains(strings.Join(d.Notes, " "), "does not count") {
					t.Errorf("a limit that no disk can keep gives %q", d.Notes)
				}
			}
		})
	}
}

// The order of removal: the records, the oldest day first, but for the newest one. After each one its Host pairs, but for the newest 2 days. Then the
// oldest part of the largest summary. One each ten minutes, and each is written down. In the end what always stays is there, and nothing else ever went.
func TestTheOrderOfRemoval(t *testing.T) {
	db, o := database(t)
	keep, clock := long(), o.Clock.(*model.TestClock)
	keep.MaxSize = 1
	o.Keep = func() Keep { return keep }
	s := newStore(t, o)
	oldPairs(t, s, 100, 70, 40, 9, 8, 7, 6, 2, 1, 0)
	records := count(t, db, "SELECT count() AS n FROM flow WHERE toYYYYMMDD(time) = 20261226")
	took := untilTheEnd(t, db, s, clock)
	var first []string
	for _, day := range []string{"20260917", "20261017", "20261116", "20261217", "20261218", "20261219", "20261220", "20261224", "20261225"} {
		first = append(first, "flow "+day, HostPairs+" "+day)
	}
	if first = first[:len(first)-1]; !slices.Equal(took[:len(first)], first) {
		t.Errorf("first these went: %s", took[:len(first)])
	}
	left := everything(t, db)
	for _, x := range tables[1:] {
		want := "202611 202612"
		if x.day {
			want = "20261219 20261220 20261224 20261225 20261226"
		}
		if x.name == HostPairs {
			want = "20261225 20261226"
		}
		if left[x.name] != want {
			t.Errorf("%s keeps %q, want %q", x.name, left[x.name], want)
		}
	}
	if got := count(t, db, "SELECT count() AS n FROM flow"); got != records || left["flow"] != "20261226" {
		t.Errorf("of the records %s stays, with %d of %d", left["flow"], got, records)
	}
	if left["collector_1m"] != "202609 202610 202611 202612" || left["coverage_1m"] == "" || left["router_1m"] == "" {
		t.Errorf("of the measures these stay: %q, %q and %q", left["collector_1m"], left["coverage_1m"], left["router_1m"])
	}
	written := strings.Split(testdb.Text(t, db, "SELECT concat(table, ' ', toString(partition)) AS n FROM removed_part FINAL"), "\n")
	slices.Sort(written)
	slices.Sort(took)
	if !slices.Equal(written, took) {
		t.Errorf("written down is %q, and %q went", written, took)
	}
}

// untilTheEnd lets a limit take one part each ten minutes until nothing more may go, and names each: "table partition". Of the summaries the
// largest one loses a part each time.
func untilTheEnd(t *testing.T, db *chpool.Pool, s *Store, clock *model.TestClock) (took []string) {
	t.Helper()
	for end := false; !end; clock.Add(earlyEvery) {
		sizes, _, err := partitions(t.Context(), db, "")
		testdb.Must(t, err)
		before := everything(t, db)
		d, err := s.Tidy(t.Context())
		if err != nil || len(d.Notes) != 1 {
			t.Fatalf("it says %q (%v)", d.Notes, err)
		}
		now := gone(before, everything(t, db))
		if end = strings.Contains(d.Notes[0], "can remove nothing more"); end != (len(now) == 0) || len(now) > 1 {
			t.Fatalf("%q went, and it says %q", now, d.Notes)
		}
		if end {
			return took
		}
		name, _, _ := strings.Cut(now[0], " ")
		for _, x := range tables[1:] {
			if name != "flow" && name != HostPairs && sizes.bytes(x.name) > sizes.bytes(name) && len(x.mayGo(sizes[x.name], ten)) > 0 {
				t.Errorf("%s went, and %s is larger", now[0], x.name)
			}
		}
		if says := map[string]string{"flow": "the flow records of", HostPairs: "the Host pairs of"}[name]; !strings.Contains(d.Notes[0], cmp.Or(says, SummaryName(name))) {
			t.Errorf("%s went, and it says %q", now[0], d.Notes)
		}
		took = append(took, now[0])
		if len(took) > 100 {
			t.Fatal("it does not end")
		}
		clock.Add(earlyEvery - time.Second)
		if _, err := s.Tidy(t.Context()); err != nil || len(gone(before, everything(t, db))) != 1 {
			t.Fatalf("within ten minutes %v are gone (%v)", gone(before, everything(t, db)), err)
		}
		clock.Add(time.Second - earlyEvery)
	}
	return took
}

// What comes late for a part of a summary that is gone goes with the next clean-up. The part of now never does, whatever stands in the list: it can
// only be there by a clock that was ahead. Nor does it go when it is over.
func TestWhatComesLateForASummary(t *testing.T) {
	db, o := database(t)
	o.Keep = long
	s := newStore(t, o)
	old(t, s, 40, 0)
	for _, x := range []struct {
		table     string
		partition uint32
	}{{"flow", 20261116}, {"host_5m", 20261116}, {"site_pair_1h", 202611}, {"flow", 20261226}, {"host_5m", 20261226}, {"site_pair_1h", 202612}} {
		testdb.Must(t, execute(t, db, fmt.Sprintf("INSERT INTO removed_part VALUES ('%s', %d, '%s', '2026-12-26 09:59:00', 'limit')", x.table, x.partition, named(x.table).end(x.partition).Format(time.DateTime))))
	}
	before := everything(t, db)
	for _, now := range []time.Time{ten, ten.AddDate(0, 0, 1), ten.AddDate(0, 0, 7)} {
		o.Clock.(*model.TestClock).Set(now)
		if _, err := s.Tidy(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(gone(before, everything(t, db)), ", "); got != "flow 20261116, host_5m 20261116, site_pair_1h 202611" {
			t.Errorf("at %s these are gone: %s", now, got)
		}
	}
}

// The clock of the server is a year ahead or behind while the disk is too full. A summary goes only by a clock that is right, and the day of now
// by neither clock.
func TestALimitAndAClockThatIsWrong(t *testing.T) {
	for _, years := range []int{1, -1} {
		db, o := database(t)
		keep, clock := long(), o.Clock.(*model.TestClock)
		keep.MaxSize = 1
		o.Keep = func() Keep { return keep }
		s := newStore(t, o)
		old(t, s, 70, 40, 2, 1, 0)
		clock.Set(ten.AddDate(years, 0, 0))
		testdb.Must(t, s.Prepare(batch(100, 1_000, clock.Now()))(t.Context(), false)) // flows go on
		before := everything(t, db)
		var says string
		for range 12 {
			d, err := s.Tidy(t.Context())
			testdb.Must(t, err)
			says = strings.Join(d.Notes, " ")
			clock.Add(earlyEvery)
		}
		took := gone(before, everything(t, db))
		want := 5 // the disk is full, so the records go in their order. The newest day stays
		if years < 0 {
			want = 0 // each day but one is still to come
		}
		if len(took) != want || slices.ContainsFunc(took, func(x string) bool { return !strings.HasPrefix(x, "flow ") }) {
			t.Errorf("%d years: %q went", years, took)
		}
		if years > 0 && !strings.Contains(says, "the clock of this server may be wrong") || years < 0 && !strings.Contains(says, "can remove nothing more") {
			t.Errorf("%d years: it says %q", years, says)
		}
		clock.Set(ten)
		testdb.Must(t, s.Prepare(batch(200, 1_000, ten))(t.Context(), false))
		if _, err := s.Tidy(t.Context()); err != nil || !strings.Contains(partitionsOf(t, db, "flow"), "20261226") {
			t.Errorf("%d years: with the clock right again the day of now is gone: %s stays (%v)", years, partitionsOf(t, db, "flow"), err)
		}
	}
}

// No router has sent for a week, and the disk is too full. The records go but for the newest day that there is. The summaries stay: nothing says
// that the clock is right.
func TestALimitAndNoFlowsForAWeek(t *testing.T) {
	db, o := database(t)
	keep := long()
	keep.MaxSize = 1
	o.Keep = func() Keep { return keep }
	s := newStore(t, o)
	old(t, s, 70, 9, 8, 7)
	clock, before := o.Clock.(*model.TestClock), everything(t, db)
	for range 6 {
		if _, err := s.Tidy(t.Context()); err != nil {
			t.Fatal(err)
		}
		clock.Add(earlyEvery)
	}
	if got := strings.Join(gone(before, everything(t, db)), ", "); got != "flow 20261017, flow 20261217, flow 20261218" {
		t.Errorf("these went: %s", got)
	}
}

// Nobody has shown the demo for a week, so it has no flows of the days before now. Its flows are made up: its summaries go all the same, before
// anything real does. What always stays is still there in the end.
func TestALimitAndADemoThatIsOff(t *testing.T) {
	db, o := database(t)
	keep := long()
	keep.MaxSize, keep.Apart = 1, 2
	o.Keep = func() Keep { return keep }
	s := newStore(t, o)
	oldPairs(t, s, 70, 9, 8, 7)
	untilTheEnd(t, db, s, o.Clock.(*model.TestClock))
	left := everything(t, db)
	for _, x := range tables {
		want := map[bool]string{true: "20261219", false: "202612"}[x.day]
		if x.name == HostPairs {
			want = "20261218 20261219"
		}
		if left[x.name] != want {
			t.Errorf("%s keeps %q, want %q", x.name, left[x.name], want)
		}
	}
}

// At midnight a day goes by its age, and the disk gets its space a moment later. Until the next look no limit takes another one.
func TestADayThatIsTooOldMakesTheSpace(t *testing.T) {
	db, o := database(t)
	keep := long()
	keep.Flows, keep.MaxSize = 3, 1
	o.Keep = func() Keep { return keep }
	s := newStore(t, o)
	old(t, s, 5, 3, 2, 1, 0)
	for _, want := range []string{"20261223 20261224 20261225 20261226", "20261224 20261225 20261226", "20261224 20261225 20261226"} {
		if _, err := s.Tidy(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := partitionsOf(t, db, "flow"); got != want {
			t.Errorf("%s stays, want %s", got, want)
		}
	}
}

// ClickHouse fails between the two steps of a removal. The part is written down and still there. The next clean-up takes it, at once and also after
// a start of flod, and no other one.
func TestAStopBetweenWrittenAndGone(t *testing.T) {
	db, o := database(t)
	user := o.Database
	for _, sql := range []string{
		"CREATE USER " + user, "GRANT ALL ON " + o.Database + ".* TO " + user, "GRANT " + strings.Join(Rights, ", ") + " TO " + user,
		"REVOKE ALTER DELETE ON " + o.Database + ".flow FROM " + user,
	} {
		testdb.Must(t, execute(t, db, sql))
	}
	defer func() { testdb.Must(t, execute(t, db, "DROP USER "+user)) }()
	keep := long()
	keep.MaxSize = 1
	o.User, o.Keep = user, func() Keep { return keep }
	s := newStore(t, o)
	old(t, s, 3, 2, 1, 0)
	before := everything(t, db)
	if d, err := s.Tidy(t.Context()); err == nil || len(d.Notes) != 0 || len(gone(before, everything(t, db))) != 0 {
		t.Fatalf("a removal that fails says %q, %v", d.Notes, err)
	}
	if n := count(t, db, "SELECT count() AS n FROM removed_part WHERE partition = 20261223"); n != 1 {
		t.Fatalf("the day is written down %d times", n)
	}
	testdb.Must(t, execute(t, db, "GRANT ALTER DELETE ON "+o.Database+".flow TO "+user))
	for range 3 {
		s = newStore(t, o)
		if _, err := s.Tidy(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(gone(before, everything(t, db)), ", "); got != "flow 20261223" {
			t.Errorf("after it these are gone: %s", got)
		}
	}
}

// flod measures what is there, with the demo beside it. Only whole days count: not the day of now, and not one that is still to come by the clock.
func TestWhatTidyMeasures(t *testing.T) {
	db, o := database(t)
	demo, other := database(t)
	keep := long()
	keep.MaxSize, keep.Beside = 1<<40, other.Database
	o.Keep = func() Keep { return keep }
	s := newStore(t, o)
	oldPairs(t, s, 3, 1, 0, -1)
	oldPairs(t, newStore(t, other), 5)
	d, err := s.Tidy(t.Context())
	testdb.Must(t, err)
	bytes := func(where string) (sum uint64) {
		for _, x := range []*chpool.Pool{db, demo} {
			sum += count(t, x, "SELECT sum(bytes_on_disk) AS n FROM system.parts WHERE database = currentDatabase() AND active AND "+where)
		}
		return sum
	}
	records, summaries := bytes("table = 'flow'"), bytes("match(table, '_1h$|^interface_1m|^site_pair_1m|_5m$')")
	near := func(a, b uint64) bool { return a > b*9/10 && a < b*11/10 } // a merge between the two looks makes it a little smaller
	if !near(d.Records, records) || !near(d.Summaries, summaries) || d.Days != 2 {
		t.Errorf("%d bytes of records, %d of summaries and %d days, want %d, %d and 2", d.Records, d.Summaries, d.Days, records, summaries)
	}
	if d.LimitBy != maxSize && d.LimitBy != diskPercent || d.LimitBytes == 0 || d.LimitUsed == 0 {
		t.Errorf("the limit is %+v", d)
	}
}
