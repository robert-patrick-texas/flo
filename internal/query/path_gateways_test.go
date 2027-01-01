package query

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// gates asks both questions about a path as a page does: the second one about the minutes of the first answer. Nothing new came in between, so both say the
// same of the time and of how complete it is. A list is never null.
func gates(t *testing.T, q *Querier, in apitypes.PathQuery) (*apitypes.PathAnswer, *apitypes.PathGateways) {
	t.Helper()
	a := trace(t, q, in)
	in.Time = model.TimeRange{From: a.Info.From, To: a.Info.To}
	g, err := q.PathGateways(t.Context(), reader, in)
	if err != nil {
		t.Fatalf("%+v: %v", in, err)
	}
	a.Info.TookMs, g.Info.TookMs = 0, 0
	if !reflect.DeepEqual(a.Info, g.Info) || g.Out == nil || g.In == nil {
		t.Errorf("%+v after %+v. Out %v, in %v", g.Info, a.Info, g.Out, g.In)
	}
	return a, g
}

// gateHops is hops for the way by one gateway.
func gateHops(g apitypes.PathGateway) []string {
	var w apitypes.PathWay
	for _, h := range g.Hops {
		w.Hops = append(w.Hops, apitypes.Hop{Router: h.Router, InInterface: h.InInterface, OutInterface: h.OutInterface, Bytes: h.Bytes, Sure: h.Sure, Beside: h.Beside})
	}
	return hops(w)
}

// TestPathByGateway: S01 shares the way out over two data centers, one conversation by packets, and its answers come in by one of them. Each gateway
// is a way of its own, with the routers of its own data center only.
func TestPathByGateway(t *testing.T) {
	p, s := database(t), gateways()
	x, y, back := send(s, "198.18.1.10", there, at(12, 1), 6000), send(s, "198.18.1.11", there, at(12, 2), 4000), send(s, there, "198.18.1.10", at(12, 1), 9000)
	hubOf := func(t talk) model.Flow { return t.seen(hub, 1, 3, model.RoleWAN, model.Kept) }
	store(t, p, []model.Flow{x.enters(r01), hubOf(x.part(4500)), x.part(4500).leaves(inside), x.part(1500).leaves(inside2), y.enters(r01), y.leaves(inside2),
		back.comesIn(inside2), back.seen(r01, 1, 2, model.RoleWAN, model.Kept)})
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	when := model.TimeRange{From: at(12, 0), To: at(13, 0)}
	a, by := gates(t, q, apitypes.PathQuery{Near: "site/101", Far: "site/1", Time: when})
	var got []string
	for _, g := range by.Out {
		got = append(got, fmt.Sprintf("%s %.0f %.2f %q", g.Gateway.Name, g.Bytes, g.Share, gateHops(g)))
	}
	want := []string{`DC2 5500 0.55 ["s01-wan-r01 Te0/0/1>Te0/0/0 5500" "dc2-inside-r01 Te0/0/0>Te0/0/1 5500"]`,
		`DC1 4500 0.45 ["s01-wan-r01 Te0/0/1>Te0/0/0 4500" "dc1-hub-r01 Te0/0/0>Te0/0/2 4500" "dc1-inside-r01 Te0/0/0>Te0/0/1 4500"]`}
	if !slices.Equal(got, want) || !a.ByGateway || len(by.In) != 0 || len(a.In.Hops) != 2 {
		t.Errorf("got  %q\nwant %q\nand in by %+v. There is more to ask: %v", got, want, by.In, a.ByGateway)
	}
	if a, by := gates(t, q, apitypes.PathQuery{Near: "198.18.1.11", Far: there, Time: when}); a.ByGateway || len(by.Out)+len(by.In) != 0 || len(a.Out.Hops) != 2 {
		t.Errorf("by one gateway alone: %+v, %+v", a, by)
	}
}

// TestAPathThatNoFirewallSaw: most of the traffic passes a router of DC1, and no router at a firewall saw it go. It is a way of its own, and not gone.
func TestAPathThatNoFirewallSaw(t *testing.T) {
	p, s := database(t), gateways()
	x, y, z := send(s, "198.18.1.10", there, at(12, 1), 6000), send(s, "198.18.1.11", there, at(12, 2), 4000), send(s, "198.18.1.12", there, at(12, 3), 90000)
	back := send(s, there, "198.18.1.12", at(12, 3), 500) // nobody saw it enter
	store(t, p, []model.Flow{x.enters(r01), x.leaves(inside), y.enters(r01), y.leaves(inside2), z.enters(r01), z.seen(hub, 1, 3, model.RoleWAN, model.Kept),
		send(s, there, "198.18.1.10", at(12, 1), 700).comesIn(inside), back.seen(hub, 3, 1, model.RoleRouter, model.Kept), back.seen(r01, 1, 2, model.RoleWAN, model.Kept)})
	healthy(t, p, at(8, 0), at(15, 0), nil)
	a, by := gates(t, querier(p, s), apitypes.PathQuery{Near: "site/101", Far: "site/1", Time: model.TimeRange{From: at(12, 0), To: at(13, 0)}})
	if !a.ByGateway {
		t.Error("the first answer does not say that there is more to ask")
	}
	for way, c := range map[string]struct {
		got  []apitypes.PathGateway
		want string
	}{
		"out": {by.Out, "Not seen 90000 0.90: s01-wan-r01 90000, dc1-hub-r01 90000|DC1 6000 0.06: s01-wan-r01 6000, dc1-inside-r01 6000|DC2 4000 0.04: s01-wan-r01 4000, dc2-inside-r01 4000"},
		"in":  {by.In, "DC1 700 0.58: dc1-inside-r01 700|Not seen 500 0.42: dc1-hub-r01 500, s01-wan-r01 500"},
	} {
		var got []string
		for _, g := range c.got {
			var saw []string
			for _, h := range g.Hops {
				saw = append(saw, fmt.Sprintf("%s %.0f", h.Router.Name, h.Bytes))
			}
			got = append(got, fmt.Sprintf("%s %.0f %.2f: %s", g.Gateway.Name, g.Bytes, g.Share, strings.Join(saw, ", ")))
		}
		if strings.Join(got, "|") != c.want {
			t.Errorf("%s: got  %q\nwant %q", way, strings.Join(got, "|"), c.want)
		}
	}
}

// TestTwoSitesInsideHaveNoGateway: the traffic between them passes the firewalls of two data centers, as that of a site behind both does. Only traffic with the
// outside has a gateway. So the first answer does not send anybody to ask for them, and the second question reads no records for nothing.
func TestTwoSitesInsideHaveNoGateway(t *testing.T) {
	p, s := database(t), gateways()
	x := send(s, "198.18.1.10", "198.18.2.10", at(12, 1), 6000)
	store(t, p, []model.Flow{x.enters(r01), x.part(3000).leaves(inside), x.part(3000).leaves(inside2)})
	q := querier(p, s)
	for _, ends := range [][2]string{{"site/101", "site/102"}, {"198.18.1.10", "198.18.2.10"}} {
		in := apitypes.PathQuery{Near: ends[0], Far: ends[1], Time: model.TimeRange{From: at(12, 0), To: at(13, 0)}}
		a := trace(t, q, in)
		if before := readsOf(t, p, "flow"); a.ByGateway || len(a.Out.Hops) != 3 {
			t.Errorf("%v: there is more to ask: %v, after %q", ends, a.ByGateway, hops(a.Out))
		} else if _, by := gates(t, q, in); len(by.Out)+len(by.In) != 0 || readsOf(t, p, "flow") != before {
			t.Errorf("%v: %+v, after %d more statements that read the flow records", ends, by, readsOf(t, p, "flow")-before)
		}
	}
}

// TestTheSelectionHidesNoGateway: a label has ranges at S01 and outside. Who selects it beside two ends still asks about traffic with the outside.
func TestTheSelectionHidesNoGateway(t *testing.T) {
	p, s := database(t), gateways()
	s.Ranges = append(s.Ranges, model.Range{Number: 1099, Prefix: prefix("203.0.113.192/28"), Parent: model.RangeInternet, Since: begin.AddDate(-1, 0, 0), Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet, Label: contractors})
	x, y := send(s, "198.18.1.130", there, at(12, 1), 6000), send(s, "198.18.1.131", there, at(12, 2), 4000)
	store(t, p, []model.Flow{x.enters(r01), x.leaves(inside), y.enters(r01), y.leaves(inside2)})
	q := querier(p, s)
	for _, c := range []struct{ near, far, field string }{{"site/101", "site/1", "label"}, {"site/101", "site/1", "far.label"}, {"site/1", "site/101", "label"}} {
		in := apitypes.PathQuery{Near: c.near, Far: c.far, Selection: []model.Term{{Field: c.field, Values: []string{itoa(contractors)}}}, Time: model.TimeRange{From: at(12, 0), To: at(13, 0)}}
		if a, by := gates(t, q, in); !a.ByGateway || len(by.Out)+len(by.In) != 2 {
			t.Errorf("%+v: there is more to ask: %v, and the answer has %d ways out and %d in", c, a.ByGateway, len(by.Out), len(by.In))
		}
	}
}

// gatesOf gives the gateways of the way in and of the way out between a site and the outside.
func gatesOf(t *testing.T, q *Querier, run *flogen.Run, site string, when model.TimeRange) [2][]apitypes.PathGateway {
	t.Helper()
	_, by := gates(t, q, apitypes.PathQuery{Near: "site/" + itoa(siteOf(run, site)), Far: "site/1", Time: when})
	return [2][]apitypes.PathGateway{by.In, by.Out}
}

// twoExits is S01 to the outside, a transfer at the end of each minute and 10 seconds longer. They take turns by DC1, by DC2 and by both, and each has more bytes
// than the one before it.
func twoExits(s *model.Settings, from, to time.Time) (flows []model.Flow) {
	for m := from; m.Before(to); m = m.Add(time.Minute) {
		n := uint64(m.Unix() / 60 % 1440)
		x := send(s, "198.18.1.10", there, m.Add(50*time.Second), 8000*n)
		x.sport = uint16(40000 + n)
		flows = append(flows, x.enters(r01))
		switch n % 3 {
		case 0:
			flows = append(flows, x.seen(hub, 1, 3, model.RoleWAN, model.Kept), x.leaves(inside))
		case 1:
			flows = append(flows, x.leaves(inside2))
		case 2:
			flows = append(flows, x.part(6000*n).seen(hub, 1, 3, model.RoleWAN, model.Kept), x.part(6000*n).leaves(inside), x.part(2000*n).leaves(inside2))
		}
	}
	return flows
}

// TestTheGatewaysAddUpToTheWay: the second question comes some minutes after the first one, and new flows came. It has the minutes of the first answer, so at each
// router the gateways add up to what the first answer said, to the byte. The last hour is then another one.
func TestTheGatewaysAddUpToTheWay(t *testing.T) {
	p, s, clock := database(t), gateways(), new(model.TestClock)
	clock.Set(now)
	q := querier(p, s, func(o *Options) { o.Clock = clock })
	store(t, p, twoExits(s, at(13, 30), at(15, 0)))
	in := apitypes.PathQuery{Near: "site/101", Far: "site/1", Time: model.TimeRange{Last: "1h"}}
	a := trace(t, q, in)
	storeBatch(t, p, twoExits(s, at(15, 0), at(15, 5)), 1, 2)
	clock.Add(5 * time.Minute)
	sums := func(when model.TimeRange) map[string]float64 {
		in.Time = when
		by, err := q.PathGateways(t.Context(), reader, in)
		if err != nil || len(by.Out) != 2 {
			t.Fatalf("%+v, %v", by, err)
		}
		sum := map[string]float64{}
		for _, g := range by.Out {
			for _, h := range g.Hops {
				sum[h.Router.Name] += h.Bytes
			}
			sum["gateways"] += g.Bytes
		}
		return sum
	}
	whole := map[string]float64{}
	for _, h := range a.Out.Hops {
		whole[h.Router.Name] = h.Bytes
	}
	whole["gateways"] = whole["s01-wan-r01"]
	if got := sums(model.TimeRange{From: a.Info.From, To: a.Info.To}); !a.ByGateway || len(whole) != 5 || !maps.Equal(got, whole) {
		t.Errorf("the gateways add up to %v, and the way has %v", got, whole)
	}
	if got := sums(model.TimeRange{Last: "1h"}); got["gateways"] == whole["gateways"] {
		t.Error("another hour has the same bytes, so this test shows nothing")
	}
}

// TestTheSightsAreReadOnce: the second question finds what the first one read of the routers, also when flows of later minutes came. It reads the records once, to
// divide them. A late flow of these minutes is not forgotten.
func TestTheSightsAreReadOnce(t *testing.T) {
	p, s := database(t), gateways()
	q := querier(p, s)
	store(t, p, twoExits(s, at(13, 0), at(14, 0)))
	in := apitypes.PathQuery{Near: "site/101", Far: "site/1", Time: model.TimeRange{From: at(13, 0), To: at(14, 0)}}
	read := uint64(0)
	reads := func(what string, want uint64) {
		t.Helper()
		all := readsOf(t, p, "flow")
		if all-read != want {
			t.Errorf("%s: %d statements read the flow records, want %d", what, all-read, want)
		}
		read = all
	}
	second := func() (bytes float64) {
		t.Helper()
		by, err := q.PathGateways(t.Context(), reader, in)
		if err != nil || len(by.Out) != 2 {
			t.Fatalf("%+v, %v", by, err)
		}
		return by.Out[0].Bytes + by.Out[1].Bytes
	}
	trace(t, q, in)
	reads("the first question", 2)
	storeBatch(t, p, twoExits(s, at(14, 0), at(14, 5)), 1, 2)
	before := second()
	reads("the second question, after flows of later minutes", 1)
	late := send(s, "198.18.1.11", there, at(13, 30), 500)
	storeBatch(t, p, []model.Flow{late.enters(r01), late.leaves(inside)}, 1, 3)
	if after := second(); after != before+500 {
		t.Errorf("%.0f bytes, and %.0f after a late flow of 500", before, after)
	}
	reads("the second question, after a late flow", 2)
}

// TestBothQuestionsHaveTheLimits: each of the two waits in the line, and ends when it reads too many records.
func TestBothQuestionsHaveTheLimits(t *testing.T) {
	p, s := database(t), gateways()
	store(t, p, twoExits(s, at(13, 0), at(14, 0)))
	in := apitypes.PathQuery{Near: "site/101", Far: "site/1", Time: model.TimeRange{From: at(13, 0), To: at(14, 0)}}
	for code, change := range map[string]func(*Limits){"not_possible": func(l *Limits) { l.ReadRecords = 10 }, "busy": func(l *Limits) { l.PerAccount, l.Timeout = 0, 50*time.Millisecond }} {
		q := querier(p, s, func(o *Options) {
			l := o.Limits()
			change(&l)
			o.Limits = func() Limits { return l }
		})
		_, first := q.Path(t.Context(), reader, in)
		_, second := q.PathGateways(t.Context(), reader, in)
		if string(problem(first).Code) != code || string(problem(second).Code) != code {
			t.Errorf("%v and %v, want %s", first, second, code)
		}
	}
}

// TestARouterThatTheOtherWayPassesALittle: all that comes back passes S02, and a fifteenth of what goes out. The answer says so of that router, so
// that nobody looks for a route of one way alone.
func TestARouterThatTheOtherWayPassesALittle(t *testing.T) {
	p, s := database(t), linked()
	keep := func(from time.Time, little int) {
		var flows []model.Flow
		for n := range 60 {
			m := from.Add(time.Duration(n) * time.Minute)
			up := between(s, "198.18.1.10", "198.18.200.5", m, 6000)
			if n < little {
				flows = append(flows, detour(up)...)
			} else {
				flows = append(flows, nextHops(up.flows())...)
			}
			flows = append(flows, detour(between(s, "198.18.200.5", "198.18.1.10", m, 90_000))...)
		}
		store(t, p, flows)
	}
	keep(at(10, 0), 4)
	keep(at(11, 0), 0)
	healthy(t, p, at(9, 0), at(15, 0), nil)
	q := querier(p, s)
	for hour, little := range map[int]bool{10: true, 11: false} {
		when := model.TimeRange{From: at(hour, 0), To: at(hour+1, 0)}
		a := trace(t, q, apitypes.PathQuery{Near: "site/101", Far: "site/201", Time: when})
		for _, h := range append(a.Out.Hops, a.In.Hops...) {
			back := h.Router.Name == "s02-wan-r01" && h.Bytes > 1e6
			if h.Only != back || h.Little != (back && little) {
				t.Errorf("at %d: %+v", hour, h)
			}
		}
		want := map[bool]string{true: "s02-wan-r01"}[little]
		d, err := q.PathDifferences(t.Context(), reader, model.Focus{Time: when})
		if err != nil || len(d.Items) != 1 || names(d.Items[0].Out) != "s01-wan-r01 dc1-hub-r01" || names(d.Items[0].In) != "dc1-hub-r01 s02-wan-r01 s01-wan-r01" || names(d.Items[0].OutLittle) != want || names(d.Items[0].InLittle) != "" {
			t.Errorf("at %d: %+v, %v", hour, d, err)
		}
	}
}
