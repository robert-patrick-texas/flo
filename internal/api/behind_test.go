package api

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestASiteBehindAFirewall says of S02 that it lies behind the firewall of DC1, and counts its past again.
func TestASiteBehindAFirewall(t *testing.T) {
	w := newWorld(t)
	path := "/sites/" + text(w.site["S02"])
	x := made[apitypes.Site](w.bench, w.reader, "GET", path, nil)
	in := apitypes.SiteInput{Code: x.Code, Name: x.Name, Kind: apitypes.SiteInputKind(x.Kind), RegionId: x.RegionId, BehindId: new(w.site["DC1"]), Enabled: true}
	put := path + "?revision=" + text(x.Revision)
	from := "&rebuild_from=" + w.end.AddDate(0, 0, -1).UTC().Format(time.RFC3339)
	e := made[apitypes.Effect](w.bench, w.admin, "PUT", put+from+"&dry_run=true", in)
	if !slices.ContainsFunc(e.Warnings, func(s string) bool { return strings.HasPrefix(s, "No router of DC1") }) || !slices.Contains(e.Warnings, knownLater) {
		t.Errorf("the warnings are %q", e.Warnings)
	}
	w.wants(w.admin, "PUT", put+"&rebuild_from="+w.end.AddDate(1, 0, 0).UTC().Format(time.RFC3339), in, 400, "invalid")
	out := made[apitypes.Site](w.bench, w.admin, "PUT", put+from, in)
	if out.Behind.Name != "DC1" {
		t.Errorf("it lies behind %+v", out.Behind)
	}
	var jobs int
	must(t, w.db.QueryRow(t.Context(), "SELECT count(*) FROM job WHERE kind = 'rebuild' AND input->>'kind' = 'site' AND (input->>'id')::bigint = $1", x.Id).Scan(&jobs))
	if jobs != 1 {
		t.Errorf("%d jobs count it again", jobs)
	}
	in.BehindId = &x.Id
	w.wants(w.admin, "PUT", path+"?revision="+text(out.Revision), in, 400, "invalid")
	rebuild := apitypes.Rebuild{Kind: "site", Id: x.Id, From: w.end.AddDate(0, 0, -1), To: w.end}
	if e := made[apitypes.Effect](w.bench, w.admin, "POST", "/rebuilds?dry_run=true", rebuild); !slices.Contains(e.Warnings, knownLater) {
		t.Errorf("the effect of a rebuild: %+v", e)
	}
	rebuild.Id = 99999
	w.wants(w.admin, "POST", "/rebuilds?dry_run=true", rebuild, 404, "not_found")
	rebuild.Id = 0
	w.wants(w.admin, "POST", "/rebuilds?dry_run=true", rebuild, 400, "invalid")
}

// TestThePagesKnowWhoCountsASiteBehindAFirewall: nothing counts S02 until DC1 has an interface with the role firewall. Its own router never does.
func TestThePagesKnowWhoCountsASiteBehindAFirewall(t *testing.T) {
	w := newWorld(t)
	x := made[apitypes.Site](w.bench, w.reader, "GET", "/sites/"+text(w.site["S02"]), nil)
	made[apitypes.Site](w.bench, w.admin, "PUT", "/sites/"+text(x.Id)+"?revision="+text(x.Revision), apitypes.SiteInput{Code: x.Code, Name: x.Name, Kind: apitypes.SiteInputKind(x.Kind), RegionId: x.RegionId, BehindId: new(w.site["DC1"]), Enabled: true})
	look := func(when, wall string, page ...string) {
		t.Helper()
		for _, x := range made[apitypes.WallSites](w.bench, w.reader, "GET", "/wall/sites", nil).Sites {
			if got := fmt.Sprint(x.Routers, x.CountedBy); x.Code == "S02" && got != wall {
				t.Errorf("%s the wall has %s, want %s", when, got, wall)
			}
		}
		var names []string
		for _, r := range made[apitypes.SitePage](w.bench, w.reader, "POST", "/sites/"+text(x.Id)+"/page", apitypes.Focus{Time: apitypes.TimeRange{Last: "2h"}}).CountedBy {
			names = append(names, r.Name)
		}
		if !slices.Equal(names, page) {
			t.Errorf("%s the page names %q, want %q", when, names, page)
		}
	}
	look("before", "0 []")
	made[apitypes.Effect](w.bench, w.admin, "POST", "/interfaces/roles", apitypes.RoleChange{Interfaces: []int64{w.ports["DC1 hosts"]}, Role: "firewall"})
	look("with a firewall", fmt.Sprintf("1 [%d]", w.router["DC1"]), "DC1-r01")
}

// TestWhatCountsIsNotUnknown: what counts at the firewall is no question any more, and the rest of it is.
func TestWhatCountsIsNotUnknown(t *testing.T) {
	w := newWorld(t)
	w.carry(flow{"198.18.1.10", "203.0.113.9", "S01 hosts", 443, 200}, flow{"198.18.1.200", "203.0.113.9", "S01 hosts", 443, 300})
	w.sql("INSERT INTO flow SELECT * REPLACE (toUInt8(%d) AS mark, toUInt8(%d) AS in_role) FROM flow WHERE bytes = 300", model.Kept, model.RoleFirewall)
	w.sql("ALTER TABLE flow UPDATE in_role = %d WHERE bytes = 200", model.RoleFirewall)
	list := made[listOf[apitypes.UnknownTraffic]](w.bench, w.reader, "GET", "/quality/unknown?last=2h", nil).Items
	if len(list) != 1 || list[0].Kind != "from-firewall" || list[0].Bytes != 300 || !strings.Contains(list[0].Detail, "whose firewall it lies behind") {
		t.Errorf("%+v", list)
	}
}

// TestTheAdviceAboutAFirewall: it goes by what the site of the addresses says already, and by the way that the traffic took.
func TestTheAdviceAboutAFirewall(t *testing.T) {
	w := newWorld(t)
	carry := func(bytes int, router string, role model.Role) {
		w.sql("INSERT INTO flow SELECT * REPLACE (toUInt64(%d) AS bytes, toUInt32(%d) AS router, toUInt8(%d) AS mark, toUInt8(%d) AS in_role) FROM (SELECT * FROM flow WHERE bytes = 200)", bytes, w.router[router], model.Kept, role)
	}
	w.carry(flow{"198.18.1.10", "203.0.113.9", "S01 hosts", 443, 200})
	carry(301, "DC1", model.RoleFirewall)
	carry(302, "S02", model.RoleFirewall)
	carry(303, "S02", model.RoleHosts)
	advice := func(want map[float64]string) {
		t.Helper()
		got := map[float64]string{}
		for _, x := range made[listOf[apitypes.UnknownTraffic]](w.bench, w.reader, "GET", "/quality/unknown?last=2h", nil).Items {
			got[x.Bytes] = string(x.Kind) + ": " + x.Detail
		}
		for bytes, start := range want {
			if !strings.HasPrefix(got[bytes], start) {
				t.Errorf("%g bytes: %q, want %q", bytes, got[bytes], start)
			}
		}
		if len(got) != len(want) {
			t.Errorf("%d rows, want %d: %v", len(got), len(want), got)
		}
	}
	advice(map[float64]string{301: "from-firewall: A DMZ or a VPN? Say at its site whose firewall it lies behind", 302: "from-firewall: A DMZ or a VPN? Say at its site"})
	x := made[apitypes.Site](w.bench, w.reader, "GET", "/sites/"+text(w.site["S01"]), nil)
	made[apitypes.Site](w.bench, w.admin, "PUT", "/sites/"+text(x.Id)+"?revision="+text(x.Revision), apitypes.SiteInput{Code: x.Code, Name: x.Name, Kind: apitypes.SiteInputKind(x.Kind), RegionId: x.RegionId, BehindId: new(w.site["DC1"]), Enabled: true})
	advice(map[float64]string{301: "from-firewall: S01 lies behind this firewall, and nobody had said so when this came. To count it: flo site rebuild S01.",
		302: "from-firewall: S01 lies behind the firewall of DC1, and this came from another one.", 303: "around-firewall: It lies behind the firewall of DC1, so it counts only as it arrives from there."})
}
