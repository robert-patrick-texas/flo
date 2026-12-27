package settings

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// meant gives the name of the interface that an index meant at a time, as the collector works it out.
func meant(s *model.Settings, router int64, index uint32, at time.Time) string {
	for _, i := range s.Interfaces {
		for _, p := range i.Indexes {
			if i.Router == uint32(router) && p.Index == index && !at.Before(p.From) && (p.To == nil || at.Before(*p.To)) {
				return i.Name
			}
		}
	}
	return ""
}

func (b *bench) roleOf(name string) model.Role {
	for _, i := range b.published().Interfaces {
		if i.Name == name {
			return i.Role
		}
	}
	return 0
}

func (b *bench) setRole(name string, role string) {
	b.t.Helper()
	page, err := b.Interfaces.List(b.ctx, b.admin, Filter{Find: name})
	must(b.t, err)
	if len(page.Items) != 1 {
		b.t.Fatalf("%d interfaces are called %s", len(page.Items), name)
	}
	_, _, err = b.Interfaces.Update(b.ctx, b.admin, page.Items[0].Id, page.Items[0].Revision, apitypes.InterfaceInput{Role: apitypes.InterfaceRole(role)}, false)
	must(b.t, err)
}

// An interface keeps its role when the router numbers its interfaces anew, and each flow finds the interface that its
// index meant when the router sent it.
func TestTheIndexOfAnInterfaceChanges(t *testing.T) {
	b := newBench(t)
	r := b.router("s01-wan-r01", "192.0.2.1", b.site("S01"))
	_, err := b.db.Exec(b.ctx, "UPDATE router SET created_at = now() - interval '30 days'")
	must(t, err)
	old := time.Now().Add(-20 * 24 * time.Hour)
	o := b.observe(r.Id, "router", model.ImportedInterface{Name: "Te0/0/0", Index: 1, Description: "To the WAN"}, model.ImportedInterface{Name: "Te0/0/1", Index: 2, Description: "Users"})
	if o.Added != 2 || !o.RebuildFrom.IsZero() || meant(b.published(), r.Id, 1, old) != "Te0/0/0" {
		t.Errorf("the first look: %+v, and index 1 meant %q since flo knows the router", o, meant(b.published(), r.Id, 1, old))
	}
	b.setRole("Te0/0/0", "wan")
	b.setRole("Te0/0/1", "hosts")
	if o = b.observe(r.Id, "router", model.ImportedInterface{Name: "Te0/0/0", Index: 1}, model.ImportedInterface{Name: "Te0/0/1", Index: 2}); o.Added+o.Changed != 0 {
		t.Errorf("the same table again changed something: %+v", o)
	}
	// It restarted an hour ago, and the two numbers are swapped.
	restart := time.Now().Add(-time.Hour).UTC().Truncate(time.Microsecond)
	o = b.observe(r.Id, "router", model.ImportedInterface{Name: "Te0/0/0", Index: 2, Since: restart}, model.ImportedInterface{Name: "Te0/0/1", Index: 1, Since: restart})
	if !o.RebuildFrom.Equal(restart) || o.Changed != 2 {
		t.Errorf("flows since %v need new marks, and flo says %+v", restart, o)
	}
	s := b.published()
	for _, x := range []struct {
		at    time.Time
		index uint32
		name  string
	}{{old, 1, "Te0/0/0"}, {old, 2, "Te0/0/1"}, {restart.Add(-time.Second), 1, "Te0/0/0"}, {restart, 1, "Te0/0/1"}, {restart, 2, "Te0/0/0"}, {time.Now(), 2, "Te0/0/0"}} {
		if got := meant(s, r.Id, x.index, x.at); got != x.name {
			t.Errorf("index %d at %v meant %q, want %q", x.index, x.at, got, x.name)
		}
	}
	if b.roleOf("Te0/0/0") != model.RoleWAN || b.roleOf("Te0/0/1") != model.RoleHosts {
		t.Error("an interface lost its role with its number")
	}
}

func TestAnIndexThatNothingNames(t *testing.T) {
	b := newBench(t)
	r := b.router("s01-wan-r01", "192.0.2.1", b.site("S01"))
	for range 2 {
		_, err := b.Change(b.ctx, audit.System, false, func(ctx context.Context, tx *Tx) error {
			_, err := tx.NameIndexes(ctx, r.Id, []uint32{0, 3})
			return err
		})
		must(t, err)
	}
	if s := b.published(); len(s.Interfaces) != 1 || meant(s, r.Id, 3, time.Now()) != "ifIndex3" {
		t.Fatalf("the interfaces are %+v", s.Interfaces)
	}
	b.setRole("ifIndex3", "hosts")
	b.observe(r.Id, "snmp", model.ImportedInterface{Name: "Gi0/1", Index: 3, Speed: 1e9})
	if s := b.published(); len(s.Interfaces) != 1 || s.Interfaces[0].Name != "Gi0/1" || s.Interfaces[0].Role != model.RoleHosts || s.Interfaces[0].Speed != 1e9 {
		t.Errorf("the name came, and the interfaces are %+v", s.Interfaces)
	}
}

// Many routers call an interface if3, and its index is another number.
func TestARealInterfaceIsNoStandIn(t *testing.T) {
	b := newBench(t)
	r := b.router("s01-wan-r01", "192.0.2.1", b.site("S01"))
	three := model.ImportedInterface{Name: "if3", Index: 7, Role: model.RoleHosts}
	b.observe(r.Id, "csv", three)
	b.observe(r.Id, "csv", three, model.ImportedInterface{Name: "if4", Index: 3, Role: model.RoleWAN})
	b.nameIndexes(r.Id, 4)
	s := b.published()
	for index, name := range map[uint32]string{7: "if3", 3: "if4", 4: "ifIndex4"} {
		if got := meant(s, r.Id, index, time.Now()); got != name {
			t.Errorf("index %d means %q, want %q", index, got, name)
		}
	}
	if b.roleOf("if3") != model.RoleHosts || b.roleOf("if4") != model.RoleWAN {
		t.Error("an interface lost its role")
	}
}

// What a router says is for people to read, and one bad name stops nothing.
func TestWhatARouterSaysIsMadeHarmless(t *testing.T) {
	b := newBench(t)
	r := b.router("s01-wan-r01", "192.0.2.1", b.site("S01"))
	seen := []model.ImportedInterface{{Name: "Te0/0/1\u202e", Index: 1, Description: strings.Repeat("d", 4<<20)}, {Name: "Te0/0/2\x00rest", Index: 2, Description: "To\xff the\nWAN"}, {Name: " \x00", Index: 3},
		{Name: strings.Repeat("n", 300), Index: 4}, {Name: "Te0/0/1", Index: 5}}
	for _, added := range []int{4, 0} {
		if o := b.observe(r.Id, "snmp", seen...); o.Added != added || o.Changed != 0 {
			t.Errorf("%+v, want %d added", o, added)
		}
	}
	s := b.published()
	for index, name := range map[uint32]string{1: "Te0/0/1\ufffd", 2: "Te0/0/2", 3: "", 4: strings.Repeat("n", 200), 5: "Te0/0/1"} {
		if got := meant(s, r.Id, index, time.Now()); got != name {
			t.Errorf("index %d means %q, want %q", index, got, name)
		}
	}
	if got := s.Interfaces[0].Description; got != strings.Repeat("d", 500) {
		t.Errorf("a description has %d bytes", len(got))
	}
	if got := s.Interfaces[1].Description; got != "To\ufffd the\ufffdWAN" {
		t.Errorf("a description is %q", got)
	}
}

// The router numbered its interfaces anew, and flows with the new index came before anything told flo its name.
func TestAStandInGoesWhenTheNameIsKnown(t *testing.T) {
	b := newBench(t)
	r := b.router("s01-wan-r01", "192.0.2.1", b.site("S01"))
	b.observe(r.Id, "router", model.ImportedInterface{Name: "Te0/0/0", Index: 1})
	b.setRole("Te0/0/0", "wan")
	b.observe(r.Id, "router", model.ImportedInterface{Name: "ifIndex7", Index: 7})
	seen := time.Now().Add(-10 * time.Minute).UTC().Truncate(time.Microsecond)
	_, err := b.db.Exec(b.ctx, "UPDATE interface_index SET valid = tstzrange($1, NULL) WHERE index = 7", seen)
	must(t, err)
	_, err = b.db.Exec(b.ctx, "UPDATE interface_index SET valid = tstzrange($1, NULL) WHERE index = 1", seen.Add(-time.Hour))
	must(t, err)
	o := b.observe(r.Id, "router", model.ImportedInterface{Name: "Te0/0/0", Index: 7})
	s := b.published()
	if !o.RebuildFrom.Equal(seen) || meant(s, r.Id, 7, seen) != "Te0/0/0" || meant(s, r.Id, 1, seen.Add(-time.Second)) != "Te0/0/0" || meant(s, r.Id, 1, seen) != "" {
		t.Errorf("the marks since %v are wrong: %+v, %+v", seen, o, s.Interfaces)
	}
	if n := b.count("SELECT count(*) FROM interface WHERE deleted_at IS NULL"); n != 1 {
		t.Errorf("%d interfaces stay, want 1", n)
	}
}

// Traffic between two routers of a site counts twice when flo does not know their addresses.
func TestTheWarningsOfRoles(t *testing.T) {
	b := newBench(t)
	site := b.site("S01")
	one, two := b.router("s01-r01", "192.0.2.1", site), b.router("s01-r02", "192.0.2.2", site)
	b.observe(one.Id, "router", model.ImportedInterface{Name: "Vlan1", Index: 1})
	b.setRole("Vlan1", "hosts")
	b.observe(two.Id, "router", model.ImportedInterface{Name: "Vlan2", Index: 1})
	page, err := b.Interfaces.List(b.ctx, b.readOnly, Filter{By: map[string]any{"router": two.Id}})
	must(t, err)
	if len(page.Items) != 1 || page.Items[0].Index == nil || *page.Items[0].Index != 1 || page.Items[0].Site.Name != "S01" {
		t.Fatalf("the interfaces of the second router are %+v", page.Items)
	}
	id := page.Items[0].Id
	p, err := b.SetRoles(b.ctx, b.admin, apitypes.RoleChange{Role: "hosts", Interfaces: []int64{id}}, true)
	must(t, err)
	if len(p.Warnings) != 1 {
		t.Errorf("the warnings are %q", p.Warnings)
	}
	_, _, err = b.Interfaces.Update(b.ctx, b.admin, id, 1, apitypes.InterfaceInput{Addresses: []string{"198.18.1.2", "fe80::2"}}, false)
	must(t, err)
	if p, err = b.SetRoles(b.ctx, b.admin, apitypes.RoleChange{Role: "hosts", Interfaces: []int64{id}, RebuildFrom: time.Now().Add(-time.Hour)}, false); err != nil || len(p.Warnings) != 0 {
		t.Errorf("with addresses: %q, %v", p.Warnings, err)
	}
	if b.count("SELECT count(*) FROM job WHERE kind = 'rebuild' AND input->>'kind' = 'role' AND input->'interfaces' @> to_jsonb($1::bigint)", id) != 1 {
		t.Error("no job counts the stored flows again")
	}
	for _, i := range b.published().Interfaces {
		if i.Name == "Vlan2" && (len(i.Addresses) != 2 || i.Addresses[1] != netip.MustParseAddr("fe80::2")) {
			t.Errorf("the addresses are %v", i.Addresses)
		}
	}
	_, _, err = b.Interfaces.Update(b.ctx, b.admin, id, 3, apitypes.InterfaceInput{Class: "threat"}, false)
	b.wants(err, "invalid")
	_, _, err = b.Interfaces.Update(b.ctx, b.admin, id, 3, apitypes.InterfaceInput{Description: "mine"}, false)
	b.wants(err, "invalid")
}

func TestSendersAndRetiredRouters(t *testing.T) {
	b := newBench(t)
	site := b.site("S01")
	must(t, b.IgnoreSender(b.ctx, b.admin, apitypes.SenderAddress{Address: "192.0.2.77", Ignored: true}))
	if s := b.published(); len(s.Ignored) != 1 || len(s.Routers) != 0 {
		t.Fatalf("ignored: %v, routers: %v", s.Ignored, s.Routers)
	}
	r, _, err := b.AcceptSender(b.ctx, b.admin, apitypes.AcceptSender{Address: "192.0.2.77", Name: "s01-wan-r01", SiteId: site})
	must(t, err)
	if s := b.published(); len(s.Ignored) != 0 || len(s.Routers) != 1 || s.Routers[0].Retired {
		t.Fatalf("accepted: %v, routers: %v", s.Ignored, s.Routers)
	}
	b.wants(b.IgnoreSender(b.ctx, b.admin, apitypes.SenderAddress{Address: "192.0.2.77", Ignored: true}), "registered")
	_, _, err = b.Routers.Create(b.ctx, b.admin, apitypes.RouterInput{Name: "s01-wan-r02", Address: "192.0.2.77", SiteId: site, InterfacesFrom: "router", Enabled: true}, false)
	b.wants(err, "taken")
	// A router that is replaced gives its address to the new one, and its past flows keep its name.
	in := apitypes.RouterInput{Name: r.Name, Address: r.Address, SiteId: site, InterfacesFrom: "router"}
	_, _, err = b.Routers.Update(b.ctx, b.admin, r.Id, r.Revision, in, false)
	must(t, err)
	b.router("s01-wan-r02", "192.0.2.77", site)
	if s := b.published(); len(s.Routers) != 2 || !s.Routers[0].Retired || s.Routers[0].Name != "s01-wan-r01" || s.Routers[1].Retired {
		t.Errorf("the routers are %+v", s.Routers)
	}
	in.Enabled = true
	_, _, err = b.Routers.Update(b.ctx, b.admin, r.Id, 2, in, false)
	b.wants(err, "taken")
}

func TestADeletedRouterKeepsItsPast(t *testing.T) {
	b := newBench(t)
	r := b.router("s01-wan-r01", "192.0.2.1", b.site("S01"))
	b.observe(r.Id, "router", model.ImportedInterface{Name: "Te0/0/0", Index: 1})
	page, err := b.Interfaces.List(b.ctx, b.admin, Filter{})
	must(t, err)
	c, _, err := b.Circuits.Create(b.ctx, b.admin, apitypes.CircuitInput{Name: "S01 main", RateIn: 1e9, RateOut: 1e9, InterfaceId: &page.Items[0].Id, Enabled: true}, false)
	must(t, err)
	if c.Router.Name != "s01-wan-r01" || c.Site.Name != "S01" {
		t.Errorf("the circuit is %+v", c)
	}
	b.wants(b.Routers.Delete(b.ctx, b.admin, r.Id, r.Revision), "in_use")
	must(t, b.Circuits.Delete(b.ctx, b.admin, c.Id, c.Revision))
	before := time.Now()
	must(t, b.Routers.Delete(b.ctx, b.admin, r.Id, r.Revision))
	s := b.published()
	if len(s.Routers) != 1 || !s.Routers[0].Retired || s.Routers[0].Name != "s01-wan-r01 (deleted)" || meant(s, r.Id, 1, before) != "Te0/0/0" || meant(s, r.Id, 1, time.Now().Add(time.Minute)) != "" {
		t.Errorf("the past is %+v, %+v", s.Routers, s.Interfaces)
	}
}
