package alerts

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// slowNames is a DNS server that answers after the end of every question.
type slowNames struct{ fake.Directory }

func (slowNames) HostNames(ctx context.Context, _ []netip.Addr) (map[netip.Addr]string, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// TestASlowRuleStopsNoOther: a rule that needs more than the time of a run goes to the end of the line.
func TestASlowRuleStopsNoOther(t *testing.T) {
	b := newBench(t)
	slow, fast := b.rule("fan-out", apitypes.RuleContent{Contacts: 2}), b.rule("router", apitypes.RuleContent{SilentMinutes: 5})
	b.put(b.healthy(noon.Add(-time.Hour), last, silentFrom(10, 90, r01)), b.scan(user, "198.18.1.", 5, minutes(9)))
	b.o.Query = query.New(query.Options{Pool: b.o.Flows, Settings: b.o.Settings, Clock: b.clock, Directory: slowNames{}, Limits: func() query.Limits {
		return query.Limits{Timeout: 20 * time.Second, Memory: 4 << 30, ReadRecords: 1e9, AtOnce: 8, PerAccount: 6, Cores: 4}
	}})
	b.judging = 1500 * time.Millisecond
	opened, _ := b.watch(minutes(20), minutes(23), time.Minute)
	if len(opened) != 1 {
		t.Errorf("the router is silent since 12:10, and the slow rule let %d alerts open", len(opened))
	}
	if p := b.problem(slow); !strings.Contains(p, "longer than") {
		t.Errorf("the slow rule says %q", p)
	}
	if p := b.problem(fast); p != "" {
		t.Errorf("the fast rule says %q", p)
	}
}

// TestARunEndsInTime: the next run begins a minute later.
func TestARunEndsInTime(t *testing.T) {
	if l := usualLimits; l.judging+l.sending+l.oneSend >= Every {
		t.Errorf("a run can take %s", l.judging+l.sending+l.oneSend)
	}
}

// TestNothingIsKnown: no flows and no measures for two hours. Every kind of rule says that it cannot be judged.
func TestNothingIsKnown(t *testing.T) {
	b := newBench(t)
	b.threat()
	from := noon.Add(-3 * time.Hour)
	b.put(b.healthy(from, from.Add(time.Hour)), b.talk(user, server, 1e6, from, from.Add(time.Hour)))
	ids := map[string]int64{}
	for kind, c := range map[string]apitypes.RuleContent{
		"traffic": {Over: 800e6}, "unusual": {Times: 2}, "circuit": {Percent: 80}, "router": {SilentMinutes: 10}, "contact": {}, "fan-out": {Contacts: 100},
	} {
		ids[kind] = b.rule(kind, c)
	}
	if r := b.check(minutes(20)); r.Problems != len(ids) || r.Opened != 0 {
		t.Errorf("%+v", r)
	}
	for kind, id := range ids {
		if b.problem(id) == "" {
			t.Errorf("the rule of the kind %s says nothing", kind)
		}
	}
}

// TestACircuitOfASilentRouter: the other circuits of the rule are well, and this one is not known.
func TestACircuitOfASilentRouter(t *testing.T) {
	b := newBench(t)
	one, all := b.rule("circuit", apitypes.RuleContent{Percent: 90, ForMinutes: 5, Circuits: []int64{circuit01}}), b.rule("circuit", apitypes.RuleContent{Percent: 90, ForMinutes: 5})
	b.put(b.healthy(noon, last, silentFrom(10, 40, r01)), b.talk(server, "198.18.1.10", 5e6, noon, last))
	b.check(minutes(30))
	for _, id := range []int64{one, all} {
		if p := b.problem(id); !strings.Contains(p, "Flows are missing") {
			t.Errorf("the router of the circuit is silent, and the rule says %q", p)
		}
	}
	b.check(minutes(50))
	for _, id := range []int64{one, all} {
		if p := b.problem(id); p != "" {
			t.Errorf("a circuit without traffic is no gap, and the rule says %q", p)
		}
	}
}

// TestTheWorkerStopped: a rule that nobody judges has a problem, whatever it said last.
func TestTheWorkerStopped(t *testing.T) {
	b := newBench(t)
	b.put(b.healthy(noon.Add(-2*time.Hour), last))
	id, scan := b.rule("router", apitypes.RuleContent{SilentMinutes: 5}), b.rule("fan-out", apitypes.RuleContent{Contacts: 100})
	written := func(at time.Time) {
		_, err := b.pg.Exec(t.Context(), "UPDATE alert_rule SET updated_at = $1", at)
		must(t, err)
	}
	written(noon)
	for _, x := range []struct {
		at   time.Duration
		want string
	}{{time.Minute, "not judged this rule yet"}, {time.Hour, "never judged this rule"}} {
		b.clock.Set(noon.Add(x.at))
		if p := b.problem(id); !strings.Contains(p, x.want) {
			t.Errorf("%s after it was made, the rule says %q", x.at, p)
		}
	}
	if r := b.check(minutes(60)); r.Problems != 0 {
		t.Fatalf("%+v", r)
	}
	b.clock.Set(minutes(60).Add(late + 5*time.Minute))
	if p := b.problem(id); !strings.Contains(p, "5 minutes ago") || !strings.Contains(p, "flo-worker") {
		t.Errorf("5 minutes after the last run, the rule says %q", p)
	}
	if p := b.problem(scan); p != "" {
		t.Errorf("a rule that is judged each 5 minutes says %q", p)
	}
	b.clock.Set(minutes(60).Add(10 * time.Hour))
	if p := b.problem(scan); !strings.Contains(p, "9 hours ago") {
		t.Errorf("10 hours after the last run, the rule says %q", p)
	}
	written(b.clock.Now()) // someone turns it on again
	if p := b.problem(id); !strings.Contains(p, "not judged this rule yet") {
		t.Errorf("a rule that was turned on again says %q", p)
	}
}

// TestAnAmountIsNoLimit: a number of bytes depends on how long flo counts. The contract has a rate, or flows.
func TestAnAmountIsNoLimit(t *testing.T) {
	b := newBench(t)
	b.put(b.healthy(noon, last), b.talk(user, server, 1e6, noon, last))
	for _, m := range []apitypes.Measure{apitypes.MeasureBytes, apitypes.MeasurePackets, apitypes.MeasureHosts} {
		id := b.rule("traffic", apitypes.RuleContent{Over: 1, Measure: m})
		if r := b.check(minutes(30)); r.Opened != 0 {
			t.Errorf("%s: %+v", m, r)
		}
		if p := b.problem(id); !strings.Contains(p, "a rate, or flows") {
			t.Errorf("%s: the rule says %q", m, p)
		}
		_, err := b.pg.Exec(t.Context(), "UPDATE alert_rule SET deleted_at = now() WHERE id = $1", id)
		must(t, err)
	}
}

var _ model.Directory = slowNames{}
