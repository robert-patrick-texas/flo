package alerts

import (
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// TestWhatARuleWouldOpen: before it is saved, a person hears how many alerts there are by it. Nothing is kept.
func TestWhatARuleWouldOpen(t *testing.T) {
	b := newBench(t)
	b.put(b.healthy(noon.Add(-time.Hour), noon), b.scan(user, "198.18.1.", 150, minutes(-10)))
	for contacts, want := range map[int64]int{100: 1, 1000: 0} {
		n, problem := b.Would(t.Context(), apitypes.AlertRuleInput{Kind: "fan-out", Content: apitypes.RuleContent{Contacts: contacts}})
		if n != want || problem != "" {
			t.Errorf("over %d contacts: %d alerts, %q, want %d", contacts, n, problem, want)
		}
	}
	if n, problem := b.Would(t.Context(), apitypes.AlertRuleInput{Kind: "traffic", Content: apitypes.RuleContent{Over: 1, Measure: "bytes"}}); n != 0 || problem == "" {
		t.Errorf("a rule that nobody can judge: %d, %q", n, problem)
	}
	var kept int
	must(t, b.pg.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM alert) + (SELECT count(*) FROM alert_check)").Scan(&kept))
	if kept != 0 {
		t.Errorf("%d things are kept", kept)
	}
}

// TestAScanAfterAClockThatWasAhead: one check fell into a minute in which the clock was a month ahead. The rule is judged again at the right
// time, and says so when it is not.
func TestAScanAfterAClockThatWasAhead(t *testing.T) {
	b := newBench(t)
	id := b.rule("fan-out", apitypes.RuleContent{Contacts: 100})
	b.put(b.healthy(noon.Add(-time.Hour), last), b.scan(user, "198.18.1.", 150, minutes(10)))
	b.check(noon.Add(30 * 24 * time.Hour))
	r := apitypes.AlertRule{Id: id, Kind: "fan-out", Enabled: true}
	must(t, dress(t.Context(), b.pg, noon.Add(time.Hour), &r))
	if !strings.Contains(r.Problem, "while the clock of the server was ahead") && !strings.Contains(r.Problem, "has not judged this rule yet") {
		t.Errorf("a rule that nobody judged since then says %q", r.Problem)
	}
	if opened, closed := b.watch(minutes(5), minutes(90), 5*time.Minute); len(opened) != 1 || len(closed) != 1 || b.problem(id) != "" {
		t.Errorf("opened %v, closed %v, problem %q", opened, closed, b.problem(id))
	}
}
