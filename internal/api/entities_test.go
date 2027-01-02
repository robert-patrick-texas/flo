package api

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/insight/entity"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// used is a world in which three hosts of two sites use one server of DC1, and that server uses one of S02.
func used(t *testing.T) *world {
	w := newWorld(t)
	w.carry(flow{"198.18.1.5", "198.18.3.10", "S01 hosts", 443, 1_000_000}, flow{"198.18.1.6", "198.18.3.10", "S01 hosts", 443, 2000}, flow{"198.18.1.6", "198.18.3.10", "S01 hosts", 445, 500},
		flow{"198.18.2.7", "198.18.3.10", "S02 hosts", 443, 300}, flow{"198.18.3.10", "198.18.2.20", "DC1 hosts", 445, 4000}, flow{"198.18.1.5", "203.0.113.9", "S01 hosts", 443, 70})
	return w
}

// since gives flo one hour of traffic so many days ago. Without it, in the first hours of a month in UTC, the coverage of the day before makes each period begin
// at that midnight. It is in the detailed tables too, as real traffic is. Else flo finds that the detail of all days before today is gone, and in the first hours
// of a day in UTC a period that begins before midnight has none.
func (w *world) since(days int) {
	at, router := w.end.AddDate(0, 0, -days).Truncate(time.Hour).Unix(), w.router["S01"]
	for _, table := range []string{"interface_1h", "interface_1m"} {
		w.sql("INSERT INTO %s (time, router, interface, direction, category, dscp, collector, bytes, packets, flows, batch) SELECT %d, %d, 1, 1, 1, 0, 1, 1, 1, 1, 1", table, at, router)
	}
	w.sql("INSERT INTO flow (time, router, start, end, exported, received, bytes, packets, mark) SELECT %[1]d, %[2]d, %[1]d, %[1]d, %[1]d, %[1]d, 1, 1, 1", at, router)
}

func (w *world) lately() apitypes.Focus { return apitypes.Focus{Time: apitypes.TimeRange{Last: "2h"}} }

func names[T any](list []T, name func(T) string) string {
	var out []string
	for _, x := range list {
		out = append(out, name(x))
	}
	return strings.Join(out, "; ")
}

func use(x apitypes.ServiceUse) string {
	return fmt.Sprintf("%d/%d %d clients %.0f", x.Protocol, x.Port, x.Clients, x.Bytes)
}
func need(x apitypes.ServiceNeed) string {
	return fmt.Sprintf("%s at %s, %d/%d %.0f", x.Server.Address, x.Server.Site.Name, x.Protocol, x.Server.Port, x.Bytes)
}

func TestAServer(t *testing.T) {
	w := used(t)
	for _, who := range []person{w.reader, w.admin} {
		s := made[apitypes.ServerPage](w.bench, who, "POST", "/servers/198.18.3.10", w.lately())
		if got := names(s.Services, use); got != "6/443 3 clients 1002300; 6/445 1 clients 500" {
			t.Errorf("it offers %s", got)
		}
		if got := names(s.Sites, func(x apitypes.ServerSite) string { return fmt.Sprintf("%s %d %.0f", x.Site.Name, x.Clients, x.Bytes) }); got != "S01 2 1002500; S02 1 300" {
			t.Errorf("used by %s", got)
		}
		if got := names(s.Needs, need); got != "198.18.2.20 at S02, 6/445 4000" {
			t.Errorf("it needs %s", got)
		}
		// S02 loses records in the last half hour, so the number can be too low.
		if s.Outage != "At least 3 hosts at 2 sites used it in this period." || *s.Clients != 3 || *s.Outside != 0 || *s.Bytes != 1_002_800 || s.Info.Coverage.Status != "incomplete" || *s.Unstarted != 0 {
			t.Errorf("%s %+v", s.Outage, s)
		}
	}
	quiet := made[apitypes.ServerPage](w.bench, w.reader, "POST", "/servers/198.18.3.99", w.lately())
	if quiet.Outage != "Nobody was seen to use it in this period, but a part of the traffic is missing." || quiet.Unstarted != nil {
		t.Errorf("%s %v", quiet.Outage, quiet.Unstarted)
	}
	w.wants(w.reader, "POST", "/servers/made-up", w.lately(), 400, "invalid")
}

func TestAHost(t *testing.T) {
	w := used(t)
	h := made[apitypes.HostPage](w.bench, w.reader, "POST", "/hosts/198.18.1.5", w.lately())
	if *h.Out != 1_000_070 || *h.In != 0 || *h.Hosts != 2 || len(h.Serves) != 0 || h.About.Site.Name != "S01" || h.FirstSeen.IsZero() || len(h.New) != 0 || !h.NewSince.IsZero() {
		t.Errorf("%+v", h)
	}
	h = made[apitypes.HostPage](w.bench, w.reader, "POST", "/hosts/198.18.3.10", w.lately())
	if got := names(h.Serves, use); got != "6/443 3 clients 1002300; 6/445 1 clients 500" || *h.Out != 4000 || *h.In != 1_002_800 || *h.Hosts != 4 {
		t.Errorf("it serves %s, %v in, %v out, %d hosts", got, *h.In, *h.Out, h.Hosts)
	}
	// The selection of the page narrows it, and the host is in that selection too.
	f := w.lately()
	f.Selection = []model.Term{{Field: "host", Values: []string{"198.18.3.10"}}, {Field: "site", Values: []string{text(w.site["S02"])}}}
	h = made[apitypes.HostPage](w.bench, w.reader, "POST", "/hosts/198.18.3.10", f)
	if got := names(h.Serves, use); got != "6/443 1 clients 300" || *h.Hosts != 2 { // the two of S02: one that it serves, and one that it uses
		t.Errorf("beside S02 it serves %s, %d hosts", got, h.Hosts)
	}
}

// older stores a number of records of S01 to DC1 from some days ago.
func (w *world) older(src, dst string, days, records int) {
	w.sql("INSERT INTO flow (time, router, start, end, exported, received, src_addr, dst_addr, src_site, dst_site, src_scope, dst_scope, bytes, packets, mark, initiator, protocol) SELECT s, %[2]d, fromUnixTimestamp64Milli(s * 1000), fromUnixTimestamp64Milli(s * 1000 + 1000), now64(), now64(), toIPv6('::ffff:%[5]s'), toIPv6('::ffff:%[6]s'), %[3]d, %[4]d, 1, 1, 10, 1, 1, 1, 6 FROM (SELECT toInt64(%[1]d - intDiv(number, 1000)) AS s FROM numbers(%[7]d))",
		w.end.AddDate(0, 0, -days).Unix(), w.router["S01"], w.site["S01"], w.site["DC1"], src, dst, records)
}

// TestTheNewNetworksOfAHost: they are of the selection of the page. When that question reads too much, the page goes on without it.
func TestTheNewNetworksOfAHost(t *testing.T) {
	w := newWorld(t, "query.read_records = 1000000")
	w.older("198.18.1.77", "198.18.3.77", 3, 1)
	w.sql("INSERT INTO coverage_1m (time, site, direction, collector, expected, reporting, share) SELECT %d, %d, 2, 1, 1, 1, 1", w.end.Add(-3*24*time.Hour).Unix()/60*60, w.site["S01"])
	w.carry(flow{"198.18.1.5", "198.18.3.10", "S01 hosts", 443, 1_000_000})
	host := func(site string) apitypes.HostPage {
		f := w.lately()
		f.Selection = []model.Term{{Field: "host", Values: []string{"198.18.1.5"}}, {Field: "far.site", Values: []string{text(w.site[site])}}}
		return made[apitypes.HostPage](w.bench, w.reader, "POST", "/hosts/198.18.1.5", f)
	}
	if h := host("DC1"); len(h.New) != 1 || h.NewSince.IsZero() || !strings.Contains(h.NewNote, "flo saw") {
		t.Errorf("at DC1: %+v since %s, %q", h.New, h.NewSince, h.NewNote)
	}
	if h := host("S02"); len(h.New) != 0 || h.NewSince.IsZero() {
		t.Errorf("at S02: %+v since %s, %q", h.New, h.NewSince, h.NewNote)
	}
	w.older("198.18.1.5", "198.18.3.10", 1, 1_100_000) // where there are too many further back, flo looks back less far
	w.later(3 * time.Second)
	if h := host("DC1"); len(h.New) != 0 || !h.NewSince.IsZero() || *h.Out != 1_000_000 || h.NewNote != "What is new is not known now: The answer would read too many flows." {
		t.Errorf("with a million older records: %+v since %s, %q, out %v", h.New, h.NewSince, h.NewNote, *h.Out)
	}
}

// TestALookIsOneSearch: the web page has the address in its path and in its selection. What flo refuses is no search.
func TestALookIsOneSearch(t *testing.T) {
	w := used(t)
	logged := func() int { return w.count("SELECT count(*) FROM search_log") }
	f := w.lately()
	f.Selection = []model.Term{{Field: "nothing", Values: []string{"1"}}}
	w.wants(w.reader, "POST", "/servers/198.18.3.10", f, 400, "invalid")
	if n := logged(); n != 0 {
		t.Errorf("%d lines for a question that flo refused", n)
	}
	f.Selection = []model.Term{{Field: "host", Values: []string{"198.18.3.10"}}}
	for _, focus := range []apitypes.Focus{f, w.lately()} {
		made[apitypes.ServerPage](w.bench, w.reader, "POST", "/servers/198.18.3.10", focus)
	}
	if n := logged(); n != 1 {
		t.Errorf("%d lines for one search", n)
	}
}

func TestASiteAndAnApplication(t *testing.T) {
	w := used(t)
	s := made[apitypes.SitePage](w.bench, w.reader, "POST", "/sites/"+text(w.site["S01"])+"/page", w.lately())
	if got := names(s.DependsOn, need); got != "198.18.3.10 at DC1, 6/443 1002000; 198.18.3.10 at DC1, 6/445 500" {
		t.Errorf("it depends on %s", got)
	}
	if got := strings.Join(s.Facts, ", "); got != "1 router, 2 ranges, 2 active hosts" || *s.Hosts != 2 {
		t.Errorf("the facts are %s", got)
	}
	var web int64
	for _, x := range made[listOf[apitypes.Category]](w.bench, w.reader, "GET", "/categories", nil).Items {
		if x.Slug == "web-browsing" {
			web = x.Id
		}
	}
	a := made[apitypes.ApplicationPage](w.bench, w.reader, "POST", "/categories/"+text(web)+"/page", w.lately())
	if got := names(a.Servers, func(x apitypes.ServerUse) string {
		return fmt.Sprintf("%s %d clients at %d sites %.0f", x.Server.Address, x.Clients, x.Sites, x.Bytes)
	}); got != "198.18.3.10 3 clients at 2 sites 1002300; 203.0.113.9 1 clients at 1 sites 70" || *a.Sites != 2 || *a.Hosts != 3 {
		t.Errorf("%s is used from %d sites by %d hosts: %s", a.Category.Name, *a.Sites, *a.Hosts, got)
	}
	for _, path := range []string{"/sites/99999/page", "/categories/99999/page", "/interfaces/99999/page", "/routers/99999/page"} {
		w.wants(w.reader, "POST", path, w.lately(), 404, "not_found")
	}
}

// linePage asks for the page of an interface.
func (w *world) linePage(port string, when apitypes.TimeRange) apitypes.InterfacePage {
	return made[apitypes.InterfacePage](w.bench, w.reader, "POST", "/interfaces/"+text(w.ports[port])+"/page", apitypes.Focus{Time: when})
}

// reading stores one of the wide area interface of S01.
func (w *world) reading(at time.Time, seconds, out int) {
	w.sql("INSERT INTO interface_counter (time, router, interface, seconds, in_bytes, out_bytes, in_errors, out_errors, in_drops, source) SELECT %d, %d, 2, %d, 0, %d, 1, 0, 2, 'snmp'", at.Unix(), w.router["S01"], seconds, out)
}

const carried = 1_000_000 + 2000 + 500 + 70 + (1001+3+1+1)*18 // what leaves S01 in used, with its framing

// TestAnInterface: the counters hold 18 bytes more for each packet than the flows, and the page says that the flows explain all.
func TestAnInterface(t *testing.T) {
	w := used(t)
	when := w.lately().Time
	i := w.linePage("S01 wan", when)
	if i.FromCounters || i.Out.Measured != nil || i.Out.Explained != nil || i.CounterShare != nil || i.Errors != nil || len(i.CounterOut) != 0 || i.Out.P95 == nil || *i.Out.CircuitRate != 1_000_000 || i.Out.PortSpeed != nil || !strings.Contains(i.Note, "no counters") {
		t.Errorf("without counters: %+v", i)
	}
	begin := w.end.Add(-time.Hour).Truncate(5 * time.Minute)
	for n := range 24 {
		bytes := 0
		if n == 12 {
			bytes = carried
		}
		w.reading(begin.Add(time.Duration(n-12)*5*time.Minute), 300, bytes)
	}
	i = w.linePage("S01 wan", when)
	if !i.FromCounters || i.Out.Explained == nil || math.Abs(*i.Out.Explained-1) > 1e-9 || i.Out.Measured == nil || i.Step != 300 || len(i.CounterOut) != len(i.FlowOut) || i.Drops == nil || *i.Drops < 40 || *i.Errors != *i.Drops/2 {
		t.Fatalf("with counters: %+v, %s", i, i.Note)
	}
	if *i.In.Measured != 0 || i.In.Explained != nil || !strings.Contains(i.Note, "explain 100% out") {
		t.Errorf("nothing came in: %+v, %s", i.In, i.Note)
	}
	// A selection of the page does not change what the interface carried.
	f := w.lately()
	f.Direction, f.Selection = "in", []model.Term{{Field: "app", Values: []string{"1"}}}
	if again := made[apitypes.InterfacePage](w.bench, w.reader, "POST", "/interfaces/"+text(w.ports["S01 wan"])+"/page", f); again.Out.Explained == nil || math.Abs(*again.Out.Explained-1) > 1e-9 {
		t.Errorf("with a selection: %+v", again.Out)
	}
}

// TestOneReadingIsLost: it is the one in which the line was busy. Over a week a step is an hour, and nobody can compare that hour.
func TestOneReadingIsLost(t *testing.T) {
	w := used(t)
	busy := w.end.Add(-time.Hour) // the transfers: a minute from here
	first := busy.Truncate(time.Hour).Add(-time.Hour)
	for n := range 24 {
		if at := first.Add(time.Duration(n) * 5 * time.Minute); !at.Add(5*time.Minute).After(busy) || at.After(busy.Add(time.Minute)) {
			w.reading(at, 300, 1000)
		}
	}
	for _, last := range []string{"3h", "7d"} {
		i := w.linePage("S01 wan", apitypes.TimeRange{Last: last})
		if i.Out.Explained != nil && *i.Out.Explained > 1 || strings.Contains(i.Note, "More than all") || i.CounterShare == nil || *i.CounterShare > 0.7 || !strings.Contains(i.Note, "The counters cover") {
			t.Errorf("%s, step %d: %+v, %v, %s", last, i.Step, i.Out, i.CounterShare, i.Note)
		}
	}
}

// TestTheRouterWasSilentForAPart: the rate of its flows is that of the other 40 minutes of the hour, and says nothing of the whole.
func TestTheRouterWasSilentForAPart(t *testing.T) {
	w := used(t)
	busy := w.end.Add(-time.Hour)
	hour := busy.Truncate(time.Hour)
	for n := range 12 {
		at, bytes := hour.Add(time.Duration(n)*5*time.Minute), 0
		if !at.After(busy) && at.Add(5*time.Minute).After(busy) {
			bytes = carried
		}
		w.reading(at, 300, bytes)
	}
	week := apitypes.TimeRange{Last: "7d"}
	if i := w.linePage("S01 wan", week); i.Out.Explained == nil || math.Abs(*i.Out.Explained-1) > 1e-9 {
		t.Errorf("while it reports: %+v, %s", i.Out, i.Note)
	}
	silent := hour
	if busy.Before(hour.Add(30 * time.Minute)) {
		silent = hour.Add(35 * time.Minute)
	}
	w.sql("INSERT INTO router_1m SELECT * REPLACE (false AS reporting) FROM router_1m WHERE router = %d AND time >= %d AND time < %d", w.router["S01"], silent.Unix(), silent.Add(20*time.Minute).Unix())
	w.later(time.Second)
	if i := w.linePage("S01 wan", week); i.Out.Explained != nil {
		t.Errorf("silent from %s: explained %v, %s", silent, *i.Out.Explained, i.Note)
	}
}

// TestOneReadingOfAll: it holds just what the flows do. No step has all of its counters, so nobody can compare, and the figures say
// how little of the period they are of.
func TestOneReadingOfAll(t *testing.T) {
	w := used(t)
	begin := w.end.Add(-61 * time.Minute)
	if begin.Truncate(5 * time.Minute).Equal(begin) {
		begin = begin.Add(-time.Minute) // it lies across two steps, whenever the test runs
	}
	w.reading(begin, 300, carried)
	w.since(31)
	for last, share := range map[string]float64{"2h": 300. / 7200, "24h": 300. / 86400, "30d": 300. / 86400 / 30} {
		i := w.linePage("S01 wan", apitypes.TimeRange{Last: last})
		if i.Out.Explained != nil || i.CounterShare == nil || math.Abs(*i.CounterShare-share) > share/10 || !strings.Contains(i.Note, "nobody knows how much the flows explain. The counters cover") {
			t.Errorf("%s, step %d: %+v, %v, %s", last, i.Step, i.Out, i.CounterShare, i.Note)
		}
	}
}

// TestTheClocksOfTheRouter: a router counts 298 seconds where 300 went by, and polls lie across the steps. No reading is lost there.
func TestTheClocksOfTheRouter(t *testing.T) {
	w := used(t)
	begin := w.end.Add(-3*time.Hour - 97*time.Second)
	for n := range 38 { // past the end
		at, bytes := begin.Add(time.Duration(n)*5*time.Minute), 0
		if busy := w.end.Add(-time.Hour); !at.After(busy) && at.Add(5*time.Minute).After(busy) {
			bytes = carried
		}
		w.reading(at, 298, bytes)
	}
	for _, last := range []string{"150m", "7d"} {
		i := w.linePage("S01 wan", apitypes.TimeRange{Last: last})
		if i.Out.Explained == nil || math.Abs(*i.Out.Explained-1) > 0.01 {
			t.Errorf("%s, step %d: %+v, %s", last, i.Step, i.Out, i.Note)
		}
	}
	if i := w.linePage("S01 wan", apitypes.TimeRange{Last: "150m"}); *i.CounterShare < 0.9999 {
		t.Errorf("the counters cover %v", *i.CounterShare)
	}
}

// TestCountersOfEachMinute: half a year of them is more than a quarter of a million, and the newest ones count too.
func TestCountersOfEachMinute(t *testing.T) {
	w := used(t)
	const all, busy = 259_200, 9_200 // 180 days
	_, err := w.db.Exec(t.Context(), "UPDATE interface_index SET valid = tstzrange($1, NULL) WHERE interface_id = $2", w.end.AddDate(-1, 0, 0), w.ports["S01 wan"])
	must(t, err)
	_, err = w.store.Republish(t.Context())
	must(t, err)
	from := w.end.Add(-all * time.Minute).Truncate(time.Hour) // a period of summaries begins with a whole hour
	// flo has traffic since then. Else the coverage of the day before makes the period begin at midnight, in the first hours of a month.
	w.sql("INSERT INTO interface_1h (time, router, interface, direction, category, dscp, collector, bytes, packets, flows, batch) SELECT %d, %d, 1, 1, 1, 0, 1, 1, 1, 1, 1", from.Unix(), w.router["S01"])
	w.sql("INSERT INTO interface_counter (time, router, interface, seconds, in_bytes, out_bytes, in_errors, source) SELECT %d + number * 60, %d, 2, 60, if(number >= %d, 60000000, 0), 0, 1, 'snmp' FROM numbers(%d)", from.Unix(), w.router["S01"], all-busy, all)
	i := w.linePage("S01 wan", apitypes.TimeRange{From: from, To: from.Add(all * time.Minute)})
	want := float64(busy) * 60e6 * 8 / (all * 60)
	if *i.Errors != all || math.Abs(*i.In.Measured-want) > want/1e6 || *i.CounterShare < 0.9999 || math.Abs(*i.CounterIn[len(i.CounterIn)-1]-8e6) > 1 || i.Drops != nil {
		t.Errorf("%d errors, measured %v and not %v, %v covered, last step %v", *i.Errors, *i.In.Measured, want, *i.CounterShare, *i.CounterIn[len(i.CounterIn)-1])
	}
}

// TestStepsOverAClockChange: a day of 25 hours moves each step after it, and the page says when each one begins, as an answer does.
func TestStepsOverAClockChange(t *testing.T) {
	w := used(t)
	w.since(301)
	zone, err := time.LoadLocation("America/New_York")
	must(t, err)
	questions := query.New(query.Options{Pool: w.flows, Settings: w.store, Clock: w.clock, Limits: func() query.Limits { return query.LimitsFrom(w.config) }, Zone: func() *time.Location { return zone }})
	pages := entity.Pages{Questions: questions, Settings: w.store, Capacity: w.s.capacity()}
	who, when, port := model.Viewer{Role: model.ReadOnly, Key: "reader"}, apitypes.TimeRange{Last: "300d"}, w.ports["S01 wan"]
	i, err := pages.Interface(t.Context(), who, apitypes.Interface{Id: port}, nil, model.Focus{Time: when})
	must(t, err)
	a, err := questions.Query(t.Context(), who, model.Query{View: "interface", Kind: "series", Measure: "bits_per_second", Step: 300, Time: when, Selection: []model.Term{{Field: "interface", Values: []string{text(port)}}}})
	must(t, err)
	if len(a.Starts) == 0 || !slices.EqualFunc(i.Starts, a.Starts, time.Time.Equal) || len(i.Starts) != len(i.FlowIn) {
		t.Errorf("%d starts of %d steps, the answer has %d", len(i.Starts), len(i.FlowIn), len(a.Starts))
	}
}

func TestARouterPage(t *testing.T) {
	w := used(t)
	r := made[apitypes.RouterPage](w.bench, w.reader, "POST", "/routers/"+text(w.router["S01"])+"/page", w.lately())
	if r.Router.Name != "S01-r01" || r.Router.Health.State != "reporting" || len(r.Interfaces) != 2 || len(r.Report.Domains) != 1 || len(r.Events) != 1 || r.Events[0].Kind != "restarted" || r.Interfaces[0].Router.Name != "S01-r01" {
		t.Errorf("%+v", r)
	}
	if r.MoreEvents || r.MoreInterfaces {
		t.Error("it says that there is more")
	}
	early := made[apitypes.RouterPage](w.bench, w.reader, "POST", "/routers/"+text(w.router["S01"])+"/page", apitypes.Focus{Time: apitypes.TimeRange{Last: "10m"}})
	if len(early.Events) != 0 {
		t.Errorf("an event from before the period: %+v", early.Events)
	}
	w.sql("INSERT INTO router_event (time, router, kind, detail) SELECT %d - number * 20, %d, 'silent', 'It went silent.' FROM numbers(150)", w.end.Unix()-60, w.router["S01"])
	if r = made[apitypes.RouterPage](w.bench, w.reader, "POST", "/routers/"+text(w.router["S01"])+"/page", w.lately()); len(r.Events) != 100 || !r.MoreEvents {
		t.Errorf("%d events, more %v", len(r.Events), r.MoreEvents)
	}
}

// TestCountersFollowTheInterface: the counters stand under the index of the router. One that meant another interface at that time
// is not of this one.
func TestCountersFollowTheInterface(t *testing.T) {
	w := used(t)
	cut := w.end.Add(-time.Hour).Truncate(5 * time.Minute)
	_, err := w.db.Exec(t.Context(), "UPDATE interface_index SET valid = tstzrange($1, NULL) WHERE interface_id = $2", cut, w.ports["S01 wan"])
	must(t, err)
	_, err = w.store.Republish(t.Context())
	must(t, err)
	for n, bytes := range []int{9_000_000, 600} { // before, and after
		w.sql("INSERT INTO interface_counter (time, router, interface, seconds, in_bytes, out_bytes, source) SELECT %d, %d, 2, 300, %d, 0, 'vakr'", cut.Unix()+int64(n-1)*300, w.router["S01"], bytes)
	}
	i := made[apitypes.InterfacePage](w.bench, w.reader, "POST", "/interfaces/"+text(w.ports["S01 wan"])+"/page", w.lately())
	if i.In.Measured == nil || *i.In.Measured != 16 || i.Errors != nil {
		t.Errorf("%+v, errors %v", i.In, i.Errors)
	}
}
