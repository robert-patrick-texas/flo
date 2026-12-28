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

// TestAWallKnowsWhoCountsASiteBehindAFirewall: S01 has a router that faces its people, so that one counts. S09 has none.
func TestAWallKnowsWhoCountsASiteBehindAFirewall(t *testing.T) {
	w := newWorld(t)
	made[apitypes.Site](w.bench, w.admin, "POST", "/sites", apitypes.SiteInput{Code: "S09", Name: "Example VPN", Kind: "field", BehindId: new(w.site["DC1"]), Enabled: true})
	made[apitypes.Effect](w.bench, w.admin, "POST", "/interfaces/roles", apitypes.RoleChange{Interfaces: []int64{w.ports["DC1 hosts"]}, Role: "firewall"})
	got := map[string]string{}
	for _, x := range made[apitypes.WallSites](w.bench, w.reader, "GET", "/wall/sites", nil).Sites {
		got[x.Code] = fmt.Sprint(x.Routers, x.CountedBy)
	}
	if want := fmt.Sprintf("1 [%d]", w.router["DC1"]); got["S09"] != want || got["S01"] != "1 []" {
		t.Errorf("got %v, want S09 with %s", got, want)
	}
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
