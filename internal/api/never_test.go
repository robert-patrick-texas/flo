package api

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestARouterThatNeverSent was imported, and others wait to be accepted. The page of the roles has nothing to do then: flo learns the
// interfaces from a router that sends.
func TestARouterThatNeverSent(t *testing.T) {
	b := newBench(t, noPasswords...)
	region := made[apitypes.Region](b, b.admin, "POST", "/regions", apitypes.RegionInput{Name: "West", Enabled: true})
	site := made[apitypes.Site](b, b.admin, "POST", "/sites", apitypes.SiteInput{Code: "S01", Name: "Example S01", Kind: "field", RegionId: &region.Id, Enabled: true})
	made[apitypes.RangeEntry](b, b.admin, "POST", "/range-entries", apitypes.RangeEntryInput{Prefix: "198.18.1.0/24", Site: "S01"})
	router := made[apitypes.Router](b, b.admin, "POST", "/routers", apitypes.RouterInput{Name: "s01-wan-r01", Address: "192.0.2.1", SiteId: site.Id, InterfacesFrom: "router", Enabled: true})
	at := b.clock.Now().UTC().Add(-time.Minute).Format("2006-01-02 15:04:00")
	must(t, b.flows.Do(t.Context(), ch.Query{Body: "INSERT INTO sender_1m (time, collector, address, domain, format, packets) VALUES ('" + at + "', 1, toIPv6('::ffff:192.0.2.77'), 0, 'netflow-v9', 10)"}))
	must(t, b.flows.Do(t.Context(), ch.Query{Body: "INSERT INTO router_1m (time, router, site, collector, reporting) VALUES ('" + at + "', " + text(router.Id) + ", " + text(site.Id) + ", 1, false)"}))
	steps, _ := stepsOf(b)
	if x := steps["routers"]; x.State != "next" || x.Page != "/admin/routers" || x.Detail != "1 router. 1 sender waiting to be accepted. flo keeps none of their flows yet." || steps["roles"].State != "later" {
		t.Errorf("%+v, and the roles %+v", x, steps["roles"])
	}
	if got := made[apitypes.Router](b, b.reader, "GET", "/routers/"+text(router.Id), nil); got.Health.State != "never" {
		t.Errorf("a router that never sent is %s", got.Health.State)
	}
}

// TestARouterThatIsNew has no minute yet. For two minutes nobody calls it silent, and it counts. Then it is silent like any other.
func TestARouterThatIsNew(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	r := made[apitypes.Router](w.bench, w.admin, "POST", "/routers", apitypes.RouterInput{Name: "S02-r02", Address: "192.0.2.9", SiteId: w.site["S02"], InterfacesFrom: "router", Enabled: true})
	look := func(what, state string, silent bool) {
		t.Helper()
		if got := made[apitypes.Router](w.bench, w.reader, "GET", "/routers/"+text(r.Id), nil).Health.State; string(got) != state {
			t.Errorf("%s it is %s", what, got)
		}
		if got := w.faultsOf("30m")["S02-r02"]; slices.Contains(got, "silent") != silent {
			t.Errorf("%s its faults are %v", what, got)
		}
	}
	w.later(0)
	look("at first", "unknown", false)
	if st := made[apitypes.Status](w.bench, w.reader, "GET", "/status", nil); st.RoutersExpected != 4 || st.RoutersReporting != 3 || strings.Contains(strings.Join(st.Faults, " "), "silent") {
		t.Errorf("at first %+v", st)
	}
	w.later(3 * time.Minute)
	look("later", "never", true)
}

// TestARouterThatIsBack sends in the newest two minutes, which are not in the period yet.
func TestARouterThatIsBack(t *testing.T) {
	w := newWorld(t)
	w.end = w.end.Add(2 * time.Minute)
	w.measure(func(code string, ago int, m *model.RouterMinute) {
		if code == "S02" && ago >= 2 && ago < 20 {
			m.Reporting, m.Packets, m.Records = false, 0, 0
		}
	})
	for _, f := range made[listOf[apitypes.RouterFault]](w.bench, w.reader, "GET", "/quality/routers?last=30m", nil).Items {
		if f.Router.Name == "S02-r01" && f.Fault == "silent" {
			if !strings.Contains(f.Detail, "the router sends again") {
				t.Errorf("it is back: %q", f.Detail)
			}
			return
		}
	}
	t.Error("nothing says that it was silent")
}
