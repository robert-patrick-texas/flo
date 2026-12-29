package settings

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// behind says which site a site lies behind.
func (b *bench) behind(id int64, gateway *int64) (*apitypes.Site, *Preview, error) {
	b.t.Helper()
	x, err := b.Sites.Get(b.ctx, b.admin, id)
	must(b.t, err)
	return b.Sites.Update(b.ctx, b.admin, id, x.Revision, apitypes.SiteInput{Code: x.Code, Name: x.Name, Kind: apitypes.SiteInputKind(x.Kind), BehindId: gateway, Enabled: x.Enabled}, false)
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
	out, p, err := b.behind(dmz, &dc1)
	must(t, err)
	if out.Behind.Name != "DC1" || *out.BehindId != dc1 || !slices.ContainsFunc(p.Warnings, func(w string) bool {
		return strings.HasPrefix(w, "No router of DC1 has an interface with the role firewall.")
	}) {
		t.Errorf("behind %+v, with the warnings %q", out.Behind, p.Warnings)
	}
	i := slices.IndexFunc(b.published().Sites, func(s model.Site) bool { return s.Code == "DMZ-EAST" })
	if got := b.published().Sites[i].Behind; got != uint32(dc1) {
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
		if _, _, err := b.behind(x.site, &x.gateway); !strings.Contains(saysAbout(err, "behind_id"), x.want) {
			t.Errorf("%s: %v, want %q", x.name, err, x.want)
		}
	}
	gateway, err := b.Sites.Get(b.ctx, b.admin, dc1)
	must(t, err)
	b.wants(b.Sites.Delete(b.ctx, b.admin, dc1, gateway.Revision), "in_use")
	_, _, err = b.behind(dmz, nil)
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
	_, p, err := b.behind(dmz, &dc1)
	warns("the gateway", p, err, only)
	x, err := b.Sites.Get(b.ctx, b.admin, dmz)
	must(t, err)
	rename := apitypes.SiteInput{Code: "DMZ-EAST", Name: "Another name", Kind: "field", BehindId: &dc1, Enabled: true}
	x, p, err = b.Sites.Update(b.ctx, b.admin, dmz, x.Revision, rename, false)
	warns("another name", p, err)
	page, err := b.Interfaces.List(b.ctx, b.admin, Filter{By: map[string]any{"router": own.Id}})
	must(t, err)
	p, err = b.SetRoles(b.ctx, b.admin, apitypes.RoleChange{Interfaces: []int64{page.Items[0].Id}, Role: "hosts"}, false)
	warns("the role hosts at the DMZ", p, err, only)
	rename.Name = "A third name"
	_, p, err = b.Sites.Update(b.ctx, b.admin, dmz, x.Revision, rename, false)
	warns("another name, with a router that has hosts", p, err, only)
	_, p, err = b.behind(dmz, &dc2)
	warns("another gateway", p, err, "No router of DC2", "DMZ-EAST lies behind the firewall of DC2", "DMZ-EAST goes from the firewall of DC1 to that of DC2, and flo keeps no date of that. If it really moved, make a new site")
	_, p, err = b.behind(dmz, nil)
	warns("no gateway", p, err)
}

// A site that is gone keeps its gateway in the published settings, so that a rebuild counts its old flows as before. It says that it is gone.
func TestADeletedSiteBehindAFirewall(t *testing.T) {
	b := newBench(t)
	dc1, dmz := b.site("DC1"), b.site("DMZ-EAST")
	x, _, err := b.behind(dmz, &dc1)
	must(t, err)
	must(t, b.Sites.Delete(b.ctx, b.admin, dmz, x.Revision))
	for _, s := range b.published().Sites {
		if gone := s.ID == uint32(dmz); s.Deleted != gone || gone && s.Behind != uint32(dc1) {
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
	out, _, err := b.behind(dmz, &dc1)
	must(t, err)
	if out.Source != "hirdir" {
		t.Errorf("it belongs to %s now", out.Source)
	}
	_, _, err = b.Sites.Update(b.ctx, b.admin, dmz, out.Revision, apitypes.SiteInput{Code: "DMZ-EAST", Name: "Changed", Kind: "field", BehindId: &dc1, Enabled: true}, false)
	b.wants(err, "supplied")
}

func TestTheWayBackKeepsTheFirewallOfASite(t *testing.T) {
	b := newBench(t)
	dc1, dc2, dmz := b.site("DC1"), b.site("DC2"), b.site("DMZ-EAST")
	none := b.published().Version
	_, p, err := b.behind(dmz, &dc1)
	must(t, err)
	_, _, err = b.behind(dmz, &dc2)
	must(t, err)
	back := func(version uint32, want, warning string) {
		t.Helper()
		p, err := b.Restore(b.ctx, b.admin, version, false)
		must(t, err)
		if x, err := b.Sites.Get(b.ctx, b.admin, dmz); err != nil || x.Behind.Name != want {
			t.Errorf("after the way back it lies behind %q: %v", x.Behind.Name, err)
		}
		if !slices.ContainsFunc(p.Warnings, func(w string) bool { return strings.HasPrefix(w, warning) }) {
			t.Errorf("the way back warns %q, want %q", p.Warnings, warning)
		}
	}
	back(p.Version, "DC1", "1 site lies behind its older firewall again: DMZ-EAST.")
	back(none, "", "1 site lies behind no firewall any more: DMZ-EAST. New flows that come from there")
}

// The job begins when the collector has the new settings, and counts until then. PostgreSQL keeps that moment to the microsecond.
func TestASiteIsCountedAgain(t *testing.T) {
	b := newBench(t)
	dc1, dmz := b.site("DC1"), b.site("DMZ-EAST")
	in, from := apitypes.SiteInput{Code: "DMZ-EAST", Name: "Example", Kind: "data-center", BehindId: &dc1, Enabled: true}, time.Now().Add(-time.Hour)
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
