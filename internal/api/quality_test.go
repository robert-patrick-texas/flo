package api

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestTheQualityOfTheNetwork: S02 lost a fifth of its records in the last half hour, and the rest is well. The period ends with a full hour, so
// the share of that hour is 0.9 and what the rounding of the database adds.
func TestTheQualityOfTheNetwork(t *testing.T) {
	w := newWorld(t)
	w.clock.Set(w.clock.Now().Truncate(time.Hour).Add(2*time.Minute + 10*time.Second))
	w.end = model.Settled(w.clock.Now())
	w.carry(append([]flow{{"198.18.200.9", "198.18.3.5", "S01 hosts", 53, 40}, {"198.18.2.77", "198.18.3.5", "S01 hosts", 53, 30}, {"203.0.113.50", "198.18.3.5", "S01 hosts", 53, 20}}, usual...)...)
	const all = 1790.0
	q := made[apitypes.Quality](w.bench, w.reader, "GET", "/quality?last=2h", nil)
	is(t, "traffic without a known range", q.UnknownEnterprise, 40/all)
	is(t, "traffic without an organization", q.NoOrganization, 0) // the near end of each flow has one: the server at DC1
	if q.Coverage == nil || *q.Coverage >= 1 || *q.Coverage < 0.9 || !strings.Contains(q.Headline, "2 routers need attention.") || strings.HasPrefix(q.Headline, "100%") {
		t.Errorf("%+v", q)
	}
	g := made[apitypes.CoverageGrid](w.bench, w.reader, "GET", "/quality/coverage?last=24h", nil)
	if len(g.Sites) != 3 || g.Sites[2].Site.Name != "S02" || g.Step != 3600 {
		t.Fatalf("%+v", g)
	}
	n := len(g.Sites[2].Out)
	is(t, "an hour of S01 in the middle", g.Sites[1].Out[n-3], 1)
	is(t, "the last hour of S01", g.Sites[1].Out[n-1], 1)
	if g.Sites[1].Out[2] != nil || *g.Sites[2].Out[n-1] > 0.9001 || g.Sites[1].NoRouter {
		t.Errorf("S01 long ago: %v. S02 now: %v. No router: %v", g.Sites[1].Out[2], *g.Sites[2].Out[n-1], g.Sites[1].NoRouter)
	}
	loss := made[apitypes.LossGrid](w.bench, w.reader, "GET", "/quality/loss?last=30m", nil)
	if len(loss.Routers) != 1 || loss.Routers[0].Router.Name != "S02-r01" {
		t.Fatalf("%+v", loss)
	}
	is(t, "what S02 lost", loss.Routers[0].Lost[3], 0.2)
	faults := map[string]string{}
	for _, f := range made[listOf[apitypes.RouterFault]](w.bench, w.reader, "GET", "/quality/routers?last=30m", nil).Items {
		faults[f.Router.Name] += string(f.Fault) + " "
	}
	if len(faults) != 2 || faults["S02-r01"] != "losing " || faults["S01-r01"] != "missing-field " {
		t.Errorf("the faults are %v", faults)
	}
	unknown := map[string]float64{}
	for _, x := range made[listOf[apitypes.UnknownTraffic]](w.bench, w.reader, "GET", "/quality/unknown?last=2h", nil).Items {
		unknown[string(x.Kind)+" "+x.Prefix+" "+x.SiteOfRouter.Name] = x.Bytes
	}
	if len(unknown) != 3 || unknown["no-range 198.18.200.0/24 S01"] != 40 || unknown["wrong-site 198.18.2.0/24 S01"] != 30 || unknown["spoofed 203.0.113.0/24 S01"] != 20 {
		t.Errorf("the unknown traffic is %v", unknown)
	}
	b := made[apitypes.Balance](w.bench, w.reader, "GET", "/quality/balance?last=2h", nil)
	is(t, "what entered", b.Entered, all)
	is(t, "what left", b.Left, 1000) // to the server at DC1. What S01 got back left by no router that counts
}

// TestAFloWithoutARouter does not say that every router is well: there is none.
func TestAFloWithoutARouter(t *testing.T) {
	if said := headline(nil, []model.Router{{Retired: true}}, 0); said != "flo has no router yet, so nothing is measured." {
		t.Error(said)
	}
	if said := headline(nil, []model.Router{{}}, 0); !strings.Contains(said, "No router needs attention.") {
		t.Error(said)
	}
}

// TestTheFirstMinutesOfANetwork: the newest minutes count, and have no coverage yet. A coverage of 0 says that nothing counts.
func TestTheFirstMinutesOfANetwork(t *testing.T) {
	for name, flows := range map[string][]flow{"counts": usual, "counts nothing": {{"198.18.3.10", "198.18.1.10", "S01 wan", 443, 1000}}} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.carry(flows...)
			w.sql("ALTER TABLE coverage_1m UPDATE share = 0, reporting = 0 WHERE 1")
			st := made[apitypes.Status](w.bench, w.reader, "GET", "/status", nil)
			if name == "counts" && st.CoverageHour != nil || name != "counts" && (st.CoverageHour == nil || *st.CoverageHour != 0) {
				t.Errorf("%+v", st)
			}
		})
	}
}

// TestACollectorAndItsRouters: the health that the lists, the header and Prometheus show.
func TestACollectorAndItsRouters(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	c := made[listOf[apitypes.Collector]](w.bench, w.admin, "GET", "/collectors", nil)
	if len(c.Items) != 1 || c.Items[0].RecordsPerSecond != 10 || c.Items[0].Peak != 20 || c.Items[0].Role != "primary" || c.Items[0].DiskDaysLeft != nil || len(c.Items[0].Warnings) != 0 {
		t.Errorf("%+v", c.Items)
	}
	line := made[apitypes.CollectorSeries](w.bench, w.admin, "GET", "/collectors/1/series?last=1h", nil)
	is(t, "records a second", line.Records[10], 10)
	r := made[apitypes.Router](w.bench, w.reader, "GET", "/routers/"+text(w.router["S02"]), nil)
	if r.Health.State != "reporting" || r.Health.Peak != 5 || r.Health.Last == nil || len(r.Health.Faults) != 1 || len(r.Health.Trend) != trendCells || r.Interfaces != 2 {
		t.Errorf("%+v", r.Health)
	}
	is(t, "what S02 lost in the past hour", &r.Health.Lost, 50.0*30/(50*30+200*58)) // the last two minutes are not there yet
	is(t, "its rate, while two of the last five minutes are on their way", &r.Health.RecordsPerSecond, 200.0/60)
	is(t, "its average", &r.Health.Average, 200.0/60)
	trouble := made[listOf[apitypes.Router]](w.bench, w.reader, "GET", "/routers?trouble=true", nil)
	if trouble.Total != 1 || trouble.Items[0].Name != "S02-r01" {
		t.Errorf("in trouble: %+v", trouble)
	}
	waiting := made[listOf[apitypes.Sender]](w.bench, w.admin, "GET", "/senders", nil)
	if len(waiting.Items) != 1 || waiting.Items[0].Address != "192.0.2.77" || waiting.Items[0].PacketsPerSecond != 2 {
		t.Errorf("%+v", waiting.Items)
	}
	st := made[apitypes.Status](w.bench, w.reader, "GET", "/status", nil)
	if st.RoutersReporting != 3 || st.RoutersExpected != 3 || st.SendersWaiting != 1 || st.RecordsPerSecond != 10 || st.CoverageHour == nil || len(st.Faults) != 0 {
		t.Errorf("%+v", st)
	}
	if h := made[apitypes.Health](w.bench, w.nobody, "GET", "/health", nil); h.Status != "ok" {
		t.Errorf("%+v", h)
	}
	if r := w.send(w.admin, "POST", "/senders/ignore", apitypes.SenderAddress{Address: "192.0.2.77", Ignored: true}); r.status != 204 {
		t.Errorf("%d %s", r.status, r.body)
	}
	if n := made[listOf[apitypes.Sender]](w.bench, w.admin, "GET", "/senders", nil).Total; n != 0 {
		t.Errorf("%d senders wait after one is ignored", n)
	}
	if hidden := made[listOf[apitypes.Sender]](w.bench, w.admin, "GET", "/senders?ignored=true", nil); hidden.Total != 1 || !hidden.Items[0].Ignored {
		t.Errorf("%+v", hidden)
	}
	report := made[apitypes.RouterReport](w.bench, w.reader, "GET", "/routers/"+text(w.router["S01"])+"/report", nil)
	if len(report.Domains) != 1 || *report.Domains[0].ActiveSeconds != 60 || report.Domains[0].IdleSeconds != nil || report.Domains[0].Unknown[0] != "9/999" || len(report.Domains[0].Templates) != 1 {
		t.Errorf("%+v", report)
	}
	is(t, "the rate in the report", &report.Domains[0].RecordsPerSecond, 200.0/60)
	events := made[listOf[apitypes.RouterEvent]](w.bench, w.reader, "GET", "/router-events?router="+text(w.router["S01"]), nil)
	if events.Total != 1 || events.Items[0].Kind != "restarted" || events.Items[0].Router.Name != "S01-r01" {
		t.Errorf("%+v", events)
	}
	busy := made[listOf[apitypes.Site]](w.bench, w.reader, "GET", "/sites?busy=true&kind=field", nil)
	if busy.Total != 2 || busy.Items[0].Busiest.Circuit.Name != "S01 main" || busy.Items[1].Busiest.Circuit.Name != "" {
		t.Errorf("%+v", busy)
	}
}

// TestTheReceiveBuffer: the kernel says 256 MB when it gave 128 for packets. That is what was asked, or too little.
func TestTheReceiveBuffer(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	for asked, warnings := range map[int]int{128 << 20: 0, 200 << 20: 1} {
		w.sql("ALTER TABLE collector_1m UPDATE buffer_asked = %d WHERE 1", asked)
		c := made[listOf[apitypes.Collector]](w.bench, w.admin, "GET", "/collectors", nil).Items[0]
		if c.BufferGot != 128<<20 || len(c.Warnings) != warnings {
			t.Errorf("asked %d, got %d: %q", asked, c.BufferGot, c.Warnings)
		}
	}
}

// TestTheDryRunOfARebuild says its period in the zone of flo, as every page does.
func TestTheDryRunOfARebuild(t *testing.T) {
	b := newBench(t, `time.zone = "America/New_York"`)
	from := time.Date(2026, 12, 26, 5, 0, 0, 0, time.UTC)
	e := made[apitypes.Effect](b, b.admin, "POST", "/rebuilds?dry_run=true", apitypes.Rebuild{Kind: "category", From: from, To: from.AddDate(0, 0, 1)})
	if e.Summary != "flo looks again at the stored flows from 2026-12-26 00:00 to 2026-12-27 00:00 EST." {
		t.Error(e.Summary)
	}
}

// TestWhatADryRunSays: the traffic of a new range is that of its addresses, and not that of the range around it.
func TestWhatADryRunSays(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	const all = 1700.0
	for name, x := range map[string]struct {
		method, path string
		in           any
		who          person
		want         float64
	}{
		"a new range in a site":     {"POST", "/range-entries", apitypes.RangeEntryInput{Prefix: "198.18.1.0/25", Site: "S02"}, w.admin, 1400},
		"a new range outside":       {"POST", "/labels", apitypes.LabelInput{Name: "Shop", Ranges: []string{"203.0.113.0/28"}, Enabled: true}, w.operator, 200},
		"a range without traffic":   {"POST", "/labels", apitypes.LabelInput{Name: "Quiet", Ranges: []string{"203.0.113.128/28"}, Enabled: true}, w.operator, 0},
		"a label that loses all":    {"PUT", "/labels/" + text(w.label) + "?revision=1", apitypes.LabelInput{Name: "Contractors", Ranges: []string{}, Enabled: true}, w.operator, 300},
		"ranges to an organization": {"POST", "/organizations/assign", apitypes.Assign{Ranges: []string{"198.18.3.0/24"}}, w.admin, 1500},
	} {
		sign := "?"
		if strings.Contains(x.path, "?") {
			sign = "&"
		}
		e := made[apitypes.Effect](w.bench, x.who, x.method, x.path+sign+"dry_run=true", x.in)
		is(t, name, e.BytesDay, x.want)
		is(t, name+" as a share", e.ShareDay, x.want/all)
	}
	if e := made[apitypes.Effect](w.bench, w.admin, "POST", "/regions?dry_run=true", apitypes.RegionInput{Name: "East", Enabled: true}); e.BytesDay != nil {
		t.Errorf("a change that touches no range says %g bytes", *e.BytesDay)
	}
	port := w.ports["S01 hosts"]
	e := made[apitypes.Effect](w.bench, w.admin, "POST", "/interfaces/roles?dry_run=true", apitypes.RoleChange{Interfaces: []int64{port}, Role: "wan", RebuildFrom: w.end.AddDate(0, 0, -1)})
	if e.RecordsChanged == nil || *e.RecordsChanged != 3 {
		t.Errorf("%v records would count in another way, want 3", e.RecordsChanged)
	}
	for measured, want := range map[apitypes.Measured]int64{"leaving": 3, "arriving": 0} {
		if e := made[apitypes.Effect](w.bench, w.admin, "POST", "/interfaces/roles?dry_run=true", apitypes.RoleChange{Interfaces: []int64{port}, Role: "hosts", Measured: measured, RebuildFrom: w.end.AddDate(0, 0, -1)}); e.RecordsChanged == nil || *e.RecordsChanged != want {
			t.Errorf("measured %s, %v records would count in another way, want %d", measured, e.RecordsChanged, want)
		}
	}
	rebuild := apitypes.Rebuild{Kind: "role", Id: port, From: w.end.AddDate(0, 0, -1), To: w.end, Reason: "A test"}
	if e := made[apitypes.Effect](w.bench, w.admin, "POST", "/rebuilds?dry_run=true", rebuild); e.RecordsChanged == nil || *e.RecordsChanged != 0 {
		t.Errorf("%v records differ from a role that did not change", e.RecordsChanged)
	}
	made[apitypes.JobRef](w.bench, w.admin, "POST", "/rebuilds", rebuild)
	w.wants(w.admin, "POST", "/rebuilds", rebuild, 409, "busy")
	rebuild.Reason = ""
	w.wants(w.admin, "POST", "/rebuilds", rebuild, 400, "invalid")
}

// TestASearchThatNoTagCanTake is refused before there is a job: that one would fail each time, and its warning would stay.
func TestASearchThatNoTagCanTake(t *testing.T) {
	b := newBench(t)
	in := apitypes.Rebuild{Kind: "tag-add", Id: 1, From: time.Now().Add(-2 * time.Hour), To: time.Now().Add(-time.Hour), Reason: "Case 1234"}
	for _, in.Match = range []string{"sit:S01", "far.site:S01", ">1GB"} {
		for _, path := range []string{"/rebuilds?dry_run=true", "/rebuilds"} {
			b.wants(b.admin, "POST", path, in, 422, "not_possible")
		}
	}
	in.Match = "port:445"
	made[apitypes.JobRef](b, b.admin, "POST", "/rebuilds", in)
}

// TestAFullDisk: the collector cannot store its warning while the disk of the flow database is full. The status names the disk all the same.
func TestAFullDisk(t *testing.T) {
	b := newBench(t)
	b.s.FullDisks = func() []string { return []string{"The disk of /var/lib/clickhouse is 100% full."} }
	if st := made[apitypes.Status](b, b.reader, "GET", "/status", nil); !slices.Contains(st.Faults, "The disk of /var/lib/clickhouse is 100% full.") {
		t.Errorf("%q", st.Faults)
	}
}
