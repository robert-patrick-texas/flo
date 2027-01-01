package query

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
)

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
	a := trace(t, q, apitypes.PathQuery{Near: "site/101", Far: "site/1", Time: when})
	var got []string
	for _, g := range a.Out.Gateways {
		got = append(got, fmt.Sprintf("%s %.0f %.2f %q", g.Gateway.Name, g.Bytes, g.Share, hops(apitypes.PathWay{Hops: g.Hops})))
	}
	want := []string{`DC2 5500 0.55 ["s01-wan-r01 Te0/0/1>Te0/0/0 5500" "dc2-inside-r01 Te0/0/0>Te0/0/1 5500"]`,
		`DC1 4500 0.45 ["s01-wan-r01 Te0/0/1>Te0/0/0 4500" "dc1-hub-r01 Te0/0/0>Te0/0/2 4500" "dc1-inside-r01 Te0/0/0>Te0/0/1 4500"]`}
	if !slices.Equal(got, want) || len(a.In.Gateways) != 0 || len(a.In.Hops) != 2 {
		t.Errorf("got  %q\nwant %q\nand in by %+v", got, want, a.In.Gateways)
	}
	if a := trace(t, q, apitypes.PathQuery{Near: "198.18.1.11", Far: there, Time: when}); len(a.Out.Gateways) != 0 || len(a.Out.Hops) != 2 {
		t.Errorf("by one gateway alone: %+v", a.Out)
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
	a := trace(t, querier(p, s), apitypes.PathQuery{Near: "site/101", Far: "site/1", Time: model.TimeRange{From: at(12, 0), To: at(13, 0)}})
	for way, c := range map[string]struct {
		got  []apitypes.PathGateway
		want string
	}{
		"out": {a.Out.Gateways, "Not seen 90000 0.90: s01-wan-r01 90000, dc1-hub-r01 90000|DC1 6000 0.06: s01-wan-r01 6000, dc1-inside-r01 6000|DC2 4000 0.04: s01-wan-r01 4000, dc2-inside-r01 4000"},
		"in":  {a.In.Gateways, "DC1 700 0.58: dc1-inside-r01 700|Not seen 500 0.42: dc1-hub-r01 500, s01-wan-r01 500"},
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

// pathOf gives the way in and the way out between a site and the outside.
func pathOf(t *testing.T, q *Querier, run *flogen.Run, site string, when model.TimeRange) [2]apitypes.PathWay {
	t.Helper()
	a := trace(t, q, apitypes.PathQuery{Near: "site/" + itoa(siteOf(run, site)), Far: "site/1", Time: when})
	return [2]apitypes.PathWay{a.In, a.Out}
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
