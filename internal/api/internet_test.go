package api

import (
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestTheInternetPage asks the three routes on a network without a firewall: nothing was seen outside, and the page must not
// make a 0 or a verdict of it. internal/insight/internet has the tests of the numbers.
func TestTheInternetPage(t *testing.T) {
	w := newWorld(t)
	made[apitypes.RangeEntry](w.bench, w.admin, "POST", "/range-entries", apitypes.RangeEntryInput{Prefix: "203.0.113.64/27", Scope: "internet", Class: "extranet", Reason: "A partner"})
	const partner = 5_000_000 // it goes to the firewall of DC1 whatever exit S01 has
	w.carry(append(usual, flow{"198.18.1.10", "203.0.113.70", "S01 hosts", 443, partner}, flow{"198.18.1.10", "203.0.113.9", "S01 hosts", 443, 9_000_000}, flow{"203.0.113.9", "198.18.1.10", "DC1 wan", 50000, 1})...)
	made[apitypes.PublishedServer](w.bench, w.admin, "POST", "/published-servers", apitypes.PublishedServerInput{Name: "Shop", Protocol: 6, PublicAddress: "203.0.113.20", PublicPort: 443, ServerAddress: "198.18.3.5", ServerPort: 8443, SiteId: new(w.site["DC1"]), From: w.end.AddDate(0, 0, -7)})
	body := model.Focus{Time: model.TimeRange{Last: "2h"}}

	servers := made[apitypes.ServersJoined](w.bench, w.reader, "POST", "/internet/servers", body)
	if len(servers.Items) != 1 || servers.Total != 1 {
		t.Fatalf("the servers are %+v", servers.Items)
	}
	if x := servers.Items[0]; x.State != "unknown" || x.OutsideBytes != nil || x.OutsideClients != nil || x.InsideBytes == nil || *x.InsideBytes != 0 {
		t.Errorf("no router stands outside, and the server is %+v", x)
	}

	exits := made[apitypes.SiteExits](w.bench, w.reader, "POST", "/internet/exits", body)
	if len(exits.Items) != 1 || exits.Items[0].Site.Name != "S01" || exits.Items[0].InternetBytes < 9_000_000 || exits.Items[0].InternetBytes >= 9_000_000+partner || *exits.Items[0].Rate != 1_000_000 || exits.Items[0].Way != "out" {
		t.Errorf("the exits are %+v", exits.Items)
	}

	sides := made[apitypes.InsideOutside](w.bench, w.reader, "POST", "/internet/both-sides", body)
	if sides.NoInside != "" || sides.Inside.Total.Out == nil || *sides.Inside.Total.Out <= 0 || sides.Outside.Info.Coverage.Status != apitypes.CoverageStatusNone || sides.Outside.Total.Out != nil {
		t.Errorf("the two sides are %+v", sides)
	}
	body.Selection = []model.Term{{Field: "class", Values: []string{"threat"}}}
	for _, path := range []string{"/internet/servers", "/internet/exits", "/internet/both-sides"} {
		if r := w.send(w.reader, "POST", path, body); r.status != 403 && r.status != 422 {
			t.Errorf("%s tells a read-only account of threats: %d %s", path, r.status, r.body)
		}
	}
	body.Selection = nil
	body.Search = "site:S77"
	w.wants(w.reader, "POST", "/internet/exits", body, 422, "unknown_name")
}
