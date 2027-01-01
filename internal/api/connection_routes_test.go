package api

import (
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// TestConnectionsOverTheAPI: an admin adds, changes and deletes one, everybody else reads, and the page answers for each role before anything is counted.
func TestConnectionsOverTheAPI(t *testing.T) {
	w := newWorld(t)
	center := w.site["DC1"]
	pool := made[apitypes.Site](w.bench, w.admin, "POST", "/sites", apitypes.SiteInput{Code: "VPN-EAST", Name: "People", Kind: "field", BehindIds: []int64{center}, Enabled: true})
	in := apitypes.ConnectionInput{Name: "VPN East", Kind: "vpn", SiteId: &pool.Id, Tunnels: []apitypes.TunnelInput{{Outside: []string{"203.0.113.90"}, EndsAtId: &center, Use: "any"}}}
	for _, who := range []person{w.reader, w.operator} {
		if r := w.send(who, "POST", "/connections", in); r.status != 403 || r.code() != "refused" {
			t.Errorf("somebody who is no admin adds one: %d %s", r.status, r.code())
		}
	}
	if r := w.send(w.admin, "POST", "/connections?dry_run=true", in); r.status != 202 {
		t.Errorf("a dry run: %d %s", r.status, r.code())
	}
	if l := made[apitypes.ConnectionList](w.bench, w.reader, "GET", "/connections", nil); l.Total != 0 || l.Items == nil {
		t.Errorf("a dry run kept something: %+v", l)
	}
	c := made[apitypes.Connection](w.bench, w.admin, "POST", "/connections", in)
	partner := apitypes.ConnectionInput{Name: "Example partner", Kind: "partner", Ranges: []string{"192.0.2.40"}, Hides: true, Tunnels: []apitypes.TunnelInput{{Outside: []string{"203.0.113.92"}, OtherEnd: []string{"198.51.100.44"}, Use: "main"}, {Outside: []string{"203.0.113.93"}, OtherEnd: []string{"198.51.100.44"}, Use: "backup"}}}
	made[apitypes.Connection](w.bench, w.admin, "POST", "/connections", partner)
	for query, want := range map[string]string{"": "Example partner, VPN East", "?kind=vpn": "VPN East", "?find=203.0.113.93": "Example partner", "?find=vpn-east": "VPN East", "?find=nobody": ""} {
		if got := w.connectionNames(query); got != want {
			t.Errorf("the list %q has %q, want %q", query, got, want)
		}
	}
	for _, who := range []person{w.reader, w.operator, w.admin} {
		if got := made[apitypes.Connection](w.bench, who, "GET", "/connections/"+text(c.Id), nil); got.Name != "VPN East" || got.Tunnels[0].EndsAt.Name != "DC1" {
			t.Errorf("%+v", got)
		}
		x := made[apitypes.ConnectionsCompared](w.bench, who, "POST", "/connections/compare", apitypes.ConnectionsCompare{Time: apitypes.TimeRange{Last: "1h"}})
		if x.Total != 2 || !x.Counting || x.CountedTo != nil || x.Look != 0 || len(x.Limits) != 10 || slices.ContainsFunc(x.Items, func(c apitypes.ConnectionCompared) bool { return c.Fit != "not-counted" || c.Outside.In != nil }) {
			t.Errorf("before flo-worker counts anything: %+v", x)
		}
	}
	if r := w.send(w.reader, "POST", "/connections/compare", apitypes.ConnectionsCompare{Time: apitypes.TimeRange{Last: "1h"}, Connection: 99999}); r.status != 404 {
		t.Errorf("one that is not there: %d", r.status)
	}
	in.Hides = true
	if r := w.send(w.operator, "PUT", "/connections/"+text(c.Id)+"?revision=1", in); r.status != 403 {
		t.Errorf("an operator changes one: %d", r.status)
	}
	in.Tunnels[0].Id = c.Tunnels[0].Id
	if now := made[apitypes.Connection](w.bench, w.admin, "PUT", "/connections/"+text(c.Id)+"?revision=1", in); !now.Hides || now.Tunnels[0].Id != c.Tunnels[0].Id || now.Revision != 2 {
		t.Errorf("%+v", now)
	}
	if r := w.send(w.admin, "DELETE", "/sites/"+text(pool.Id)+"?revision=1", nil); r.status != 409 || r.code() != "in_use" {
		t.Errorf("its site goes: %d %s", r.status, r.code())
	}
	if r := w.send(w.operator, "DELETE", "/connections/"+text(c.Id)+"?revision=2", nil); r.status != 403 {
		t.Errorf("an operator deletes one: %d", r.status)
	}
	if r := w.send(w.admin, "DELETE", "/connections/"+text(c.Id)+"?revision=2", nil); r.status != 204 {
		t.Errorf("an admin deletes one: %d %s", r.status, r.code())
	}
}

func (w *world) connectionNames(query string) string {
	w.t.Helper()
	var out []string
	for _, x := range made[apitypes.ConnectionList](w.bench, w.reader, "GET", "/connections"+query, nil).Items {
		out = append(out, x.Name)
	}
	return strings.Join(out, ", ")
}
