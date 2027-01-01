package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// behind says which sites a site lies behind.
func (b *bench) behind(id int64, gateways ...int64) (*apitypes.Site, *Preview, error) {
	b.t.Helper()
	x, err := b.Sites.Get(b.ctx, b.admin, id)
	must(b.t, err)
	return b.Sites.Update(b.ctx, b.admin, id, x.Revision, apitypes.SiteInput{Code: x.Code, Name: x.Name, Kind: apitypes.SiteInputKind(x.Kind), BehindIds: gateways, Enabled: x.Enabled}, false)
}

// gatewaysOf gives the codes of the sites whose firewalls a site lies behind.
func (b *bench) gatewaysOf(id int64) string {
	b.t.Helper()
	x, err := b.Sites.Get(b.ctx, b.admin, id)
	must(b.t, err)
	var codes []string
	for _, r := range x.Behind {
		codes = append(codes, r.Name)
	}
	return strings.Join(codes, " ")
}

func saysAbout(err error, field string) string {
	if p, ok := err.(apitypes.Problem); ok {
		for _, f := range p.Fields {
			if f.Field == field {
				return f.Message
			}
		}
	}
	return ""
}

// A DMZ lies behind the firewall of DC1. The collector reads it, the answer names it, and what flo could not count is refused.
func TestASiteBehindAFirewall(t *testing.T) {
	b := newBench(t)
	dc1, dc2, dmz, vpn := b.site("DC1"), b.site("DC2"), b.site("DMZ-EAST"), b.site("VPN-EAST")
	out, p, err := b.behind(dmz, dc1)
	must(t, err)
	if len(out.Behind) != 1 || out.Behind[0].Name != "DC1" || !slices.Equal(out.BehindIds, []int64{dc1}) || !slices.ContainsFunc(p.Warnings, func(w string) bool {
		return strings.HasPrefix(w, "No router of DC1 has an interface with the role firewall.")
	}) {
		t.Errorf("behind %+v, with the warnings %q", out.Behind, p.Warnings)
	}
	i := slices.IndexFunc(b.published().Sites, func(s model.Site) bool { return s.Code == "DMZ-EAST" })
	if got := b.published().Sites[i].Gateways; !slices.Equal(got, []uint32{uint32(dc1)}) {
		t.Errorf("the collector reads that it lies behind %d, want %d", got, dc1)
	}
	for _, x := range []struct {
		name          string
		site, gateway int64
		want          string
	}{
		{"itself", vpn, vpn, "the site itself"},
		{"one that lies behind another", vpn, dmz, "lies behind the firewall of DC1 itself. Name DC1"},
		{"others lie behind it", dc1, dc2, "the firewall that DMZ-EAST lies behind"},
		{"one that is not there", vpn, 99999, "does not exist"},
	} {
		if _, _, err := b.behind(x.site, x.gateway); !strings.Contains(saysAbout(err, "behind_ids"), x.want) {
			t.Errorf("%s: %v, want %q", x.name, err, x.want)
		}
	}
	gateway, err := b.Sites.Get(b.ctx, b.admin, dc1)
	must(t, err)
	b.wants(b.Sites.Delete(b.ctx, b.admin, dc1, gateway.Revision), "in_use")
	_, _, err = b.behind(dmz)
	must(t, err)
	must(t, b.Sites.Delete(b.ctx, b.admin, dc1, gateway.Revision))
}

// What a person should know of such a site is said before it is saved, and nothing of it is refused.
func TestWarningsOfASiteBehindAFirewall(t *testing.T) {
	b := newBench(t)
	dc1, dc2, dmz := b.site("DC1"), b.site("DC2"), b.site("DMZ-EAST")
	inside, own := b.router("dc1-inside-r01", "192.0.2.1", dc1), b.router("dmz-r01", "192.0.2.2", dmz)
	b.observe(inside.Id, "csv", model.ImportedInterface{Name: "Te0/0/1", Index: 2, Role: model.RoleFirewall})
	b.observe(own.Id, "csv", model.ImportedInterface{Name: "Te0/0/0", Index: 1})
	const only = "DMZ-EAST lies behind the firewall of DC1, so it counts only as it arrives from there. If it reaches your routers another way, take the firewall away from the site."
	warns := func(what string, p *Preview, err error, want ...string) {
		t.Helper()
		if err != nil || len(p.Warnings) != len(want) {
			t.Errorf("%s: %v, %q", what, err, p.Warnings)
			return
		}
		for i := range want {
			if !strings.HasPrefix(p.Warnings[i], want[i]) {
				t.Errorf("%s warns %q, want %q", what, p.Warnings[i], want[i])
			}
		}
	}
	_, p, err := b.behind(dmz, dc1)
	warns("the gateway", p, err, only)
	x, err := b.Sites.Get(b.ctx, b.admin, dmz)
	must(t, err)
	rename := apitypes.SiteInput{Code: "DMZ-EAST", Name: "Another name", Kind: "field", BehindIds: []int64{dc1}, Enabled: true}
	x, p, err = b.Sites.Update(b.ctx, b.admin, dmz, x.Revision, rename, false)
	warns("another name", p, err)
	page, err := b.Interfaces.List(b.ctx, b.admin, Filter{By: map[string]any{"router": own.Id}})
	must(t, err)
	p, err = b.SetRoles(b.ctx, b.admin, apitypes.RoleChange{Interfaces: []int64{page.Items[0].Id}, Role: "hosts"}, false)
	warns("the role hosts at the DMZ", p, err, only)
	rename.Name = "A third name"
	_, p, err = b.Sites.Update(b.ctx, b.admin, dmz, x.Revision, rename, false)
	warns("another name, with a router that has hosts", p, err, only)
	_, p, err = b.behind(dmz, dc2)
	warns("another gateway", p, err, "No router of DC2", "DMZ-EAST lies behind the firewall of DC2", "DMZ-EAST goes from the firewall of DC1 to that of DC2, and flo keeps no date of that. If it really moved, make a new site")
	_, p, err = b.behind(dmz)
	warns("no gateway", p, err)
}

// A site that is gone keeps its gateway in the published settings, so that a rebuild counts its old flows as before. It says that it is gone.
func TestADeletedSiteBehindAFirewall(t *testing.T) {
	b := newBench(t)
	dc1, dmz := b.site("DC1"), b.site("DMZ-EAST")
	x, _, err := b.behind(dmz, dc1)
	must(t, err)
	must(t, b.Sites.Delete(b.ctx, b.admin, dmz, x.Revision))
	for _, s := range b.published().Sites {
		if gone := s.ID == uint32(dmz); s.Deleted != gone || gone && !slices.Equal(s.Gateways, []uint32{uint32(dc1)}) {
			t.Errorf("%+v", s)
		}
	}
}

// Another tool supplies the site, and does not know the firewall. So that alone can be said in flo.
func TestTheFirewallOfASuppliedSite(t *testing.T) {
	b := newBench(t)
	dc1, dmz := b.site("DC1"), b.site("DMZ-EAST")
	_, err := b.db.Exec(b.ctx, "UPDATE site SET source = 'hirdir' WHERE id = $1", dmz)
	must(t, err)
	out, _, err := b.behind(dmz, dc1)
	must(t, err)
	if out.Source != "hirdir" {
		t.Errorf("it belongs to %s now", out.Source)
	}
	_, _, err = b.Sites.Update(b.ctx, b.admin, dmz, out.Revision, apitypes.SiteInput{Code: "DMZ-EAST", Name: "Changed", Kind: "field", BehindIds: []int64{dc1}, Enabled: true}, false)
	b.wants(err, "supplied")
}

// People of one pool come in at the nearest gateway (D-85). The order stays: a flod of the release before knows the first one alone.
func TestASiteBehindSeveralFirewalls(t *testing.T) {
	b := newBench(t)
	dc1, dc2, pool := b.site("DC1"), b.site("DC2"), b.site("CLOUD-ACCESS")
	_, p, err := b.behind(pool, dc2, dc1)
	must(t, err)
	if got := b.gatewaysOf(pool); got != "DC2 DC1" || !slices.ContainsFunc(p.Warnings, func(w string) bool {
		return strings.HasPrefix(w, "CLOUD-ACCESS lies behind the firewall of DC2 or DC1, so it counts only as it arrives from there.")
	}) {
		t.Errorf("it lies behind %q, with the warnings %q", got, p.Warnings)
	}
	i := slices.IndexFunc(b.published().Sites, func(s model.Site) bool { return s.ID == uint32(pool) })
	if got := b.published().Sites[i].Gateways; !slices.Equal(got, []uint32{uint32(dc2), uint32(dc1)}) {
		t.Errorf("the collector reads the gateways %d", got)
	}
	if _, _, err := b.behind(pool, dc1, dc1); saysAbout(err, "behind_ids") != "names the same site twice" {
		t.Errorf("one gateway twice: %v", err)
	}
	if _, _, err := b.behind(pool, dc1, dc2, 3, 4, 5, 6, 7, 8, 9); saysAbout(err, "behind_ids") == "" { // the contract holds it, for a file too
		t.Errorf("nine gateways: %v", err)
	}
	for _, id := range []int64{dc1, dc2} {
		b.wants(b.Sites.Delete(b.ctx, b.admin, id, 1), "in_use")
	}
	both := b.published().Version
	_, p, err = b.behind(pool, dc1)
	must(t, err)
	if !slices.ContainsFunc(p.Warnings, func(w string) bool {
		return strings.HasPrefix(w, "CLOUD-ACCESS goes from the firewall of DC2 to that of DC1")
	}) {
		t.Errorf("one gateway less warns %q", p.Warnings)
	}
	_, err = b.Restore(b.ctx, b.admin, both, false)
	must(t, err)
	if got := b.gatewaysOf(pool); got != "DC2 DC1" {
		t.Errorf("after the way back it lies behind %q", got)
	}
}

// A version that the release before wrote has the one gateway in the row of the site.
func TestTheWayBackToAVersionWithOneGateway(t *testing.T) {
	b := newBench(t)
	dc1, dc2, dmz := b.site("DC1"), b.site("DC2"), b.site("DMZ-EAST")
	old := map[string]json.RawMessage{"site": json.RawMessage(fmt.Sprintf(`[{"id": %d, "code": "DC1"}, {"id": %d, "code": "DMZ-EAST", "behind_id": %d}]`, dc1, dmz, dc1))}
	_, _, err := b.behind(dmz, dc2, dc1)
	must(t, err)
	_, err = b.Change(b.ctx, b.admin, false, func(ctx context.Context, tx *Tx) error {
		if err := tx.olderGateways(ctx, old); err != nil {
			return err
		}
		return tx.gatewaysBack(ctx, old[gatewayRows])
	})
	must(t, err)
	if got := b.gatewaysOf(dmz); got != "DC1" {
		t.Errorf("it lies behind %q", got)
	}
}

// The server network between data centers counts only what comes from them (D-86).
func TestAnInterfaceForSomeSitesOnly(t *testing.T) {
	b := newBench(t)
	dc1, dc2 := b.site("DC1"), b.site("DC2")
	hub := b.router("dc2-hub-r01", "192.0.2.1", dc2)
	b.observe(hub.Id, "csv", model.ImportedInterface{Name: "Te0/0/1", Index: 2, Role: model.RoleHosts})
	page, err := b.Interfaces.List(b.ctx, b.admin, Filter{By: map[string]any{"router": hub.Id}})
	must(t, err)
	id := page.Items[0].Id
	changes := func(in apitypes.InterfaceInput) error {
		t.Helper()
		x, err := b.Interfaces.Get(b.ctx, b.admin, id)
		must(t, err)
		_, _, err = b.Interfaces.Update(b.ctx, b.admin, id, x.Revision, in, false)
		return err
	}
	is := func(when string, want ...uint32) {
		t.Helper()
		x, err := b.Interfaces.Get(b.ctx, b.admin, id)
		must(t, err)
		i := slices.IndexFunc(b.published().Interfaces, func(x model.Interface) bool { return x.ID == uint32(id) })
		if got := b.published().Interfaces[i].Only; !slices.Equal(got, want) || len(x.OnlySites) != len(want) || len(x.Only) != len(want) {
			t.Errorf("%s: the collector reads %d, and the page %d %+v. Want %d", when, got, x.OnlySites, x.Only, want)
		}
	}
	is("at first")
	before := b.published().Version
	_, err = b.SetRoles(b.ctx, b.admin, apitypes.RoleChange{Interfaces: []int64{id}, OnlySites: []int64{dc2, dc1}}, false)
	must(t, err)
	is("two sites", uint32(dc2), uint32(dc1))
	must(t, changes(apitypes.InterfaceInput{Class: "extranet"}))
	is("another field changed", uint32(dc2), uint32(dc1))
	if err := changes(apitypes.InterfaceInput{OnlySites: []int64{99999}}); !strings.Contains(saysAbout(err, "only_sites"), "does not exist") {
		t.Errorf("a site that is not there: %v", err)
	}
	b.wants(b.Sites.Delete(b.ctx, b.admin, dc1, 1), "in_use")
	_, err = b.Restore(b.ctx, b.admin, before, false)
	must(t, err)
	is("after the way back")
	must(t, changes(apitypes.InterfaceInput{OnlySites: []int64{dc1}}))
	is("one site", uint32(dc1))
	must(t, changes(apitypes.InterfaceInput{OnlySites: []int64{}}))
	is("an empty list")

	must(t, changes(apitypes.InterfaceInput{OnlySites: []int64{dc1}}))
	must(t, changes(apitypes.InterfaceInput{Role: "wan"}))
	must(t, changes(apitypes.InterfaceInput{Role: "hosts"}))
	is("a role without sites came between")
	if err := changes(apitypes.InterfaceInput{Role: "wan", OnlySites: []int64{dc1}}); !strings.HasPrefix(saysAbout(err, "only_sites"), "goes with the role Users and servers (hosts), or cloud") {
		t.Errorf("the sites of a WAN: %v", err)
	}
	if err := changes(apitypes.InterfaceInput{OnlySites: make([]int64, 51)}); saysAbout(err, "only_sites") == "" {
		t.Errorf("51 sites: %v", err)
	}
	if err := changes(apitypes.InterfaceInput{OnlySites: []int64{dc1, dc1}}); saysAbout(err, "only_sites") != "names the same site twice" {
		t.Errorf("a site twice: %v", err)
	}
}

// What would count nowhere or twice then is said before it is saved.
func TestWarningsOfAnInterfaceForSomeSitesOnly(t *testing.T) {
	b := newBench(t)
	dc1, dc2, pool := b.site("DC1"), b.site("DC2"), b.site("POOL1")
	_, _, err := b.behind(pool, dc1)
	must(t, err)
	hub := b.router("dc2-hub-r01", "192.0.2.1", dc2)
	b.observe(hub.Id, "csv", model.ImportedInterface{Name: "Te0/0/1", Index: 2, Role: model.RoleHosts}, model.ImportedInterface{Name: "Te0/0/2", Index: 3, Role: model.RoleHosts, Addresses: []netip.Addr{netip.MustParseAddr("192.0.2.9")}})
	page, err := b.Interfaces.List(b.ctx, b.admin, Filter{By: map[string]any{"router": hub.Id}})
	must(t, err)
	for _, x := range []struct {
		port  int
		sites []int64
		want  []string
	}{
		{0, []int64{dc1, dc2}, []string{"Te0/0/1 of dc2-hub-r01 has no addresses."}},
		{1, []int64{dc1, dc2}, nil},
		{1, []int64{dc1}, []string{"DC2 is not among the sites of Te0/0/2 of dc2-hub-r01."}},
		{1, []int64{dc2, pool}, []string{"POOL1 lies behind the firewall of DC1, so it counts only as it arrives from there."}},
		{1, nil, nil},
	} {
		p, err := b.SetRoles(b.ctx, b.admin, apitypes.RoleChange{Interfaces: []int64{page.Items[x.port].Id}, OnlySites: append([]int64{}, x.sites...)}, false)
		must(t, err)
		for i, w := range p.Warnings {
			if len(p.Warnings) != len(x.want) || !strings.HasPrefix(w, x.want[i]) {
				t.Errorf("%d: it warns %q, want %q", x.sites, p.Warnings, x.want)
				break
			}
		}
		if len(p.Warnings) != len(x.want) {
			t.Errorf("%d: it warns %q, want %q", x.sites, p.Warnings, x.want)
		}
	}
}

func TestTheWayBackKeepsTheFirewallOfASite(t *testing.T) {
	b := newBench(t)
	dc1, dc2, dmz := b.site("DC1"), b.site("DC2"), b.site("DMZ-EAST")
	none := b.published().Version
	_, p, err := b.behind(dmz, dc1)
	must(t, err)
	_, _, err = b.behind(dmz, dc2)
	must(t, err)
	back := func(version uint32, want, warning string) {
		t.Helper()
		p, err := b.Restore(b.ctx, b.admin, version, false)
		must(t, err)
		if got := b.gatewaysOf(dmz); got != want {
			t.Errorf("after the way back it lies behind %q, want %q", got, want)
		}
		if !slices.ContainsFunc(p.Warnings, func(w string) bool { return strings.HasPrefix(w, warning) }) {
			t.Errorf("the way back warns %q, want %q", p.Warnings, warning)
		}
	}
	back(p.Version, "DC1", "1 site lies behind its older firewall again: DMZ-EAST.")
	back(none, "", "1 site lies behind no firewall any more: DMZ-EAST. New flows that come from there")
	_, _, err = b.behind(b.site("VPN-EAST"), dc1)
	must(t, err)
	p, err = b.Restore(b.ctx, b.admin, none, false)
	must(t, err)
	if text := strings.Join(p.Warnings, " "); !strings.Contains(text, "VPN-EAST") || strings.Contains(text, "firewall") {
		t.Errorf("a site that is newer than the version goes, and the way back warns %q", p.Warnings)
	}
}

// The job begins when the collector has the new settings, and counts until then. PostgreSQL keeps that moment to the microsecond.
func TestASiteIsCountedAgain(t *testing.T) {
	b := newBench(t)
	dc1, dmz := b.site("DC1"), b.site("DMZ-EAST")
	in, from := apitypes.SiteInput{Code: "DMZ-EAST", Name: "Example", Kind: "data-center", BehindIds: []int64{dc1}, Enabled: true}, time.Now().Add(-time.Hour)
	_, _, err := b.UpdateSite(b.ctx, b.admin, dmz, 1, in, from, true)
	must(t, err)
	if n := b.count("SELECT count(*) FROM job"); n != 0 {
		t.Errorf("a dry run left %d jobs", n)
	}
	_, _, err = b.UpdateSite(b.ctx, b.admin, dmz, 1, in, from, false)
	must(t, err)
	if n := b.count("SELECT count(*) FROM job WHERE kind = 'rebuild' AND input->>'kind' = 'site' AND (input->>'id')::bigint = $1 AND abs(extract(epoch FROM run_at - (input->>'to')::timestamptz)) < 0.001 AND run_at > now()", dmz); n != 1 {
		t.Errorf("%d jobs count it again", n)
	}
	if _, _, err = b.UpdateSite(b.ctx, b.admin, dmz, 2, in, from, false); err != nil || b.count("SELECT count(*) FROM job") != 2 { // its ranges came since, and the site itself did not change
		t.Errorf("counted again later: %v", err)
	}
	_, _, err = b.UpdateSite(b.ctx, audit.Actor{Viewer: model.Viewer{Role: model.Operator}}, dmz, 2, in, from, false)
	b.wants(err, "refused")
}
