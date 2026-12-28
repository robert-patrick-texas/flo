package counting

import (
	"fmt"
	"math/rand/v2"
	"net/netip"
	"slices"
	"testing"
	"time"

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
		Sites: []model.Site{{ID: dc1, Kind: model.Gateway}, {ID: dc2, Kind: model.Gateway}, {ID: s01, Kind: model.FieldSite}, {ID: dmz, Kind: model.DataCenter, Behind: dc1},
			{ID: vpn, Kind: model.FieldSite, Behind: dc1}, {ID: plain, Kind: model.DataCenter}},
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
		if _, role := c.Input(r); role != x.role || c.Mark(r, role, model.Facts{Site: x.site, Scope: x.scope}) != x.want {
			t.Errorf("%s: %s, want %s", x.what, c.Mark(r, role, model.Facts{Site: x.site, Scope: x.scope}), x.want)
		}
	}
}

// A router of the DMZ itself counts what its servers send from the day on which its interface has its index. Until then the gateway does.
// And the coverage follows the same rule.
func TestARouterOfTheDMZItself(t *testing.T) {
	s, moved := twoGateways(), time.UnixMilli(at)
	s.Routers = append(s.Routers, model.Router{ID: 303, Site: dmz}, model.Router{ID: 304, Site: vpn, Retired: true}, model.Router{ID: 305, Site: vpn})
	s.Interfaces = append(s.Interfaces, model.Interface{ID: 521, Router: 303, Role: model.RoleHosts, Indexes: []model.IndexPeriod{{Index: 1, From: moved}}}, model.Interface{ID: 531, Router: 304, Role: model.RoleHosts, Indexes: always(1)},
		model.Interface{ID: 541, Router: 305, Role: model.RoleFirewall, Indexes: always(1)}) // a line of its own: it counts what comes in there, and not what the site sends
	c := New(s)
	mark := func(when int64, site uint32) model.Mark {
		return c.Mark(&model.Record{Router: 301, InIf: 2, Exported: when, Received: when}, model.RoleFirewall, model.Facts{Site: site, Scope: model.ScopePrivate})
	}
	if before, after := mark(at-1, dmz), mark(at, dmz); before != model.Counted || after != model.Kept {
		t.Errorf("at the gateway: %s before the DMZ has a router that counts, and %s from then on", before, after)
	}
	if got := mark(at, vpn); got != model.Counted {
		t.Errorf("a retired router counts nothing, and the gateway: %s", got)
	}
	for m, want := range map[int64][]uint32{at/minute - 1: {dmz, vpn}, at / minute: {vpn}} {
		if got := c.Part(301, dc1, m); !slices.Equal(got.Behind, want) || !got.In || !got.Out {
			t.Errorf("the router of the gateway counts what %d send, want %d: %+v", got.Behind, want, got)
		}
	}
	if got := c.Part(302, dc2, at/minute); got.Behind != nil {
		t.Errorf("nothing lies behind the firewall of DC2, and it counts what %d send", got.Behind)
	}
	s.Interfaces[1].Role = model.RoleHosts // DC1 has no firewall any more
	if got := New(s).Part(301, dc1, at/minute); got.Behind != nil {
		t.Errorf("without the role firewall it counts what %d send", got.Behind)
	}
}

// world is a made-up network of random size, and the way of each packet through it. The way is known without any role: so the test holds
// the marks against what the packet did.
type world struct {
	s        model.Settings
	r        *rand.Rand
	centers  []*place
	fields   []*place
	behind   []*place
	inside   map[*place]uint32 // the router at the firewall
	next     uint32
	entrance map[uint32]uint32 // the index of an interface by router and role
}

type place struct {
	id      uint32
	routers []uint32 // the first is the hub, the edge or the own router. A field site can have a second one on the user LAN
	line    bool     // a field site with a line of its own
	gateway *place   // whose firewall it lies behind
	told    bool     // and its site says so
}

const roles = 16

func (w *world) router(site uint32, role ...model.Role) uint32 {
	w.next++
	id := w.next
	w.s.Routers = append(w.s.Routers, model.Router{ID: id, Site: site})
	for _, x := range role {
		w.s.Interfaces = append(w.s.Interfaces, model.Interface{ID: id*roles + uint32(x), Router: id, Role: x, Indexes: always(uint32(x)), Addresses: []netip.Addr{address(id, x)}})
	}
	return id
}

func address(router uint32, x model.Role) netip.Addr {
	return netip.AddrFrom4([4]byte{198, 18, byte(router), byte(x)})
}

func (w *world) place(kind model.SiteKind, behind uint32) *place {
	p := &place{id: 101 + uint32(len(w.s.Sites))}
	w.s.Sites = append(w.s.Sites, model.Site{ID: p.id, Kind: kind, Behind: behind})
	return p
}

func newWorld(r *rand.Rand) *world {
	w := &world{r: r, inside: map[*place]uint32{}, next: 0}
	for range 1 + r.IntN(3) {
		p := w.place(model.Gateway, 0)
		p.routers = []uint32{w.router(p.id, model.RoleHosts, model.RoleWAN, model.RoleRouter)}
		w.inside[p] = w.router(p.id, model.RoleRouter, model.RoleFirewall)
		w.centers = append(w.centers, p)
	}
	for range 1 + r.IntN(4) {
		p := w.place(model.FieldSite, 0)
		p.line = r.IntN(3) == 0
		p.routers = []uint32{w.router(p.id, model.RoleHosts, model.RoleWAN, model.RoleFirewall)}
		if r.IntN(3) == 0 {
			p.routers = append(p.routers, w.router(p.id, model.RoleHosts, model.RoleWAN))
		}
		w.fields = append(w.fields, p)
	}
	for range r.IntN(5) {
		gateway := w.centers[r.IntN(len(w.centers))]
		if f := w.fields[r.IntN(len(w.fields))]; f.line && r.IntN(3) == 0 {
			gateway = f
		}
		told, number := r.IntN(4) > 0, uint32(0)
		if told {
			number = gateway.id
		}
		p := w.place([]model.SiteKind{model.FieldSite, model.DataCenter}[r.IntN(2)], number)
		p.gateway, p.told = gateway, told
		if r.IntN(4) == 0 {
			p.routers = []uint32{w.router(p.id, model.RoleHosts, model.RoleRouter)}
		}
		w.behind = append(w.behind, p)
	}
	return w
}

// hop is a packet at one router: the role of the side on which it arrives, and of the one by which it leaves.
type hop struct {
	router  uint32
	in, out model.Role
	next    netip.Addr
}

// way gives the routers that a packet crosses, and whether a router saw it enter the network where it counts.
func (w *world) way() (hops []hop, src model.Facts, enters bool, about string) {
	r := w.r
	from := func(p *place) { // through the firewall of a gateway, toward the inside
		if w.inside[p] != 0 {
			hops = append(hops, hop{w.inside[p], model.RoleFirewall, model.RoleRouter, address(p.routers[0], model.RoleRouter)}, hop{p.routers[0], model.RoleRouter, model.RoleWAN, netip.Addr{}})
		} else {
			hops = append(hops, hop{p.routers[0], model.RoleFirewall, model.RoleWAN, netip.Addr{}})
		}
	}
	src = model.Facts{Scope: model.ScopePrivate}
	switch kind := r.IntN(4); {
	case kind == 0 && len(w.behind) > 0:
		p := w.behind[r.IntN(len(w.behind))]
		about, src.Site, enters = fmt.Sprintf("site %d behind %d (told: %t)", p.id, p.gateway.id, p.told), p.id, p.told || len(p.routers) > 0
		if len(p.routers) > 0 {
			hops = append(hops, hop{p.routers[0], model.RoleHosts, model.RoleRouter, netip.Addr{}})
		}
		from(p.gateway)
	case kind == 1:
		p := w.centers[r.IntN(len(w.centers))]
		about, src, enters = "the Internet", outside, true
		if f := w.fields[r.IntN(len(w.fields))]; f.line && r.IntN(2) == 0 {
			p = f
		}
		from(p)
	case kind == 2:
		p := w.centers[r.IntN(len(w.centers))]
		about, src.Site, enters = fmt.Sprintf("servers of %d", p.id), p.id, true
		hops = append(hops, hop{p.routers[0], model.RoleHosts, model.RoleWAN, netip.Addr{}})
	default:
		p := w.fields[r.IntN(len(w.fields))]
		about, src.Site, enters = fmt.Sprintf("people of %d", p.id), p.id, true
		if len(p.routers) > 1 && r.IntN(2) == 0 { // over the LAN to the other router
			hops = append(hops, hop{p.routers[1], model.RoleHosts, model.RoleHosts, address(p.routers[0], model.RoleHosts)})
		}
		hops = append(hops, hop{p.routers[0], model.RoleHosts, model.RoleWAN, netip.Addr{}})
	}
	for range r.IntN(3) { // a firewall on the way turns it back
		p := w.centers[r.IntN(len(w.centers))]
		if src.Scope.Outside() || slices.ContainsFunc(w.behind, func(b *place) bool { return b.id == src.Site && b.gateway == p }) {
			continue // it came in there already. Only a loop of the routes sends it there again, and then it counts again: contract/flows.md
		}
		about += fmt.Sprintf(", turned back at %d", p.id)
		hops = append(hops, hop{p.routers[0], model.RoleWAN, model.RoleRouter, address(w.inside[p], model.RoleRouter)}, hop{w.inside[p], model.RoleRouter, model.RoleFirewall, netip.Addr{}})
		from(p)
	}
	to := w.fields[r.IntN(len(w.fields))]
	return append(hops, hop{to.routers[0], model.RoleWAN, model.RoleHosts, netip.Addr{}}), src, enters, about
}

// TestEachPacketCountsOnce: in networks of every kind, with sites behind the firewalls, no packet counts twice, and each one counts that a
// counting router saw enter.
func TestEachPacketCountsOnce(t *testing.T) {
	seen := map[string]int{}
	for seed := range uint64(400) {
		w := newWorld(rand.New(rand.NewPCG(seed, 64)))
		c := New(&w.s)
		for range 200 {
			hops, src, enters, about := w.way()
			counted := 0
			for _, h := range hops {
				r := &model.Record{Router: h.router, InIf: uint32(h.in), OutIf: uint32(h.out), NextHop: h.next, Exported: at}
				_, role := c.Input(r)
				if role != h.in {
					t.Fatalf("network %d: the role is %s, want %s", seed, role, h.in)
				}
				if c.Mark(r, role, src) == model.Counted {
					counted++
				}
			}
			want := 0
			if enters {
				want = 1
			}
			if counted != want {
				t.Fatalf("network %d: a packet of %s counts %d times, want %d: %+v", seed, about, counted, want, hops)
			}
			if src.Site >= model.FirstNumber && w.s.Sites[src.Site-101].Behind != 0 {
				seen[fmt.Sprint("behind, with a turn back: ", len(hops) > 5)]++
			}
		}
	}
	if len(seen) < 2 {
		t.Errorf("the networks lack a case: %v", seen)
	}
}
