package flogen

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// TestHistory fills two days and asks every table for the totals of the truth.
func TestHistory(t *testing.T) {
	h := twoDays(t)
	pool, r := h.Pool, h.Run
	stopped(t, h)
	want, err := h.Fill(t.Context(), func(line string) { t.Log(line) })
	if err != nil {
		t.Fatal(err)
	}
	ask := func(sql string) uint64 {
		t.Helper()
		n, err := chdb.Number(t.Context(), pool, sql)
		if err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return n
	}
	check := func(what, from string, a model.Amount) {
		t.Helper()
		got := model.Amount{Bytes: ask("SELECT sum(bytes) AS n FROM " + from), Packets: ask("SELECT sum(packets) AS n FROM " + from), Flows: ask("SELECT sum(flows) AS n FROM " + from)}
		if got != a {
			t.Errorf("%s: %+v, and the truth is %+v", what, got, a)
		}
	}
	check("the records", "(SELECT bytes, packets, 1 AS flows FROM flow WHERE mark = 1)", want.Total)
	check("seen outside", "(SELECT bytes, packets, 1 AS flows FROM flow WHERE mark = 3)", want.Outside)
	for _, table := range []string{"site_pair_1m", "site_pair_1h", "range_pair_5m", "range_pair_1h"} {
		check(table, table, want.Total)
	}
	site := uint32(0)
	for _, x := range r.Network.Settings.Sites {
		if x.Code == "S01" {
			site = x.ID
		}
	}
	if site != 108 {
		t.Fatalf("S01 has the number %d: change it in the questions below", site)
	}
	check("S01 out", "site_pair_1h WHERE src_site = 108", want.Sites["S01"].Out)
	check("S01 in", "site_pair_1m WHERE dst_site = 108 AND src_site != 108", want.Sites["S01"].In)
	for _, table := range []string{"outside_5m", "outside_1h"} {
		check(table, table+" WHERE mark = 3", want.Outside)
	}
	outsideTotals(want, check)
	for a, x := range want.Hosts {
		if netip.MustParseAddr(a).Is4() {
			check(a, "host_5m WHERE direction = 2 AND host = toIPv6('::ffff:"+a+"')", x.Out)
			check(a, "host_5m WHERE direction = 1 AND host = toIPv6('::ffff:"+a+"')", x.In)
		}
	}
	check("s01-wan-r01, in from the WAN", "interface_1h WHERE direction = 1 AND interface = 1 AND router = "+itoa(r.Network.routers["s01-wan-r01"].ID), want.Interfaces["s01-wan-r01:Te0/0/0"].In)
	oneMinute(t, want, ask)
	rows(t, h, ask)
	if n := ask("SELECT uniqExact(site, time) AS n FROM coverage_1m WHERE direction = 2 AND share = 1"); n != uint64(2*1440*(len(r.Network.Settings.Sites)-1)) {
		t.Errorf("%d minutes have a full coverage", n)
	}
	if _, err := h.Fill(t.Context(), func(string) {}); err == nil {
		t.Error("history went into a database that is not empty")
	}
}

func rows(t *testing.T, h *History, ask func(string) uint64) {
	t.Helper()
	if n := ask("SELECT count() AS n FROM flow"); n != h.Stored {
		t.Errorf("%d records are stored, and history says %d", n, h.Stored)
	}
	if n := ask("SELECT countIf(time != toStartOfHour(time)) AS n FROM site_pair_1h"); n != 0 {
		t.Errorf("%d rows of an hour do not begin with one", n)
	}
}

// stopped: a run that was stopped left a table, and the next one says what to do. The empty tables of flo are no flows.
func stopped(t *testing.T, h *History) {
	t.Helper()
	if err := h.Empty(t.Context()); err != nil {
		t.Errorf("an empty database: %v", err)
	}
	for _, sql := range []string{"CREATE TABLE flogen_hour_host_5m (a UInt8) ENGINE = Memory", "DROP TABLE flogen_hour_host_5m"} {
		if err := chdb.Exec(t.Context(), h.Pool, sql); err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(sql, "CREATE") {
			if _, err := h.Fill(t.Context(), func(string) {}); err == nil || !strings.Contains(err.Error(), "drop the database") {
				t.Errorf("after a run that was stopped: %v", err)
			}
		}
	}
}

// oneMinute holds a minute of the summary against the truth: a byte for each record may differ.
func oneMinute(t *testing.T, want *model.Truth, ask func(string) uint64) {
	t.Helper()
	m := want.Minutes[len(want.Minutes)/2]
	got := ask("SELECT sum(bytes) AS n FROM site_pair_1m WHERE time = toDateTime(" + itoa(uint32(m.Time.Unix())) + ", 'UTC')")
	if d := max(got, m.Amount.Bytes) - min(got, m.Amount.Bytes); d > m.Amount.Bytes/1000 {
		t.Errorf("the minute %s has %d bytes, and the truth is %d", m.Time, got, m.Amount.Bytes)
	}
}

func twoDays(t *testing.T) *History {
	t.Helper()
	pool := testdb.ClickHouse(t)
	s := load(t, "history")
	s.Network.Sites, s.Network.SiteList = 0, []int{1, 2, 3, 5, 10, 99}
	s.Traffic.RecordsPerSecond = 40
	r := &Run{Scenario: s}
	if err := r.Prepare(); err != nil {
		t.Fatal(err)
	}
	return &History{Pool: pool, Run: r, Days: 2, Records: 20_000_000, To: time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)}
}

func outsideTotals(want *model.Truth, check func(what, from string, a model.Amount)) {
	out, aws := model.Amount{}, want.Providers["AWS"].In
	aws.Add(want.Providers["AWS"].Out)
	for pair, a := range want.SitePairs {
		if strings.HasSuffix(pair, ">outside") {
			out.Add(a)
		}
	}
	check("counted, to the Internet", "outside_1h WHERE mark = 1 AND direction = 2", out)
	check("AWS", "outside_5m WHERE mark = 1 AND provider = 9002", aws)
}
