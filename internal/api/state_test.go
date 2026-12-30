package api

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func (b *bench) state() (st apitypes.Status, faults, health string) {
	b.t.Helper()
	st = made[apitypes.Status](b, b.reader, "GET", "/status", nil)
	return st, strings.Join(st.Faults, " "), string(made[apitypes.Health](b, b.nobody, "GET", "/health", nil).Status)
}

// well stores two hours in which each router reports, and a flow of the last minute.
func (w *world) well() {
	w.t.Helper()
	w.measure(func(string, int, *model.RouterMinute) {})
	at := w.clock.Now().Add(-time.Minute).Truncate(time.Second)
	w.sql("INSERT INTO flow SELECT * REPLACE (toDateTime(%d) AS time) FROM flow", at.Unix())
	eventually(w.t, "flo finds the newest flow", func() bool {
		w.later(0)
		st := made[apitypes.Status](w.bench, w.reader, "GET", "/status", nil)
		return !st.Newest.Before(at.Truncate(time.Minute))
	})
}

// TestAStatusWithoutAFlow: missing data is not fresh.
func TestAStatusWithoutAFlow(t *testing.T) {
	b := newBench(t, noPasswords...)
	st, faults, _ := b.state()
	if st.AgeSeconds != nil || !strings.Contains(faults, "No flow has arrived yet.") {
		t.Errorf("%+v", st)
	}
	if r := b.send(b.admin, "GET", "/metrics", nil); strings.Contains(string(r.body), "newest_age") {
		t.Errorf("%s", r.body)
	}
}

// TestAWorkerThatStopped: no rule is judged and no import runs, so no alert is no good news.
func TestAWorkerThatStopped(t *testing.T) {
	const words = "flo-worker has done nothing for 5 hours: no alert rule is judged, and no import runs. On the server: systemctl status flo-worker."
	for name, sql := range map[string]string{
		"a rule": "INSERT INTO alert_check (rule_id, checked_at) SELECT id, now() - interval '5 hours' FROM alert_rule",
		"a job":  "INSERT INTO job (kind, state, run_at, created_at) VALUES ('read-source', 'waiting', now() - interval '5 hours', now() - interval '5 hours')",
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.carry(usual...)
			run := func(sql string) {
				t.Helper()
				_, err := w.db.Exec(t.Context(), sql)
				must(t, err)
				w.later(0)
				w.s.healthy.forget()
			}
			run("UPDATE job SET state = 'done'")
			if name == "a rule" {
				made[apitypes.AlertRule](w.bench, w.operator, "POST", "/alert-rules", map[string]any{"name": "Silent routers", "kind": "router", "severity": "critical", "enabled": true, "content": map[string]any{"silent_minutes": 10}})
				run("UPDATE alert_rule SET updated_at = now()")
			}
			if _, faults, health := w.state(); strings.Contains(faults, "flo-worker") || health != "ok" {
				t.Errorf("a rule that is new: %s, health %s", faults, health)
			}
			run("UPDATE alert_rule SET updated_at = now() - interval '2 days'")
			run(sql)
			if _, faults, health := w.state(); !strings.Contains(faults, words) || health != "degraded" {
				t.Errorf("%s, health %s", faults, health)
			}
			run("UPDATE alert_check SET checked_at = now() - interval '1 minute'")
			run("INSERT INTO job (kind, state, started_at, beat_at) VALUES ('rebuild', 'running', now(), now())") // the other one waits for its turn
			if _, faults, health := w.state(); strings.Contains(faults, "flo-worker") || health != "ok" {
				t.Errorf("it works again: %s, health %s", faults, health)
			}
		})
	}
}

// TestWhenTheAlertsWereChecked: only a look at a rule that is on counts. A change of a rule is none. A rule that waits for its first look
// counts from when it was written: only without a rule is there nothing to say.
func TestWhenTheAlertsWereChecked(t *testing.T) {
	b := newBench(t)
	add := func(name string) int64 {
		return made[apitypes.AlertRule](b, b.operator, "POST", "/alert-rules", map[string]any{"name": name, "kind": "router", "severity": "critical", "enabled": true, "content": map[string]any{"silent_minutes": 10}}).Id
	}
	expect := func(when string, rules, want int64) { // -1: null
		t.Helper()
		b.s.state.forget()
		got, st := int64(-1), made[apitypes.Status](b, b.reader, "GET", "/status", nil)
		if n := st.AlertsCheckedSeconds; n != nil {
			got = *n
		}
		if got < want || got > want+60 || (got < 0) != (want < 0) || st.AlertRulesOn != rules {
			t.Errorf("%s: %d with %d rules, not %d with %d", when, got, st.AlertRulesOn, want, rules)
		}
	}
	run := func(sql string, args ...any) {
		t.Helper()
		_, err := b.db.Exec(t.Context(), sql, args...)
		must(t, err)
	}
	expect("no rule", 0, -1)
	one, two := add("Silent routers"), add("Silent for long")
	expect("two new rules, and no look yet", 2, 0)
	run("UPDATE alert_rule SET updated_at = now() - interval '20 minutes' WHERE id = $1", one)
	expect("one of them has waited for its first look", 2, 20*60)
	run("UPDATE alert_rule SET updated_at = now()")
	run("INSERT INTO alert_check (rule_id, checked_at) VALUES ($1, now() - interval '5 hours'), ($2, now() - interval '2 minutes')", one, two)
	expect("the newest look", 2, 120)
	run("UPDATE alert_rule SET disabled_at = now() WHERE id = $1", two)
	expect("the other rule is off, and this one was written just now", 1, 5*3600)
	run("UPDATE alert_rule SET disabled_at = now()")
	expect("no rule is on", 0, -1)
}

// TestACorrectionHoldsUpNewData: what flod measured waits in its spool too. So the collector is not away, and no router is silent, until a hold
// must have ended.
func TestACorrectionHoldsUpNewData(t *testing.T) {
	w := newWorld(t, noPasswords...)
	w.well()
	_, err := w.db.Exec(t.Context(), "INSERT INTO job (kind, state, started_at, beat_at) VALUES ('rebuild', 'running', now(), now())")
	must(t, err)
	since := "A correction of stored flows holds up new data since " + w.end.UTC().Format("15:04") + "."
	at := time.Duration(0)
	for _, c := range []struct {
		at         time.Duration
		held, away bool
	}{{0, false, false}, {5 * time.Minute, true, false}, {50 * time.Minute, true, false}, {90 * time.Minute, false, true}} {
		w.later(c.at - at)
		at = c.at
		w.s.healthy.forget()
		st, faults, health := w.state()
		if strings.Contains(faults, since) != c.held || strings.Contains(faults, "has not reported") != c.away || strings.Contains(faults, "silent") != c.away || (health == "ok") == c.away || (st.RoutersReporting == 3) == c.away || (st.RecordsPerSecond > 0) == c.away {
			t.Errorf("after %s: %+v, health %s", c.at, st, health)
		}
		if silent := slices.Contains(w.faultsOf("6h")["S01-r01"], "silent"); silent != c.away {
			t.Errorf("after %s: the page Data quality calls the router silent: %v", c.at, silent)
		}
		if r := made[apitypes.Router](w.bench, w.reader, "GET", "/routers/"+text(w.router["S01"]), nil); (r.Health.State == "reporting") == c.away {
			t.Errorf("after %s: the router is %s", c.at, r.Health.State)
		}
		if steps, _ := stepsOf(w.bench); c.held && !strings.Contains(steps["flows"].Detail, "A correction of stored flows") {
			t.Errorf("after %s: %+v", c.at, steps["flows"])
		}
	}
}

// TestACorrectionThatFailed: a person has to start it again. One that ran later over the same time is as good.
func TestACorrectionThatFailed(t *testing.T) {
	w := newWorld(t, noPasswords...)
	w.well()
	for i, state := range []string{"failed", "done"} {
		_, err := w.db.Exec(t.Context(), `INSERT INTO job (kind, state, input, error, ended_at) VALUES ('rebuild', $1, '{"kind": "category", "from": "2026-12-14T10:00:00Z", "to": "2026-12-14T11:00:00Z"}', 'no space is left', now() + $2 * interval '1 second')`, state, i)
		must(t, err)
		w.later(time.Minute)
		if _, faults, _ := w.state(); strings.Contains(faults, "(job 1), so totals can be wrong. Start the same one again: category, 2026-12-14T10:00:00Z to 2026-12-14T11:00:00Z, as the audit has it. no space is left") != (state == "failed") {
			t.Errorf("%s: %s", state, faults)
		}
	}
}

// TestFlowsThatCountNowhere: flo works, and every total is empty.
func TestFlowsThatCountNowhere(t *testing.T) {
	w := newWorld(t)
	w.carry(flow{"198.18.3.10", "198.18.1.10", "S01 wan", 443, 1000}) // as it arrives from the WAN
	w.sql("ALTER TABLE coverage_1m UPDATE share = 0, reporting = 0 WHERE true")
	w.later(0)
	if st, faults, _ := w.state(); !strings.Contains(faults, "Flows come, and none of the past hour counts in a total.") {
		t.Errorf("%+v", st)
	}
}

// TestSendersThatWait: flo drops what they send, so Welcome is not done.
func TestSendersThatWait(t *testing.T) {
	w := newWorld(t, noPasswords...)
	w.well()
	w.later(0)
	steps, _ := stepsOf(w.bench)
	if x := steps["flows"]; x.State != stepProblem || x.Page != "/admin/routers" || x.Detail != "3 routers sending flows. 1 sender waiting to be accepted: flo keeps none of their flows." {
		t.Errorf("%+v", x)
	}
	if r := w.send(w.admin, "POST", "/senders/ignore", apitypes.SenderAddress{Address: "192.0.2.77", Ignored: true}); r.status != 204 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	w.later(0)
	if steps, _ = stepsOf(w.bench); steps["flows"].State != stepDone {
		t.Errorf("%+v", steps["flows"])
	}
}

// TestARouterFromAMomentAgo is not silent since yesterday: flo did not have it then.
func TestARouterFromAMomentAgo(t *testing.T) {
	w := newWorld(t)
	w.well()
	w.sql("ALTER TABLE router_1m DELETE WHERE router = %d", w.router["S02"])
	minute := func(ago int, reports bool) {
		w.sql("INSERT INTO router_1m (time, router, site, collector, reporting, packets, records, sampling) SELECT toDateTime(%d), %d, %d, 1, %t, %d, 200, 1", w.clock.Now().Truncate(time.Minute).Add(-time.Duration(ago)*time.Minute).Unix(), w.router["S02"], w.site["S02"], reports, map[bool]int{true: 10}[reports])
	}
	minute(1, true)
	w.later(0)
	if got := w.faultsOf("24h")["S02-r01"]; len(got) != 0 {
		t.Errorf("a router that just began: %v", got)
	}
	w.later(20 * time.Minute)
	for ago := range 19 {
		minute(ago+1, false)
	}
	for _, f := range made[listOf[apitypes.RouterFault]](w.bench, w.reader, "GET", "/quality/routers?last=24h", nil).Items {
		if f.Router.Name == "S02-r01" && f.Fault == "silent" && w.clock.Now().Sub(f.Since) > time.Hour {
			t.Errorf("silent since %s, before flo had it", f.Since)
		}
	}
}
