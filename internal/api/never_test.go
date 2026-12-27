package api

import (
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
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
