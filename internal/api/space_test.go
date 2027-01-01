package api

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/doctor"
)

// minutes stores what flod measured of its disk: one minute each half hour of the past days, and each minute of the past hour. grows is what
// comes to the records in a day. now is the newest minute, and the older ones follow from it.
type minutes struct {
	limit                         string
	allowed, used, disk           int64
	records, summaries, grows     int64
	days                          float64
	recordDays                    int
	unmeasuredBefore, notMeasured time.Duration // older minutes than this have no limit. And the newest ones
	freed                         int64         // what a removal gave back
	freedAgo                      time.Duration // when the disk had that space
}

const gb = int64(1) << 30

func (b *bench) sql(text string, args ...any) {
	b.t.Helper()
	must(b.t, chdb.Exec(b.t.Context(), b.flows, fmt.Sprintf(text, args...)))
	b.s.state.forget()
}

func (b *bench) minutes(m minutes) {
	b.t.Helper()
	var rows []string
	newest := b.clock.Now().Truncate(time.Minute).Add(-time.Minute)
	for ago := time.Duration(0); ago <= time.Duration(m.days*24)*time.Hour; {
		less := int64(ago.Hours() / 24 * float64(m.grows))
		if ago >= m.freedAgo {
			less -= m.freed
		}
		limit := m.limit
		if m.unmeasuredBefore > 0 && ago > m.unmeasuredBefore || ago < m.notMeasured {
			limit = ""
		}
		used, records := m.used-less, m.records-less
		if limit == "" {
			used, records = 0, 0
		}
		rows = append(rows, fmt.Sprintf("(%d, 1, 'flo01', %d, %d, '%s', %d, %d, %d, %d, %d)", newest.Add(-ago).Unix(), m.disk-less, 1000*gb, limit, m.allowed, used, records, m.summaries, m.recordDays))
		if ago < time.Hour {
			ago += time.Minute
		} else {
			ago += 30 * time.Minute
		}
	}
	b.sql("TRUNCATE TABLE collector_1m")
	b.sql("INSERT INTO collector_1m (time, collector, name, disk_used, disk_all, limit_by, limit_bytes, limit_used, record_bytes, summary_bytes, record_days) VALUES %s", strings.Join(rows, ", "))
}

// gone writes down parts that went early: table, partition, its end and when it went, as SQL.
func (b *bench) gone(parts ...string) {
	b.t.Helper()
	b.sql("TRUNCATE TABLE removed_part")
	if len(parts) > 0 {
		b.sql("INSERT INTO removed_part (table, partition, until, removed, why) VALUES %s", strings.Join(parts, ", "))
	}
}

// ofDisk is the collector as the page shows it, with those of its warnings that are about the disk.
func (b *bench) ofDisk() (c apitypes.Collector, warnings string) {
	b.t.Helper()
	list := made[listOf[apitypes.Collector]](b, b.admin, "GET", "/collectors", nil)
	if len(list.Items) != 1 {
		b.t.Fatalf("%+v", list)
	}
	return list.Items[0], strings.Join(list.Items[0].Warnings, "\n")
}

// Each limit alone: how much it allows, and how long the space lasts by the growth of what counts against it.
func TestTheLimitOfTheDisk(t *testing.T) {
	b := newBench(t)
	base := minutes{limit: "disk_percent", allowed: 700 * gb, used: 600 * gb, disk: 600 * gb, records: 400 * gb, summaries: 100 * gb, grows: 10 * gb, days: 3, recordDays: 8}
	with := func(change func(*minutes)) minutes { m := base; change(&m); return m }
	for _, x := range []struct {
		name string
		m    minutes
		left float64 // below 0: not known
	}{
		{"disk_percent", base, 10},
		{"disk_free", with(func(m *minutes) { m.limit, m.allowed = "disk_free", 900*gb }), 30},
		{"max_size, on a disk that others fill", with(func(m *minutes) { m.limit, m.allowed, m.used, m.disk = "max_size", 520*gb, 500*gb, 900*gb }), 2},
		{"max_size, measured since yesterday", with(func(m *minutes) {
			m.limit, m.allowed, m.used, m.unmeasuredBefore = "max_size", 520*gb, 500*gb, 36*time.Hour
		}), 2},
		{"max_size, measured for some hours", with(func(m *minutes) {
			m.limit, m.allowed, m.used, m.unmeasuredBefore = "max_size", 520*gb, 500*gb, 6*time.Hour
		}), -1},
		{"it does not grow", with(func(m *minutes) { m.grows = 0 }), -1},
		{"less than a day of measures", with(func(m *minutes) { m.days = 0.5 }), -1},
		{"at the limit", with(func(m *minutes) { m.used = 700 * gb }), 0},
	} {
		b.minutes(x.m)
		c, warnings := b.ofDisk()
		if c.LimitBy == nil || string(*c.LimitBy) != x.m.limit || *c.LimitBytes != x.m.allowed || *c.LimitUsed != x.m.used || *c.DiskBytes != 1000*gb || *c.RecordBytes != x.m.records || *c.SummaryBytes != x.m.summaries || *c.RecordDays != 8 || c.RecordDaysWanted != 10 || len(c.Shortened) != 0 {
			t.Errorf("%s: %+v", x.name, c)
		}
		switch left := c.DiskDaysLeft; {
		case x.left < 0 && left != nil:
			t.Errorf("%s: %g days, and nobody knows it", x.name, *left)
		case x.left >= 0 && (left == nil || *left < x.left-0.2 || *left > x.left+0.2):
			t.Errorf("%s: %v days, want %g", x.name, left, x.left)
		}
		if warnings != "" {
			t.Errorf("%s is no fault: %s", x.name, warnings)
		}
	}
}

// A minute that ended before flod saw its disk is not an empty disk: all that is on it would count as growth.
func TestAFirstMinuteWithoutTheDisk(t *testing.T) {
	b := newBench(t)
	b.minutes(minutes{limit: "disk_percent", allowed: 700 * gb, used: 600 * gb, disk: 600 * gb, records: 400 * gb, summaries: 100 * gb, grows: 10 * gb, days: 3, recordDays: 8})
	b.sql("INSERT INTO collector_1m (time, collector, name) VALUES (%d, 1, 'flo01')", b.clock.Now().Add(-4*day).Unix())
	if c, _ := b.ofDisk(); c.DiskDaysLeft == nil {
		t.Error("nobody knows the days left, want 10")
	} else if left := *c.DiskDaysLeft; left < 9.8 || left > 10.2 {
		t.Errorf("%g days left, want 10", left)
	}
}

// What was removed says nothing of the growth: that counts from the last removal on, whoever asked for it, and from when the disk has the space.
func TestTheGrowthAfterARemoval(t *testing.T) {
	b := newBench(t)
	base := minutes{limit: "disk_percent", allowed: 700 * gb, used: 500 * gb, disk: 500 * gb, records: 400 * gb, summaries: 100 * gb, grows: 50 * gb, days: 7, recordDays: 8, freed: 300 * gb, freedAgo: 48 * time.Hour}
	with := func(change func(*minutes)) minutes { m := base; change(&m); return m }
	const slow = 5 * time.Minute // a query still read what went
	for _, x := range []struct {
		name    string
		m       minutes
		removed time.Duration // before the newest minute
		left    float64       // below 0: not known
	}{
		{"two days ago", base, 48*time.Hour + slow, 4},
		{"two days ago, by the size of the data", with(func(m *minutes) { m.limit, m.allowed = "max_size", 600*gb }), 48*time.Hour + slow, 2},
		{"more went than came", with(func(m *minutes) { m.freed = 450 * gb }), 48*time.Hour + slow, 4},
		{"half a day ago", with(func(m *minutes) { m.freedAgo = 12 * time.Hour }), 12*time.Hour + slow, -1},
		{"before the first minute", with(func(m *minutes) { m.freed = 0 }), 9 * day, 4},
		{"by a clock that was ahead", with(func(m *minutes) { m.freed = 0 }), -30 * day, 4},
	} {
		b.minutes(x.m)
		at := b.clock.Now().Truncate(time.Minute).Add(-time.Minute - x.removed)
		b.gone(fmt.Sprintf("('flow', 1, %d, %d, 'person'), ('host_5m', 1, %d, %d, 'limit')", at.Unix(), at.Unix(), at.Unix(), at.Add(-20*day).Unix()),
			fmt.Sprintf("('host_pair_1h', 1, %[1]d, %[1]d, 'share')", b.clock.Now().Add(-time.Hour).Unix())) // each day one of them can go
		switch c, _ := b.ofDisk(); {
		case x.left < 0 && c.DiskDaysLeft != nil:
			t.Errorf("%s: %g days, and nobody knows it", x.name, *c.DiskDaysLeft)
		case x.left >= 0 && (c.DiskDaysLeft == nil || *c.DiskDaysLeft < x.left-0.2 || *c.DiskDaysLeft > x.left+0.2):
			t.Errorf("%s: %v days, want %g", x.name, c.DiskDaysLeft, x.left)
		}
	}
}

// A minute of an older flod says nothing of the limit, and nothing is not 0.
func TestALimitThatNobodyMeasured(t *testing.T) {
	b := newBench(t)
	b.minutes(minutes{limit: "disk_percent", allowed: 700 * gb, used: 600 * gb, disk: 600 * gb, grows: 10 * gb, days: 3, notMeasured: 90 * time.Second})
	c, warnings := b.ofDisk()
	if c.LimitBy != nil || c.LimitBytes != nil || c.LimitUsed != nil || c.DiskBytes != nil || c.RecordBytes != nil || c.SummaryBytes != nil || c.RecordDays != nil || c.DiskDaysLeft != nil || c.Shortened == nil || warnings != "" {
		t.Errorf("%+v", c)
	}
	st, _, _ := b.state()
	if st.DiskDaysLeft != nil {
		t.Errorf("%+v", st)
	}
}

// What the limit costs: fewer days of records are a warning, and a shortened summary or a disk where nothing can go is an error. Each says what
// to do, and flo status says it too.
func TestWhatTheLimitCosts(t *testing.T) {
	b := newBench(t)
	now := b.clock.Now().UTC()
	full := minutes{limit: "disk_percent", allowed: 700 * gb, used: 690 * gb, disk: 690 * gb, records: 480 * gb, summaries: 100 * gb, days: 3, recordDays: 6}
	over := full
	over.used, over.disk = 714*gb, 714*gb
	more := full // somebody gave the disk more space
	more.allowed, more.used, more.disk, more.grows, more.days = 7000*gb, 500*gb, 500*gb, 50*gb, 7
	little, summary := more, full
	little.allowed = 600 * gb
	summary.used, summary.disk = 300*gb, 300*gb
	young := full // one whole day of records and the day of now, each of 80 GB
	young.used, young.disk, young.records, young.recordDays = 500*gb, 500*gb, 160*gb, 1
	free, size := over, over
	free.limit, size.limit = "disk_free", "max_size"
	part := func(table string, untilDays int, ago time.Duration, why string) string {
		until := now.Truncate(day).AddDate(0, 0, -untilDays)
		return fmt.Sprintf("('%s', %d, %d, %d, '%s')", table, untilDays, until.Unix(), now.Add(-ago).Unix(), why)
	}
	const days, short = "flo keeps 6 days of flow records, and retention.flow_days asks for 10: retention.disk_percent does not allow that many. Give the disk more space, or raise retention.disk_percent. Or ask for fewer days.", doctor.Shortened
	for _, x := range []struct {
		name  string
		m     minutes
		parts []string
		want  []string // in the warnings, or none
		now   bool     // flo removes data early now
	}{
		{"at the limit", full, []string{part("flow", 6, 3*time.Hour, "limit")}, []string{days}, true},
		{"a person removed it", full, []string{part("flow", 6, 3*time.Hour, "person")}, nil, false},
		{"Host pairs are the first to go", full, []string{part("host_pair_1h", 9, 3*time.Hour, "limit")}, nil, true},
		{"Host pairs took all of their share", more, []string{part("host_pair_1h", 9, 3*time.Hour, "share")}, nil, false},
		{"it would be too old by now", full, []string{part("flow", 11, 100*time.Hour, "limit")}, nil, false},
		{"a clock that was ahead", full, []string{part("flow", 11, -30*24*time.Hour, "limit")}, nil, false},
		{"a summary too", full, []string{part("host_5m", 9, time.Hour, "limit"), part("host_5m", 8, 50*time.Hour, "person"), part("range_pair_1h", 91, 9*time.Hour, "limit"), part("interface_1h", 91, 9*time.Hour, "limit")},
			[]string{short + ". What is gone: Interfaces by the hour before " + now.AddDate(0, 0, -91).Format(time.DateOnly) + ", Hosts by 5 minutes before " + now.AddDate(0, 0, -8).Format(time.DateOnly) + ". Give the disk more space, or raise retention.disk_percent."}, true},
		{"a large summary went, and there is space for some days", summary, []string{part("range_pair_1h", 60, 20*time.Hour, "limit")}, []string{short}, false},
		{"more space than before, but too little", little, []string{part("flow", 6, 72*time.Hour, "limit"), part("host_5m", 9, 200*time.Hour, "limit")}, []string{days, short}, false},
		{"space for all days again", more, []string{part("flow", 6, 72*time.Hour, "limit"), part("flow", 5, 50*time.Hour, "person")}, nil, false},
		{"space again, and a summary that was shortened", more, []string{part("interface_1h", 60, 40*24*time.Hour, "limit")}, nil, false},
		{"space for two more days", young, []string{part("flow", 1, 3*time.Hour, "limit")}, nil, false},
		{"over it for an hour", over, nil, []string{"The disk of the flow database" + doctor.OverLimit + ": it takes 102% of what retention.disk_percent allows. Make space on that disk"}, true},
		{"over it for an hour, by free space", free, nil, []string{"102% of what retention.disk_free allows"}, true},
		{"over its size for an hour", size, nil, []string{"The flow data" + doctor.OverLimit + ": it takes 102% of what retention.max_size allows. Raise that option"}, true},
		{"over it, and a part went just now", over, []string{part("flow", 6, 10*time.Minute, "limit")}, []string{days}, true},
	} {
		b.minutes(x.m)
		b.gone(x.parts...)
		b.costs(x.name, x.want, x.now)
	}
	b.figuresOfTheLimit()
}

// costs compares the warnings about the disk, and whether flo removes data early now, on the page and in flo status.
func (b *bench) costs(name string, want []string, now bool) {
	b.t.Helper()
	c, warnings := b.ofDisk()
	if len(c.Warnings) != len(want) {
		b.t.Errorf("%s: %q", name, c.Warnings)
	}
	for _, one := range want {
		if !strings.Contains(warnings, one) {
			b.t.Errorf("%s: %q is not in %q", name, one, warnings)
		}
	}
	if is := c.DiskDaysLeft != nil && *c.DiskDaysLeft == 0; is != now {
		b.t.Errorf("%s: the days left are %v", name, c.DiskDaysLeft)
	}
	st, faults, _ := b.state()
	for _, one := range want {
		if !strings.Contains(faults, one) {
			b.t.Errorf("%s: flo status says %q", name, faults)
		}
	}
	if (st.DiskDaysLeft != nil && *st.DiskDaysLeft == 0) != now {
		b.t.Errorf("%s: flo status has %v days left", name, st.DiskDaysLeft)
	}
}

// A server that got another number in node.collector has minutes of both for a week. The limit is about the one flow database: only the newest
// collector says how it is now, and says it once.
func TestTheLimitOfAnOlderCollector(t *testing.T) {
	b := newBench(t)
	b.minutes(minutes{limit: "disk_percent", allowed: 700 * gb, used: 300 * gb, disk: 300 * gb, records: 200 * gb, summaries: 50 * gb, grows: 10 * gb, days: 3, recordDays: 6})
	b.sql("INSERT INTO collector_1m SELECT * REPLACE (time - INTERVAL 3 DAY AS time, 2 AS collector, 'flo02' AS name, limit_bytes + 1 AS limit_used) FROM collector_1m")
	now := b.clock.Now()
	b.gone(fmt.Sprintf("('host_5m', 1, %d, %d, 'limit')", now.AddDate(0, 0, -8).Unix(), now.Add(-30*time.Hour).Unix()))
	list := made[listOf[apitypes.Collector]](b, b.admin, "GET", "/collectors", nil).Items
	if len(list) != 2 || list[0].Id != 1 || len(list[0].Shortened) != 1 || len(list[0].Warnings) != 1 {
		t.Fatalf("%+v", list)
	}
	if old := list[1]; old.DiskDaysLeft != nil || len(old.Shortened) != 0 || len(old.Warnings) != 1 || !strings.Contains(old.Warnings[0], "has not reported") {
		t.Errorf("the older one says how the disk is now: %+v", old)
	}
	st, faults, _ := b.state()
	if st.DiskDaysLeft == nil || *st.DiskDaysLeft < 39 || *st.DiskDaysLeft > 41 {
		t.Errorf("flo status has not 40 days left: %+v", st)
	}
	if n := strings.Count(faults, doctor.Shortened); n != 1 {
		t.Errorf("flo status says %d times what is gone: %s", n, faults)
	}
}

// A part that went while the clock was a year ahead says nothing of the data of now. internal/query/parts.go has the same rule.
func TestAPartThatIsStillToCome(t *testing.T) {
	b := newBench(t)
	b.minutes(minutes{limit: "disk_percent", allowed: 700 * gb, used: 690 * gb, disk: 690 * gb, records: 480 * gb, days: 3, recordDays: 6})
	now := b.clock.Now()
	b.gone(fmt.Sprintf("('site_pair_1m', 1, %d, %d, 'limit'), ('host_5m', 1, %d, %d, 'limit')", now.AddDate(1, 0, 0).Unix(), now.Add(-time.Hour).Unix(), now.AddDate(0, 0, -9).Unix(), now.Add(-time.Hour).Unix()))
	if c, _ := b.ofDisk(); len(c.Shortened) != 1 || c.Shortened[0].Table != "Hosts by 5 minutes" {
		t.Errorf("%+v", c.Shortened)
	}
}

// figuresOfTheLimit are those for Prometheus: a person sets their own warning by them.
func (b *bench) figuresOfTheLimit() {
	b.t.Helper()
	r := b.send(b.admin, "GET", "/metrics", nil)
	for _, want := range []string{"\nflo_disk_days_left 0\n", "\nflo_flow_record_days 6\n", "\nflo_flow_record_days_wanted 10\n", "\nflo_flow_limit_bytes 7.516192768e+11\n"} {
		if !strings.Contains(string(r.body), want) {
			b.t.Errorf("%q is not in\n%s", want, r.body)
		}
	}
}
