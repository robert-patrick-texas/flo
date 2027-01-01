package api

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/jobs/servercount"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/tally"
)

// Up to when the enterprise servers are counted: in flo status, in Collector health and for Prometheus. What is not known is null, and with two
// collectors the total goes only as far as the one that is counted the least.
func TestHowFarTheServersAreCounted(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	now := w.clock.Now().Truncate(time.Second)
	counted := func(collector int, until time.Time) {
		t.Helper()
		w.sql("INSERT INTO server_counted (collector, batch, taken, until, version) SELECT %d, 5, 5, toDateTime(%d), %d", collector, max(0, until.Unix()), w.clock.Now().UnixNano())
		w.clock.Add(time.Second)
	}
	is := func(what string, want *time.Time) {
		t.Helper()
		w.s.state.forget()
		st, _, _ := w.state()
		if got := st.ServersCounted; (got == nil) != (want == nil) || got != nil && !got.Equal(*want) {
			t.Errorf("%s: counted up to %v, want %v", what, got, want)
		}
		if has := strings.Contains(string(w.send(w.admin, "GET", "/metrics", nil).body), "\nflo_servers_counted_timestamp_seconds "); has != (want != nil) {
			t.Errorf("%s: Prometheus gets a figure: %v", what, has)
		}
	}
	is("never", nil)
	counted(1, time.Unix(0, 0))
	is("the first count still runs", nil)
	at := now.Add(-time.Minute)
	counted(1, at)
	is("a minute ago", &at)
	if c := made[listOf[apitypes.Collector]](w.bench, w.admin, "GET", "/collectors", nil).Items; len(c) != 1 || c[0].ServersCounted == nil || !c[0].ServersCounted.Equal(at) {
		t.Errorf("%+v", c)
	}
	w.sql("INSERT INTO collector_1m SELECT * REPLACE (2 AS collector) FROM collector_1m")
	is("a second collector that is not counted", nil)
	counted(2, at.Add(-time.Minute))
	is("a second collector", new(at.Add(-time.Minute)))

	for _, state := range []string{"failed", "done"} {
		_, err := w.db.Exec(t.Context(), "INSERT INTO job (kind, unique_key, state, ended_at) VALUES ($1, $1, $2, now())", servercount.Kind, state)
		must(t, err)
		w.s.state.forget()
		if _, faults, _ := w.state(); strings.Contains(faults, "could not count the stored days") != (state == "failed") {
			t.Errorf("the job is %s, and it says %q", state, faults)
		}
	}
}

// The same for Host pairs and the tunnels, and what Host pairs take on the disk. Without a tunnel nothing of them is known, whatever stands in the table.
func TestHowFarHostPairsAreCounted(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	at := w.clock.Now().Truncate(time.Second).Add(-time.Minute)
	w.sql("INSERT INTO counted (what, collector, batch, taken, until, rule, version) SELECT arrayJoin(['pairs', 'tunnels']), 1, 5, 5, toDateTime(%d), 1, 1", at.Unix())
	for _, ago := range []int{0, 1, 2} {
		w.sql("INSERT INTO host_pair_1h (time, client, server, sent) SELECT toStartOfHour(toDateTime(%d)), toIPv6('198.18.0.1'), toIPv6('198.18.0.2'), 1", w.clock.Now().AddDate(0, 0, -ago).Unix())
	}
	w.s.state.forget()
	st, _, _ := w.state()
	if st.PairsCounted == nil || !st.PairsCounted.Equal(at) || st.TunnelsCounted != nil {
		t.Errorf("Host pairs are counted up to %v, want %s. The tunnels: %v, want nothing", st.PairsCounted, at, st.TunnelsCounted)
	}
	c := made[listOf[apitypes.Collector]](w.bench, w.admin, "GET", "/collectors", nil).Items
	if len(c) != 1 || c[0].PairsCounted == nil || c[0].PairDays == nil || *c[0].PairDays != 2 || *c[0].PairBytes == 0 {
		t.Errorf("%+v, want 2 whole days of Host pairs with their size", c)
	}
}

// Before the first router sends, there is nothing to count, and that is no fault.
func TestNoHostPairsBeforeTheFirstFlow(t *testing.T) {
	w := newWorld(t)
	w.s.started = w.clock.Now().Add(-time.Hour)
	w.sql("INSERT INTO collector_1m (time, collector, name) SELECT toDateTime(%d), 1, 'flo01'", w.clock.Now().Add(-time.Minute).Unix())
	c := made[listOf[apitypes.Collector]](w.bench, w.admin, "GET", "/collectors", nil).Items
	if len(c) != 1 || strings.Contains(strings.Join(c[0].Warnings, " "), "Host pairs") {
		t.Errorf("%+v", c)
	}
}

// flo-api has run for days when the first flow comes and an admin adds the first tunnel. Their count has 15 minutes from then on too.
func TestACountThatNobodyMissedBefore(t *testing.T) {
	w := newWorld(t)
	w.s.started = w.clock.Now().Add(-72 * time.Hour)
	says := func(what string, want int) {
		t.Helper()
		w.s.state.forget()
		if _, faults, _ := w.state(); strings.Count(faults, "is not counted yet") != want {
			t.Errorf("%s: it says %q, want %d counts that are missing", what, faults, want)
		}
	}
	w.sql("INSERT INTO collector_1m (time, collector, name) SELECT toDateTime(%d), 1, 'flo01'", w.clock.Now().Add(-time.Minute).Unix())
	says("nobody misses anything", 0)
	w.carry(usual...)
	now := w.s.Settings.Current()
	now.Connections = append(now.Connections, model.Connection{Tunnels: []model.Tunnel{{ID: 501, Outside: []netip.Addr{netip.MustParseAddr("198.51.100.1")}}}})
	says("the first flow and the first tunnel", 0)
	w.clock.Add(16 * time.Minute)
	says("16 minutes later", 2)
}

// A count that is behind is a warning after 15 minutes, and so is one that never came to an end. Without a server nobody misses it.
func TestTheCountOfTheServersIsBehind(t *testing.T) {
	w := newWorld(t)
	for _, x := range []struct {
		what    string
		ago     time.Duration // since it was counted. 0: never
		runs    time.Duration // how long flo-api has run
		servers bool
		says    string
	}{
		{"the first minutes after an update", 0, 10 * time.Minute, true, ""},
		{"never counted", 0, 16 * time.Minute, true, "is not counted yet"},
		{"never counted, and there is no server", 0, 16 * time.Minute, false, ""},
		{"two minutes ago", 2 * time.Minute, time.Hour, true, ""},
		{"an hour ago", time.Hour, time.Minute, true, "only up to " + w.clock.Now().Add(-time.Hour).In(w.s.Config().Zone()).Format("2006-01-02 15:04") + "."},
		{"an hour ago, and there is no server", time.Hour, time.Hour, false, ""},
	} {
		w.s.started = w.clock.Now().Add(-x.runs)
		n := kindCount{tally.Servers, map[int64]time.Time{}, x.servers}
		if x.ago > 0 {
			n.until[1] = w.clock.Now().Add(-x.ago)
		}
		c := apitypes.Collector{Id: 1}
		w.s.tellCount(&c, []kindCount{n})
		if said := strings.Join(c.Warnings, " "); (said == "") != (x.says == "") || !strings.Contains(said, x.says) || (c.ServersCounted == nil) != (x.ago == 0) {
			t.Errorf("%s: counted up to %v, and it says %q, want %q", x.what, c.ServersCounted, said, x.says)
		}
	}
}
