package counting

import (
	"math/rand/v2"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/counting/madeup"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const dc1, dc2, s01, dmz, vpn, plain = 101, 102, 103, 104, 105, 106

// twoGateways are DC1 and DC2, each with an inside router. A DMZ and a VPN lie behind the firewall of DC1, and plain is a DMZ there
// whose site does not say so.
func twoGateways() *model.Settings {
	inside := func(id, router uint32) []model.Interface {
		return []model.Interface{{ID: id, Router: router, Role: model.RoleRouter, Indexes: always(1)}, {ID: id + 1, Router: router, Role: model.RoleFirewall, Indexes: always(2)}}
	}
	return &model.Settings{
		Sites: []model.Site{{ID: dc1, Kind: model.Gateway}, {ID: dc2, Kind: model.Gateway}, {ID: s01, Kind: model.FieldSite}, {ID: dmz, Kind: model.DataCenter, Gateways: []uint32{dc1}},
			{ID: vpn, Kind: model.FieldSite, Gateways: []uint32{dc1}}, {ID: plain, Kind: model.DataCenter}},
		Routers:    []model.Router{{ID: 301, Site: dc1}, {ID: 302, Site: dc2}},
		Interfaces: slices.Concat(inside(501, 301), inside(511, 302)),
	}
}

// Three things arrive from a firewall: answers of the Internet, traffic of a DMZ or a VPN behind it, and inside traffic that it turned back.
func TestWhatArrivesFromAFirewall(t *testing.T) {
	c := New(twoGateways())
	for _, x := range []struct {
		what   string
		router uint32
		role   model.Role
		site   uint32
		scope  model.Scope
		want   model.Mark
	}{
		{"the Internet answers", 301, model.RoleFirewall, model.SiteOutside, model.ScopeInternet, model.Counted},
		{"a server of the DMZ sends", 301, model.RoleFirewall, dmz, model.ScopePrivate, model.Counted},
		{"a person on the VPN sends", 301, model.RoleFirewall, vpn, model.ScopePrivate, model.Counted},
		{"a server of the DMZ with a public address of its own sends", 301, model.RoleFirewall, dmz, model.ScopeRegisteredRaw, model.Counted},
		{"the firewall turns back what S01 sent", 301, model.RoleFirewall, s01, model.ScopePrivate, model.Kept},
		{"the firewall of the other gateway turns back what the DMZ sent", 302, model.RoleFirewall, dmz, model.ScopePrivate, model.Kept},
		{"a DMZ whose site does not say where it lies", 301, model.RoleFirewall, plain, model.ScopePrivate, model.Kept},
		{"an address without a site", 301, model.RoleFirewall, model.SiteUnknown, model.ScopePrivate, model.Kept},
		{"the next router gets it", 301, model.RoleRouter, dmz, model.ScopePrivate, model.Kept},
	} {
		in := map[model.Role]uint32{model.RoleRouter: 1, model.RoleFirewall: 2}[x.role]
		r := &model.Record{Router: x.router, InIf: in, OutIf: 1, Exported: at}
		if port, role := c.Input(r); role != x.role || c.Mark(r, port, role, model.Facts{Site: x.site, Scope: x.scope}, model.Facts{}) != x.want {
			t.Errorf("%s: %s, want %s", x.what, c.Mark(r, port, role, model.Facts{Site: x.site, Scope: x.scope}, model.Facts{}), x.want)
		}
	}
}

// A router of the DMZ itself, wherever flo has it, counts nothing of what the DMZ sends: the same packet arrives from the firewall. The router
// can go, move or lose its role later, and the marks of the past stay the same. The coverage of what the DMZ sends is that of its gateway.
func TestARouterOfTheDMZItself(t *testing.T) {
	inDMZ := model.Facts{Site: dmz, Scope: model.ScopePrivate}
	for name, change := range map[string]func(*model.Router, *model.Interface){
		"at the DMZ":                    func(*model.Router, *model.Interface) {},
		"registered at DC1":             func(r *model.Router, _ *model.Interface) { r.Site = dc1 },
		"moved to S01":                  func(r *model.Router, _ *model.Interface) { r.Site = s01 },
		"retired":                       func(r *model.Router, _ *model.Interface) { r.Retired = true },
		"with a cloud on its far side":  func(_ *model.Router, x *model.Interface) { x.Role = model.RoleCloud },
		"with another role than before": func(_ *model.Router, x *model.Interface) { x.Role = model.RoleRouter },
		"with an index that came late":  func(_ *model.Router, x *model.Interface) { x.Indexes[0].From = time.UnixMilli(at + 1) },
	} {
		s := twoGateways()
		own, face := model.Router{ID: 303, Site: dmz}, model.Interface{ID: 521, Router: 303, Role: model.RoleHosts, Indexes: always(1)}
		change(&own, &face)
		s.Routers, s.Interfaces = append(s.Routers, own), append(s.Interfaces, face)
		c := New(s)
		for id, want := range map[uint32]model.Mark{303: model.Kept, 301: model.Counted} {
			r := &model.Record{Router: id, InIf: map[uint32]uint32{303: 1, 301: 2}[id], OutIf: 9, Exported: at}
			if in, role := c.Input(r); c.Mark(r, in, role, inDMZ, model.Facts{}) != want {
				t.Errorf("a router of the DMZ %s: at %d it is %s, want %s", name, id, c.Mark(r, in, role, inDMZ, model.Facts{}), want)
			}
		}
		if got := c.Part(301, dc1, at/minute); !slices.Equal(got.Behind, []uint32{dmz, vpn}) || !got.In || !got.Out {
			t.Errorf("a router of the DMZ %s: that of the gateway counts what %d send: %+v", name, got.Behind, got)
		}
		if got := c.Part(303, dmz, at/minute); got.Out || got.In {
			t.Errorf("a router of the DMZ %s measures %+v", name, got)
		}
		if got := Counters(s); !slices.Equal(got[dmz], []uint32{301}) || !slices.Equal(got[dc2], []uint32{302}) {
			t.Errorf("a router of the DMZ %s: the sites are counted by %v", name, got)
		}
	}
}

// The coverage goes by the site that the router has now, as the marks do: it was registered at the wrong site before.
func TestTheGatewayOfARouterThatWasCorrected(t *testing.T) {
	c := New(twoGateways())
	if got := c.Part(301, dc2, at/minute); got.Site != dc2 || !slices.Equal(got.Behind, []uint32{dmz, vpn}) {
		t.Errorf("in a minute in which it stood at DC2 it counts what %d send: %+v", got.Behind, got)
	}
	s := twoGateways()
	s.Interfaces[1].Role = model.RoleHosts // DC1 has no firewall any more
	if got := New(s).Part(301, dc1, at/minute); got.Behind != nil {
		t.Errorf("without the role firewall it counts what %d send", got.Behind)
	}
	if got := Counters(s)[dmz]; got != nil {
		t.Errorf("without the role firewall the DMZ is counted by %d", got)
	}
}

// The gateway passes what came from the firewall over the LAN to a second router. That one counts an answer of the Internet, by the rule of
// the peer router, and nothing of a VPN. So the first one counts that.
func TestASecondRouterOfTheGateway(t *testing.T) {
	s := twoGateways()
	s.Routers = append(s.Routers, model.Router{ID: 303, Site: dc1})
	s.Interfaces = append(s.Interfaces, model.Interface{ID: 521, Router: 303, Role: model.RoleHosts, Indexes: always(1), Addresses: addresses("198.18.1.2")})
	c := New(s)
	for name, x := range map[string]struct {
		src  model.Facts
		want [2]model.Mark
	}{"the Internet": {outside, [2]model.Mark{model.Kept, model.Counted}}, "the VPN": {model.Facts{Site: vpn, Scope: model.ScopePrivate}, [2]model.Mark{model.Counted, model.Kept}}} {
		first := c.Mark(&model.Record{Router: 301, InIf: 2, OutIf: 1, NextHop: netip.MustParseAddr("198.18.1.2"), Exported: at}, nil, model.RoleFirewall, x.src, model.Facts{})
		second := c.Mark(&model.Record{Router: 303, InIf: 1, OutIf: 9, Exported: at}, nil, model.RoleHosts, x.src, model.Facts{})
		if got := [2]model.Mark{first, second}; got != x.want {
			t.Errorf("from %s: %s, want %s", name, got, x.want)
		}
	}
}

// often says how often a packet counts by some settings.
func often(c *Rules, x madeup.Packet) (n int) {
	for _, r := range x.Records(0, at) {
		if in, role := c.Input(&r); c.Mark(&r, in, role, x.Src, x.To(&r)) == model.Counted {
			n++
		}
	}
	return n
}

// TestEachPacketCountsOnce: in networks of every kind, with sites behind the firewalls, no packet counts twice. One of a site behind a
// firewall counts where it arrives from there, and any other one where a counting router saw it enter.
func TestEachPacketCountsOnce(t *testing.T) {
	seen := map[int]int{}
	for seed := range uint64(400) {
		w := madeup.New(rand.New(rand.NewPCG(seed, 64)))
		c := New(&w.Settings)
		for range 200 {
			x := w.Packet()
			want := 0
			if x.Told {
				want, _ = x.Arrived(&w.Settings, x.Src.Site)
				seen[want]++
			} else if x.Seen && x.Measured(&w.Settings) {
				want = 1
			}
			if n := often(c, x); n != want || want > 1 {
				t.Fatalf("network %d: a packet of %s counts %d times, want %d: %+v", seed, x.About, n, want, x)
			}
		}
	}
	if seen[0] == 0 || seen[1] == 0 {
		t.Errorf("the networks lack a case: %v", seen)
	}
}

// TestTheMarksOfNowCountOnce: whatever people changed since, the marks by the settings of now count each packet once at most. One of a site
// behind a firewall counts as often as it arrived from there: once, or not at all.
func TestTheMarksOfNowCountOnce(t *testing.T) {
	seen := map[int]int{}
	for seed := range uint64(400) {
		w := madeup.New(rand.New(rand.NewPCG(seed, 65)))
		var all []madeup.Packet
		for range 100 {
			all = append(all, w.Packet())
		}
		for range 5 {
			w.Change()
			c := New(&w.Settings)
			for _, x := range all {
				n := often(c, x)
				arrived, lies := x.Arrived(&w.Settings, x.Src.Site)
				if n > 1 || lies && n != arrived {
					t.Fatalf("network %d: a packet of %s counts %d times, and arrived %d times from its firewall: %+v", seed, x.About, n, arrived, x)
				} else if lies {
					seen[n]++
				}
			}
		}
	}
	if len(seen) != 2 {
		t.Errorf("the changes lack a case: %v", seen)
	}
}
