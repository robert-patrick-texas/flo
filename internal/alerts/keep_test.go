package alerts

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/chdb"
)

// closedPool is a flow database that went away.
func closedPool(t *testing.T) *chpool.Pool {
	t.Helper()
	p, err := chdb.Open(context.Background(), chdb.Options{Address: os.Getenv("FLO_TEST_CLICKHOUSE"), Database: "default", User: "default", Conns: 1})
	must(t, err)
	p.Close()
	return p
}

// open plants an alert of a rule without any flows.
func (b *bench) open(rule int64, at time.Time, causes ...cause) (opened, closed int) {
	b.t.Helper()
	rules, err := b.rules(b.t.Context())
	must(b.t, err)
	for i := range causes {
		causes[i].since = at
	}
	for _, r := range rules {
		if r.id == rule {
			opened, closed, err = b.keep(b.t.Context(), b.t.Context(), r, &found{to: at, causes: causes, hold: map[string]bool{}}, at)
			must(b.t, err)
			return opened, closed
		}
	}
	b.t.Fatalf("there is no rule %d", rule)
	return 0, 0
}

// TestAReaderLearnsNothing is D-26: no alert, no number and no page of the list tells a read-only account of watched ranges.
func TestAReaderLearnsNothing(t *testing.T) {
	b := newBench(t)
	secretRule, plain := b.rule("contact", apitypes.RuleContent{}), b.rule("router", apitypes.RuleContent{SilentMinutes: 5})
	b.open(secretRule, noon, cause{key: "a", title: "Contact with 203.0.113.200/32"})
	b.open(plain, noon, cause{key: "a", title: "s01-wan-r01 is silent"})
	for _, state := range []apitypes.ListAlertsParamsState{"open", "all", ""} {
		l, err := List(t.Context(), b.pg, reader, apitypes.ListAlertsParams{State: state})
		if err != nil || l.Total != 1 || len(l.Items) != 1 || l.Items[0].Restricted {
			t.Errorf("%q: a reader sees %+v %v", state, l, err)
		}
	}
	if l, err := List(t.Context(), b.pg, reader, apitypes.ListAlertsParams{Kind: "contact"}); err != nil || l.Total != 0 {
		t.Errorf("the kind contact gives a reader %+v %v", l, err)
	}
	if n, err := CountOpen(t.Context(), b.pg); err != nil || n != [2]int64{1, 2} {
		t.Errorf("the bell shows a reader %d, want 1, and an operator %d, want 2: %v", n[0], n[1], err)
	}
	// The range of a rule that everyone saw is watched from now on: its old alerts go too.
	_, err := b.pg.Exec(t.Context(), "UPDATE alert_rule SET restricted = true WHERE id = $1", plain)
	must(t, err)
	if n, err := CountOpen(t.Context(), b.pg); err != nil || n[0] != 0 {
		t.Errorf("a reader still sees %d: %v", n[0], err)
	}
	// And a range that is watched no more does not show what was said of it.
	_, err = b.pg.Exec(t.Context(), "UPDATE alert_rule SET restricted = false, kind = 'router'")
	must(t, err)
	if l, err := List(t.Context(), b.pg, reader, apitypes.ListAlertsParams{}); err != nil || l.Total != 1 || strings.Contains(l.Items[0].Title, "203.0.113") {
		t.Errorf("a reader sees %+v: %v", l, err)
	}
}

func TestSeen(t *testing.T) {
	b := newBench(t)
	var person int64
	must(t, b.pg.QueryRow(t.Context(), "INSERT INTO account (sign_in, name, role, password_hash) VALUES ('example-operator', 'Example Operator', 'operator', 'made-up') RETURNING id").Scan(&person))
	b.open(b.rule("contact", apitypes.RuleContent{}), noon, cause{key: "a", title: "Contact"})
	id := b.list(operator, "open")[0].Id
	who := operator
	who.Account = person
	if err := Seen(t.Context(), b.pg, audit.Actor{Viewer: reader}, id); err == nil {
		t.Error("a read-only account marked an alert")
	}
	must(t, Seen(t.Context(), b.pg, audit.Actor{Viewer: who}, id))
	if a := b.list(operator, "open")[0]; a.SeenBy != "Example Operator" || a.SeenAt.IsZero() {
		t.Errorf("%+v", a)
	}
	if err := Seen(t.Context(), b.pg, audit.Actor{Viewer: who}, id+1); err == nil || !strings.Contains(err.Error(), "no such alert") {
		t.Errorf("an alert that is not there: %v", err)
	}
	var lines int
	must(t, b.pg.QueryRow(t.Context(), "SELECT count(*) FROM audit WHERE kind = 'alert' AND action = 'changed'").Scan(&lines))
	if lines == 0 {
		t.Error("the audit does not say who looked at the alert")
	}
}

// TestARuleThatIsOff opens nothing, and closes what is open.
func TestARuleThatIsOff(t *testing.T) {
	b, h := newBench(t), newHook(t)
	b.ways(apitypes.AlertChannels{WebhookEnabled: true, WebhookUrl: h.URL})
	id := b.rule("router", apitypes.RuleContent{SilentMinutes: 5})
	b.put(b.healthy(noon, last, silentFrom(10, 90, r01)))
	b.check(minutes(20))
	_, err := b.pg.Exec(t.Context(), "UPDATE alert_rule SET disabled_at = now() WHERE id = $1", id)
	must(t, err)
	if r := b.check(minutes(21)); r.Closed != 1 || r.Rules != 0 {
		t.Errorf("%+v", r)
	}
	a := b.list(operator, "closed")
	if len(a) != 1 || !strings.Contains(a[0].Why, "its rule was turned off") {
		t.Errorf("%+v", a)
	}
	if got := h.got(); len(got) != 2 || !strings.Contains(got[1], "Closed: s01-wan-r01 is silent. It closed because its rule was turned off, so its cause may still be there.") {
		t.Errorf("the router is still silent, and the messages say %v", got)
	}
}

// TestARuleThatChangesMeanwhile: what was judged by the old words opens nothing.
func TestARuleThatChangesMeanwhile(t *testing.T) {
	b := newBench(t)
	id := b.rule("traffic", apitypes.RuleContent{Over: 1})
	rules, err := b.rules(t.Context())
	must(t, err)
	_, err = b.pg.Exec(t.Context(), "UPDATE alert_rule SET revision = 2 WHERE id = $1", id)
	must(t, err)
	if n, _, err := b.keep(t.Context(), t.Context(), rules[0], &found{to: noon, causes: []cause{{key: "a", title: "x"}}}, noon); err != nil || n != 0 {
		t.Errorf("it opened %d: %v", n, err)
	}
}

// TestTooManyCauses: one rule opens 100 alerts at most, and says so.
func TestTooManyCauses(t *testing.T) {
	b := newBench(t)
	id := b.rule("fan-out", apitypes.RuleContent{Contacts: 2})
	var many []cause
	for i := range maxOpen + 7 {
		many = append(many, cause{key: fmt.Sprint(i), title: "x"})
	}
	if n, _ := b.open(id, noon, many...); n != maxOpen {
		t.Errorf("it opened %d", n)
	}
	rules, err := b.rules(t.Context())
	must(t, err)
	f := &found{to: noon, causes: many}
	if left := b.room(rules[0], f); len(left) != maxOpen || !strings.Contains(f.problem, "7 more causes") {
		t.Errorf("%d causes, %q", len(left), f.problem)
	}
}

// TestTheFurtherSentence costs a question, so only 10 new alerts of a run get one.
func TestTheFurtherSentence(t *testing.T) {
	b, asked := newBench(t), 0
	var many []cause
	for i := range 15 {
		many = append(many, cause{key: fmt.Sprint(i), title: "x", more: func(context.Context) (string, error) { asked++; return "More.", nil }})
	}
	if n, _ := b.open(b.rule("router", apitypes.RuleContent{SilentMinutes: 5}), noon, many...); n != 15 || asked != 10 {
		t.Errorf("%d alerts asked %d questions", n, asked)
	}
}

// TestTheMessagesOfOneRun: a flood takes 100 messages into memory at a time, whatever an admin allows in an hour.
func TestTheMessagesOfOneRun(t *testing.T) {
	b, h := newBench(t), newHook(t)
	b.ways(apitypes.AlertChannels{WebhookEnabled: true, WebhookUrl: h.URL, PerHour: 1000})
	for range 2 {
		var many []cause
		for i := range 60 {
			many = append(many, cause{key: fmt.Sprint(i), title: "x"})
		}
		b.open(b.rule("router", apitypes.RuleContent{SilentMinutes: 5}), noon, many...)
	}
	if list, err := b.waiting(t.Context(), "webhook", noon); err != nil || len(list) != 100 {
		t.Errorf("%d messages at once: %v", len(list), err)
	}
}

// TestPages: the list gives each alert once, the open ones first, also when several opened at the same moment.
func TestPages(t *testing.T) {
	b := newBench(t)
	id := b.rule("router", apitypes.RuleContent{SilentMinutes: 5})
	var some []cause
	for i := range 7 {
		some = append(some, cause{key: fmt.Sprint(i), title: fmt.Sprint("alert ", i)})
	}
	b.open(id, noon, some...)
	b.open(id, minutes(1), some[:4]...) // three of them close
	seen, order := map[int64]bool{}, ""
	p := apitypes.ListAlertsParams{State: "all", Limit: 2}
	for range 10 {
		l, err := List(t.Context(), b.pg, operator, p)
		must(t, err)
		if l.Total != 7 {
			t.Fatalf("total %d", l.Total)
		}
		for _, a := range l.Items {
			if seen[a.Id] {
				t.Errorf("alert %d is there twice", a.Id)
			}
			seen[a.Id] = true
			order += string(a.State[0])
		}
		if p.Cursor = l.Next; l.Next == "" {
			break
		}
	}
	if order != "ooooccc" {
		t.Errorf("the order is %q", order)
	}
	if _, err := List(t.Context(), b.pg, operator, apitypes.ListAlertsParams{Cursor: "bm90IG9uZQ"}); err == nil {
		t.Error("a cursor that flo did not give was taken")
	}
	if l, err := List(t.Context(), b.pg, operator, apitypes.ListAlertsParams{State: "all", From: minutes(2)}); err != nil || l.Total != 4 {
		t.Errorf("since 12:02 only those that are still open: %+v %v", l, err)
	}
}

// A watched range ends with its last day in the zone of flo: at 03:00 UTC that day still goes on in New York.
func TestAWatchedRangeEndsInTheZoneOfFlo(t *testing.T) {
	b := newBench(t)
	_, err := b.pg.Exec(t.Context(), "INSERT INTO watch_range (prefix, class, owner, reason, source, expires) VALUES ('203.0.113.200/32', 'threat', 'example', '', 'flo', '2026-12-14')")
	must(t, err)
	for zone, want := range map[string]int{"UTC": 0, "America/New_York": 1} {
		at, err := time.LoadLocation(zone)
		must(t, err)
		b.o.Zone = func() *time.Location { return at }
		list, err := b.watchedRanges(t.Context(), &rule{}, &found{to: time.Date(2026, 12, 15, 3, 0, 0, 0, time.UTC)})
		if err != nil || len(list) != want {
			t.Errorf("%s: %d ranges, want %d (%v)", zone, len(list), want, err)
		}
	}
}
