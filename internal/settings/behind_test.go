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

// What makes the totals of such a site too low is said before it is saved.
func TestWarningsOfASiteBehindAFirewall(t *testing.T) {
	b := newBench(t)
	dc1, dmz := b.site("DC1"), b.site("DMZ-EAST")
	inside, own := b.router("dc1-inside-r01", "192.0.2.1", dc1), b.router("dmz-r01", "192.0.2.2", dmz)
	b.observe(inside.Id, "csv", model.ImportedInterface{Name: "Te0/0/1", Index: 2, Role: model.RoleFirewall})
	_, p, err := b.behind(dmz, &dc1)
	must(t, err)
	if len(p.Warnings) != 0 {
		t.Errorf("nothing is wrong, and it warns: %q", p.Warnings)
	}
	b.observe(own.Id, "csv", model.ImportedInterface{Name: "Te0/0/0", Index: 1})
	page, err := b.Interfaces.List(b.ctx, b.admin, Filter{By: map[string]any{"router": own.Id}})
	must(t, err)
	p, err = b.SetRoles(b.ctx, b.admin, apitypes.RoleChange{Interfaces: []int64{page.Items[0].Id}, Role: "hosts"}, false)
	if err != nil || len(p.Warnings) != 1 || !strings.HasPrefix(p.Warnings[0], "DMZ-EAST lies behind the firewall of DC1.") || strings.Contains(p.Warnings[0], "%") {
		t.Errorf("the role hosts at the DMZ: %v, %q", err, p.Warnings)
	}
	_, _, err = b.behind(dmz, nil)
	must(t, err)
	if _, p, err = b.behind(dmz, &dc1); err != nil || len(p.Warnings) != 1 || !strings.HasPrefix(p.Warnings[0], "DMZ-EAST has a router of its own") {
		t.Errorf("a router of its own: %v, %q", err, p.Warnings)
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
	_, p, err := b.behind(dmz, &dc1)
	must(t, err)
	_, _, err = b.behind(dmz, &dc2)
	must(t, err)
	_, err = b.Restore(b.ctx, b.admin, p.Version, false)
	must(t, err)
	if x, err := b.Sites.Get(b.ctx, b.admin, dmz); err != nil || x.Behind.Name != "DC1" {
		t.Errorf("after the way back it lies behind %q: %v", x.Behind.Name, err)
	}
}

// The job begins when the collector has the new settings, and counts until then.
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
	if n := b.count("SELECT count(*) FROM job WHERE kind = 'rebuild' AND input->>'kind' = 'site' AND (input->>'id')::bigint = $1 AND run_at = (input->>'to')::timestamptz AND run_at > now()", dmz); n != 1 {
		t.Errorf("%d jobs count it again", n)
	}
	_, _, err = b.UpdateSite(b.ctx, audit.Actor{Viewer: model.Viewer{Role: model.Operator}}, dmz, 2, in, from, false)
	b.wants(err, "refused")
}
