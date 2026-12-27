package api

import (
	"net/http"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/alerts"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// screen signs a wall screen in with its token, as the page /wall does, and gives its session.
func (b *bench) screen(board int64) person {
	b.t.Helper()
	token := made[apitypes.NewToken](b, b.admin, "POST", "/tokens", apitypes.TokenInput{Kind: "display", Name: "Wall", Role: "read-only", Days: 30, DashboardId: board})
	r := b.wants(b.nobody, "POST", "/session/display", apitypes.DisplaySignIn{Token: token.Secret}, http.StatusOK, "")
	return person{cookie: r.cookie(), csrf: into[apitypes.Me](b.t, r).CsrfToken}
}

// TestWhatNeedsALook: critical alerts come first, then the newest. Nobody's role shows an alert about a watched range on a
// screen that everybody sees (D-26), and the number of open alerts does not tell of it either.
func TestWhatNeedsALook(t *testing.T) {
	b := newBench(t)
	b.s.Alerts.List = alerts.List
	board := made[listOf[apitypes.Dashboard]](b, b.admin, "GET", "/dashboards", nil).Items[0]
	screen := b.screen(board.Id)
	if none := made[apitypes.WallToday](b, screen, "GET", "/wall/today", nil); none.Open != 0 || len(none.NeedsALook) != 0 {
		t.Fatalf("without alerts: %+v", none)
	}
	_, err := b.db.Exec(t.Context(), `WITH r AS (INSERT INTO alert_rule (name, kind, restricted, content) VALUES ('Contact', 'contact', true, '{}'), ('Traffic', 'traffic', false, '{}') RETURNING id, restricted)
		INSERT INTO alert (rule_id, cause_key, restricted, severity, opened_at, last_at, closed_at, title, detail)
		SELECT r.id, x.title, r.restricted, x.severity, now() - x.age * interval '1 minute', now(), CASE WHEN x.closed THEN now() END, x.title, '{"why":"For a reason."}' FROM r JOIN (VALUES
			(true, 'critical', 1, false, 'A watched range'), (false, 'warning', 2, false, 'New'), (false, 'warning', 9, false, 'Older'), (false, 'warning', 20, false, 'Oldest'),
			(false, 'critical', 60, false, 'Critical'), (false, 'critical', 3, true, 'Over')) x (restricted, severity, age, closed, title) ON x.restricted = r.restricted`)
	must(t, err)
	for name, who := range map[string]person{"a wall screen": screen, "read-only": b.reader, "operator": b.operator, "admin": b.admin} {
		got := made[apitypes.WallToday](b, who, "GET", "/wall/today", nil)
		if got.Open != 4 || len(got.NeedsALook) != 3 {
			t.Fatalf("%s sees %+v", name, got)
		}
		for i, want := range []string{"Critical", "New", "Older"} {
			if got.NeedsALook[i].Title != want {
				t.Errorf("%s sees %q at place %d, not %q", name, got.NeedsALook[i].Title, i, want)
			}
		}
	}
	b.wants(screen, "GET", "/alerts", nil, http.StatusForbidden, "refused")
}

// TestTheSitesOfAWall: a wall screen gets the place of each site, also of one that nothing measures, and the disabled ones stay away.
func TestTheSitesOfAWall(t *testing.T) {
	b := newBench(t)
	board := made[listOf[apitypes.Dashboard]](b, b.admin, "GET", "/dashboards", nil).Items[0]
	screen := b.screen(board.Id)
	latitude, longitude := 41.88, -87.63
	for _, in := range []apitypes.SiteInput{{Code: "S98", Name: "Example City", Kind: "field", Latitude: &latitude, Longitude: &longitude, Enabled: true}, {Code: "S97", Name: "Without a place", Kind: "gateway", Enabled: true}, {Code: "S96", Name: "Closed", Kind: "field"}} {
		made[apitypes.Site](b, b.admin, "POST", "/sites", in)
	}
	found := map[string]apitypes.WallSite{}
	for _, x := range made[apitypes.WallSites](b, screen, "GET", "/wall/sites", nil).Sites {
		found[x.Code] = x
	}
	if x := found["S98"]; x.Latitude == nil || *x.Latitude != latitude || *x.Longitude != longitude || x.Name != "Example City" || x.Routers != 0 {
		t.Errorf("S98: %+v", x)
	}
	if x := found["S97"]; x.Kind != "gateway" || x.Latitude != nil {
		t.Errorf("S97: %+v", x)
	}
	if _, has := found["S96"]; has {
		t.Error("a disabled site is on the wall")
	}
	b.wants(screen, "GET", "/sites", nil, http.StatusForbidden, "refused")
}
