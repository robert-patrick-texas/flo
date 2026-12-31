package api

import (
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/jobs/servercount"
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
		n := serverCount{map[int64]time.Time{}, x.servers}
		if x.ago > 0 {
			n.until[1] = w.clock.Now().Add(-x.ago)
		}
		c := apitypes.Collector{Id: 1}
		w.s.tellCount(&c, n)
		if said := strings.Join(c.Warnings, " "); (said == "") != (x.says == "") || !strings.Contains(said, x.says) || (c.ServersCounted == nil) != (x.ago == 0) {
			t.Errorf("%s: counted up to %v, and it says %q, want %q", x.what, c.ServersCounted, said, x.says)
		}
	}
}
