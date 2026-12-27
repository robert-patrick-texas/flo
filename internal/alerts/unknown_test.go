package alerts

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
)

func silentFrom(from, to int, routers ...uint32) func(*model.RouterMinute) {
	return func(m *model.RouterMinute) {
		for _, r := range routers {
			if m.Router == r && m.Time >= minutes(from).Unix() && m.Time < minutes(to).Unix() {
				m.Reporting, m.Records = false, 0
			}
		}
	}
}

// TestASilentRouterClosesNothing: the traffic of a circuit is gone because its router says nothing. That is not calm.
func TestASilentRouterClosesNothing(t *testing.T) {
	b := newBench(t)
	id := b.rule("circuit", apitypes.RuleContent{Percent: 90, ForMinutes: 5, Circuits: []int64{circuit01}})
	b.put(b.healthy(noon, last, silentFrom(20, 40, r01)), b.talk(server, user, 963e6, noon, minutes(20)), b.talk(server, user, 100e6, minutes(40), last))
	opened, closed := b.watch(minutes(5), minutes(40), time.Minute)
	if len(opened) != 1 || len(closed) != 0 {
		t.Fatalf("opened at %v, closed at %v", opened, closed)
	}
	if p := b.problem(id); !strings.Contains(p, "Flows are missing") {
		t.Errorf("the rule does not say that it cannot be judged: %q", p)
	}
	if _, closed = b.watch(minutes(41), minutes(50), time.Minute); len(closed) != 1 || closed[0] != minutes(45) {
		t.Errorf("the router is back since 12:40 with little traffic, and the alert closed at %v", closed)
	}
	if p := b.problem(id); p != "" {
		t.Errorf("the problem stays: %q", p)
	}
}

// TestLessIsNotKnownWhileARouterIsSilent: a rule about too little traffic must not take a gap for calm.
func TestLessIsNotKnownWhileARouterIsSilent(t *testing.T) {
	b := newBench(t)
	id := b.rule("traffic", apitypes.RuleContent{Under: 10e6, ForMinutes: 5, Focus: apitypes.Focus{Selection: site("101")}})
	b.put(b.healthy(noon, last, silentFrom(10, 40, r01)), b.talk(user, server, 20e6, noon, minutes(10)), b.talk(user, server, 20e6, minutes(40), last))
	if opened, _ := b.watch(minutes(5), minutes(50), time.Minute); len(opened) != 0 {
		t.Errorf("a silent router opened an alert about too little traffic at %v", opened)
	}
	b.check(minutes(20))
	if b.problem(id) == "" {
		t.Error("the rule does not say that it cannot be judged")
	}
}

// TestNoCollectorIsNoSilence: when flod does not run, no router is silent, and an alert that is open stays.
func TestNoCollectorIsNoSilence(t *testing.T) {
	b := newBench(t)
	id := b.rule("router", apitypes.RuleContent{SilentMinutes: 10, Percent: 5})
	b.put(b.healthy(noon, minutes(30), silentFrom(5, 30, r01), silentFrom(28, 30, r02))) // r02 was silent for 2 minutes only
	b.put(b.healthy(minutes(60), last))
	opened, closed := b.watch(minutes(5), minutes(59), time.Minute)
	if len(opened) != 1 || opened[0] != minutes(15) || len(closed) != 0 {
		t.Errorf("one router is silent since 12:05 and flod stopped at 12:30: opened at %v, closed at %v", opened, closed)
	}
	if p := b.problem(id); !strings.Contains(p, "measured nothing") {
		t.Errorf("the rule says %q", p)
	}
	if opened, closed = b.watch(minutes(60), minutes(80), time.Minute); len(opened) != 0 || len(closed) != 1 {
		t.Errorf("all routers send again: opened at %v, closed at %v", opened, closed)
	}
}

// TestARouterThatNeverSent is one that an admin added before it was set up. It is in Data quality, and no alert.
func TestARouterThatNeverSent(t *testing.T) {
	b := newBench(t)
	b.rule("router", apitypes.RuleContent{SilentMinutes: 5})
	b.put(b.healthy(noon, last, silentFrom(0, 100, r01)))
	if opened, _ := b.watch(minutes(5), minutes(30), 5*time.Minute); len(opened) != 0 {
		t.Errorf("a router that never sent opened an alert at %v", opened)
	}
}

// TestASilentRouterMayHaveMoved: a new sender appears when a router falls silent.
func TestASilentRouterMayHaveMoved(t *testing.T) {
	b := newBench(t)
	b.rule("router", apitypes.RuleContent{SilentMinutes: 5})
	h := b.healthy(noon, minutes(30), silentFrom(10, 30, r01))
	for i := range h[12:] {
		h[12+i].Senders = []model.Sender{{Time: h[12+i].Collector.Time, Address: addr("192.0.2.9"), Format: "ipfix", Packets: 9}}
	}
	b.put(h)
	b.check(minutes(20))
	a := b.list(reader, "open")
	if len(a) != 1 || !strings.Contains(a[0].Why, "may send from another address now") || strings.Contains(a[0].Why, "192.0.2.9") {
		t.Errorf("%+v", a)
	}
}

// TestContactWhileTheWorkerWasAway: contact in the time when flo-worker did not run is found afterward.
func TestContactWhileTheWorkerWasAway(t *testing.T) {
	b := newBench(t)
	b.threat()
	b.rule("contact", apitypes.RuleContent{})
	from := noon.Add(-5 * time.Hour)
	b.put(b.healthy(from, last), b.talk(user, threat, 1e6, from.Add(30*time.Minute), from.Add(32*time.Minute)))
	if r := b.check(from.Add(20 * time.Minute)); r.Opened != 0 {
		t.Fatalf("%+v", r)
	}
	if r := b.check(noon); r.Opened != 1 {
		t.Errorf("the contact at 07:30 opened nothing at noon: %+v", r)
	}
	if a := one(t, b.list(operator, "open")); a.Focus.Time.From.After(from.Add(30 * time.Minute)) {
		t.Errorf("the chart begins at %s, after the contact", a.Focus.Time.From.Format("15:04"))
	}
	if r := b.check(minutes(1)); r.Closed != 1 {
		t.Errorf("there was no contact for hours: %+v", r)
	}
}

// TestWithoutEarlierWeeks: flo is new, so nothing is usual yet.
func TestWithoutEarlierWeeks(t *testing.T) {
	b := newBench(t)
	id := b.rule("unusual", apitypes.RuleContent{Times: 2, Minimum: 1000})
	b.put(b.healthy(noon.AddDate(0, 0, -7), noon.AddDate(0, 0, -7).Add(2*time.Hour)), b.talk(user, server, 1e6, noon.AddDate(0, 0, -7), noon.AddDate(0, 0, -7).Add(2*time.Hour)))
	b.put(b.healthy(noon, last), b.talk(user, server, 900e6, noon, last))
	if r := b.check(minutes(30)); r.Opened != 0 || r.Problems != 1 || !strings.Contains(b.problem(id), "does not know yet what is usual") {
		t.Errorf("one earlier week was enough: %+v %q", r, b.problem(id))
	}
}

// TestTheFlowDatabaseIsAway: every rule says so, and what is open stays.
func TestTheFlowDatabaseIsAway(t *testing.T) {
	b := newBench(t)
	id := b.rule("router", apitypes.RuleContent{SilentMinutes: 5})
	b.put(b.healthy(noon, last, silentFrom(10, 90, r01)))
	if r := b.check(minutes(20)); r.Opened != 1 {
		t.Fatalf("%+v", r)
	}
	flows := b.o.Flows
	gone, stop := closedPool(t)
	defer stop()
	b.o.Flows = gone
	if r := b.check(minutes(21)); r.Closed != 0 || r.Problems != 1 || b.problem(id) == "" {
		t.Errorf("%+v %q", r, b.problem(id))
	}
	b.o.Flows = flows
	if r := b.check(minutes(22)); r.Closed != 0 || r.Problems != 0 || len(b.list(operator, "open")) != 1 {
		t.Errorf("%+v", r)
	}
}

// TestLessAtACenterWhileOneSiteIsSilent: DC1 gets most of its traffic from S01. When only S01 is silent, a part of the coverage
// is gone and much more of the traffic.
func TestLessAtACenterWhileOneSiteIsSilent(t *testing.T) {
	b := newBench(t)
	id := b.rule("traffic", apitypes.RuleContent{Under: 10e6, ForMinutes: 5, Focus: apitypes.Focus{Selection: site("201"), Direction: "in"}})
	b.put(b.healthy(noon, last, silentFrom(10, 40, r01)), b.talk(user, server, 50e6, noon, minutes(10)), b.talk(user, server, 50e6, minutes(40), last), b.talk("198.18.1.10", server, 1e6, noon, last))
	if opened, _ := b.watch(minutes(5), minutes(50), time.Minute); len(opened) != 0 {
		t.Errorf("it opened at %v", opened)
	}
	b.check(minutes(20))
	if b.problem(id) == "" {
		t.Error("the rule does not say that it cannot be judged")
	}
}

// TestARuleWithoutATurn keeps its place in the line: a slow rule must not keep the others from ever being judged.
func TestARuleWithoutATurn(t *testing.T) {
	b := newBench(t)
	first, second := b.rule("router", apitypes.RuleContent{SilentMinutes: 5}), b.rule("router", apitypes.RuleContent{SilentMinutes: 5})
	b.put(b.healthy(noon.Add(-10*time.Minute), last))
	b.check(noon)
	rules, err := b.rules(t.Context())
	must(t, err)
	over, stop := context.WithCancel(t.Context())
	stop()
	for i, run := range []context.Context{t.Context(), over} {
		if _, _, _, err := b.one(run, t.Context(), rules[i], minutes(1).Add(late)); err != nil {
			t.Fatal(err)
		}
	}
	if b.problem(first) != "" || !strings.Contains(b.problem(second), "no time left") {
		t.Errorf("%q, %q", b.problem(first), b.problem(second))
	}
	if rules, err = b.rules(t.Context()); err != nil || rules[0].id != second {
		t.Errorf("the rule without a turn is not the first one now: %v", err)
	}
}

// TestWithoutSettings: right after a start nobody knows a router yet. That ends no alert.
func TestWithoutSettings(t *testing.T) {
	b := newBench(t)
	id := b.rule("router", apitypes.RuleContent{SilentMinutes: 5})
	b.open(id, noon, cause{key: "silent:301", title: "s01-wan-r01 is silent"})
	b.o.Settings = fake.Settings{S: new(model.Settings)}
	if r := b.check(minutes(1)); r.Closed != 0 || r.Problems != 1 {
		t.Errorf("%+v", r)
	}
}
