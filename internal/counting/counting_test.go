package counting

import (
	"cmp"
	"net/netip"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

const at = 1_798_279_200_000 // 2026-12-26 10:00:00 UTC

var outside = model.Facts{Site: model.SiteOutside, Scope: model.ScopeInternet}

func addresses(texts ...string) (out []netip.Addr) {
	for _, t := range texts {
		out = append(out, netip.MustParseAddr(t))
	}
	return out
}

func always(index uint32) []model.IndexPeriod {
	return []model.IndexPeriod{{Index: index, From: time.UnixMilli(0)}}
}

// Each role, from a source inside and from one outside: the table "Interface roles" of data-model.md.
func TestRoles(t *testing.T) {
	for role, want := range map[model.Role]struct{ inside, outer model.Mark }{
		model.RoleHosts:    {model.Counted, model.Counted},
		model.RoleCloud:    {model.Counted, model.Counted},
		model.RoleFirewall: {model.Kept, model.Counted},
		model.RoleWAN:      {model.Kept, model.Kept},
		model.RoleRouter:   {model.Kept, model.Kept},
		model.RoleTunnel:   {model.Kept, model.Kept},
		model.RoleOutside:  {model.Outside, model.Outside},
		model.RoleUnused:   {model.Kept, model.Kept},
		model.RoleNotSet:   {model.Kept, model.Kept},
	} {
		c := New(&model.Settings{Routers: []model.Router{{ID: 301, Site: 101}}, Interfaces: []model.Interface{{ID: 501, Router: 301, Role: role, Indexes: always(1)}}})
		r := &model.Record{Router: 301, InIf: 1, OutIf: 2, Exported: at}
		in, got := c.Input(r)
		if in == nil || in.ID != 501 || got != role {
			t.Fatalf("%s: the input interface is %v with the role %s", role, in, got)
		}
		for scope := model.ScopePrivate; scope <= model.ScopeNone; scope++ {
			mark := want.inside
			if scope == model.ScopeInternet {
				mark = want.outer
			}
			if got := c.Mark(r, in, role, model.Facts{Scope: scope}, model.Facts{}); got != mark {
				t.Errorf("%s from an address with the scope %s: %s, want %s", role, scope, got, mark)
			}
		}
		leaving := *r
		leaving.Leaving = true
		if got := c.Mark(&leaving, in, role, outside, model.Facts{}); got != model.Extra {
			t.Errorf("%s, metered on leaving: %s", role, got)
		}
		if got := c.Mark(&model.Record{Bytes: 1<<64 - 1500, Packets: 3}, in, role, outside, model.Facts{}); got != model.Extra {
			t.Errorf("%s, with more bytes than its packets can have: %s", role, got)
		}
	}
}

func TestInputWithoutARole(t *testing.T) {
	moved := time.UnixMilli(at)
	c := New(&model.Settings{Routers: []model.Router{{ID: 301, Site: 101}}, Interfaces: []model.Interface{
		{ID: 501, Router: 301, Role: model.RoleHosts, Indexes: []model.IndexPeriod{{Index: 1, From: moved.Add(-time.Hour), To: &moved}, {Index: 2, From: moved}}},
		{ID: 502, Router: 301, Role: model.RoleWAN, Indexes: []model.IndexPeriod{{Index: 2, From: moved.Add(-time.Hour), To: &moved}, {Index: 1, From: moved}}},
		{ID: 503, Router: 999, Role: model.RoleHosts, Indexes: always(1)},
	}})
	for _, x := range []struct {
		name string
		r    model.Record
		id   uint32
		role model.Role
	}{
		{"before the restart", model.Record{Router: 301, InIf: 1, Exported: at - 1000}, 501, model.RoleHosts},
		{"after it", model.Record{Router: 301, InIf: 1, Exported: at}, 502, model.RoleWAN},
		{"after it, by a clock that is behind", model.Record{Router: 301, InIf: 1, Exported: at - 90_000, ClockShift: 90_000, Clock: 90_000}, 502, model.RoleWAN},
		{"after it, by a clock that is behind too little for a shift", model.Record{Router: 301, InIf: 1, Exported: at - 45_000, Clock: 45_000}, 502, model.RoleWAN},
		{"before it, though the measure of its clock is a second too high", model.Record{Router: 301, InIf: 1, Exported: at - 500, Clock: 900, Received: at - 100}, 501, model.RoleHosts},
		{"before the first period", model.Record{Router: 301, InIf: 1, Exported: at - 7_200_000}, 0, model.RoleNotSet},
		{"an index that nobody knows", model.Record{Router: 301, InIf: 9, Exported: at}, 0, model.RoleNotSet},
		{"the router itself", model.Record{Router: 301, Exported: at}, 0, model.RoleUnused},
		{"a router that is not in the settings", model.Record{Router: 302, InIf: 1, Exported: at}, 0, model.RoleNotSet},
	} {
		x.r.Received = cmp.Or(x.r.Received, at+86_400_000)
		in, role := c.Input(&x.r)
		if role != x.role || (in == nil) != (x.id == 0) || in != nil && in.ID != x.id {
			t.Errorf("%s: %v with the role %s, want %d with %s", x.name, in, role, x.id, x.role)
		}
		if x.id == 0 && c.Mark(&x.r, in, role, outside, model.Facts{}) != model.Kept {
			t.Errorf("%s: it counts", x.name)
		}
	}
}

// The peer router rule: a record is kept only when another router counts the same packet.
func TestPeerRouter(t *testing.T) {
	s := &model.Settings{
		Routers: []model.Router{{ID: 301, Site: 101}, {ID: 302, Site: 101}, {ID: 303, Site: 101, Retired: true}, {ID: 304, Site: 102}},
		Interfaces: []model.Interface{
			{ID: 501, Router: 301, Role: model.RoleHosts, Indexes: always(1), Addresses: addresses("198.18.1.1", "198.18.1.254", "fe80::1", "fe80::a")},
			{ID: 502, Router: 301, Role: model.RoleRouter, Indexes: always(2), Addresses: addresses("198.18.2.1", "fe80::1")},
			{ID: 503, Router: 301, Role: model.RoleCloud, Indexes: always(3), Addresses: addresses("198.18.3.1")},
			{ID: 511, Router: 302, Role: model.RoleHosts, Indexes: always(1), Addresses: addresses("198.18.1.2", "198.18.1.254")},
			{ID: 512, Router: 302, Role: model.RoleRouter, Indexes: always(2), Addresses: addresses("198.18.2.2")},
			{ID: 514, Router: 302, Role: model.RoleWAN, Indexes: always(4)},
			{ID: 521, Router: 303, Role: model.RoleHosts, Indexes: always(1), Addresses: addresses("198.18.1.3")},
			{ID: 531, Router: 304, Role: model.RoleHosts, Indexes: always(1), Addresses: addresses("198.18.4.1")},
		},
	}
	c := New(s)
	for _, x := range []struct {
		name string
		next string
		out  uint32
		role model.Role
		want model.Mark
	}{
		{"no next hop", "", 1, model.RoleHosts, model.Counted},
		{"the hosts interface of the peer", "198.18.1.1", 1, model.RoleHosts, model.Kept},
		{"the same, from a cloud", "198.18.1.1", 1, model.RoleCloud, model.Kept},
		{"its cloud interface", "198.18.3.1", 1, model.RoleHosts, model.Kept},
		{"an address that both share", "198.18.1.254", 1, model.RoleHosts, model.Kept},
		{"its router interface, which counts nothing", "198.18.2.1", 2, model.RoleHosts, model.Counted},
		{"an interface of its own", "198.18.1.2", 1, model.RoleHosts, model.Counted},
		{"a retired router", "198.18.1.3", 1, model.RoleHosts, model.Counted},
		{"a router of another site", "198.18.4.1", 1, model.RoleHosts, model.Counted},
		{"link-local, on one interface", "fe80::a", 1, model.RoleHosts, model.Kept},
		{"link-local, on one interface, but this is the provider's router on another link", "fe80::a", 4, model.RoleHosts, model.Counted},
		{"link-local, over a link that the settings do not have", "fe80::a", 9, model.RoleHosts, model.Counted},
		{"link-local, on two: over the LAN", "fe80::1", 1, model.RoleHosts, model.Kept},
		{"link-local, on two: over the link between the routers", "fe80::1", 2, model.RoleHosts, model.Counted},
		{"from the site's own line to the Internet, over the LAN to the peer", "198.18.1.1", 1, model.RoleFirewall, model.Kept},
		{"from the firewall, to a router that does not count it", "198.18.2.1", 2, model.RoleFirewall, model.Counted},
	} {
		r := &model.Record{Router: 302, InIf: 9, OutIf: x.out, Exported: at}
		if x.next != "" {
			r.NextHop = netip.MustParseAddr(x.next)
		}
		if got := c.Mark(r, nil, x.role, outside, model.Facts{}); got != x.want {
			t.Errorf("%s: %s, want %s", x.name, got, x.want)
		}
	}
}

// A site edge can have the WAN, the Internet and a cloud security service at once. The interface decides, and not the router.
func TestASiteWithSeveralWaysToTheInternet(t *testing.T) {
	c := New(&model.Settings{Routers: []model.Router{{ID: 301, Site: 101}}, Interfaces: []model.Interface{
		{ID: 501, Router: 301, Name: "the user LAN", Role: model.RoleHosts, Indexes: always(1)},
		{ID: 502, Router: 301, Name: "a tunnel to the data center", Role: model.RoleTunnel, Indexes: always(2)},
		{ID: 503, Router: 301, Name: "a tunnel to a cloud security service", Role: model.RoleFirewall, Indexes: always(3)},
		{ID: 504, Router: 301, Name: "the line to the Internet", Role: model.RoleFirewall, Indexes: always(4)},
	}})
	for _, x := range []struct {
		what string
		in   uint32
		src  model.Scope
		want model.Mark
	}{
		{"a person sends, whichever way it leaves", 1, model.ScopePrivate, model.Counted},
		{"the data center answers: it counted where it entered", 2, model.ScopePrivate, model.Kept},
		{"the Internet answers through the service", 3, model.ScopeInternet, model.Counted},
		{"a remote person comes through the service: not counted, unless its site lies behind this firewall (D-64)", 3, model.ScopePrivate, model.Kept},
		{"the Internet answers on the line", 4, model.ScopeInternet, model.Counted},
		{"the outer packet of a tunnel, whose far end has a range", 4, model.ScopeRegisteredRaw, model.Kept},
		{"the same without that range counts twice", 4, model.ScopeInternet, model.Counted},
	} {
		r := &model.Record{Router: 301, InIf: x.in, OutIf: 1, Exported: at}
		if in, role := c.Input(r); c.Mark(r, in, role, model.Facts{Scope: x.src}, model.Facts{}) != x.want {
			t.Errorf("%s: %s, want %s", x.what, c.Mark(r, in, role, model.Facts{Scope: x.src}, model.Facts{}), x.want)
		}
	}
}
