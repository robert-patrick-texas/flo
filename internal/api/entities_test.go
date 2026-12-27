package api

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// used is a world in which three hosts of two sites use one server of DC1, and that server uses one of S02.
func used(t *testing.T) *world {
	w := newWorld(t)
	w.carry(flow{"198.18.1.5", "198.18.3.10", "S01 hosts", 443, 1_000_000}, flow{"198.18.1.6", "198.18.3.10", "S01 hosts", 443, 2000}, flow{"198.18.1.6", "198.18.3.10", "S01 hosts", 445, 500},
		flow{"198.18.2.7", "198.18.3.10", "S02 hosts", 443, 300}, flow{"198.18.3.10", "198.18.2.20", "DC1 hosts", 445, 4000}, flow{"198.18.1.5", "203.0.113.9", "S01 hosts", 443, 70})
	return w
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
		if s.Outage != "At least 3 hosts at 2 sites used it in this period." || *s.Clients != 3 || *s.UsedFrom != 2 || *s.Outside != 0 || *s.Bytes != 1_002_800 || s.Info.Coverage.Status != "incomplete" || *s.Unstarted != 0 {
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
	if *h.Out != 1_000_070 || *h.In != 0 || h.Hosts != 2 || len(h.Serves) != 0 || h.About.Site.Name != "S01" || h.FirstSeen.IsZero() || len(h.New) != 0 || !h.NewSince.IsZero() {
		t.Errorf("%+v", h)
	}
	h = made[apitypes.HostPage](w.bench, w.reader, "POST", "/hosts/198.18.3.10", w.lately())
	if got := names(h.Serves, use); got != "6/443 3 clients 1002300; 6/445 1 clients 500" || *h.Out != 4000 || *h.In != 1_002_800 || h.Hosts != 4 {
		t.Errorf("it serves %s, %v in, %v out, %d hosts", got, *h.In, *h.Out, h.Hosts)
	}
	// The selection of the page narrows it, and the host is in that selection too.
	f := w.lately()
	f.Selection = []model.Term{{Field: "host", Values: []string{"198.18.3.10"}}, {Field: "site", Values: []string{text(w.site["S02"])}}}
	h = made[apitypes.HostPage](w.bench, w.reader, "POST", "/hosts/198.18.3.10", f)
	if got := names(h.Serves, use); got != "6/443 1 clients 300" || h.Hosts != 2 { // the two of S02: one that it serves, and one that it uses
		t.Errorf("beside S02 it serves %s, %d hosts", got, h.Hosts)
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

// TestAnInterface: the counters hold 18 bytes more for each packet than the flows, and the page says that the flows explain all.
func TestAnInterface(t *testing.T) {
	w := used(t)
	path := "/interfaces/" + text(w.ports["S01 wan"]) + "/page"
	i := made[apitypes.InterfacePage](w.bench, w.reader, "POST", path, w.lately())
	if i.FromCounters || i.Out.Measured != nil || i.Out.Explained != nil || i.Errors != nil || len(i.CounterOut) != 0 || i.Out.P95 == nil || *i.Out.CircuitRate != 1_000_000 || i.Out.PortSpeed != nil || !strings.Contains(i.Note, "no counters") {
		t.Errorf("without counters: %+v", i)
	}
	const packets = 1001 + 3 + 1 + 1 // of what leaves S01
	const all = 1_000_000 + 2000 + 500 + 70 + packets*18
	step := w.end.Add(-time.Hour).Truncate(5 * time.Minute).Unix()
	for n := range int64(24) {
		at := step + (n-12)*300
		bytes := 0
		if n == 12 {
			bytes = all
		}
		w.sql("INSERT INTO interface_counter (time, router, interface, seconds, in_bytes, out_bytes, in_errors, out_errors, in_drops, source) SELECT %d, %d, 2, 300, 0, %d, 1, 0, 2, 'snmp'", at, w.router["S01"], bytes)
	}
	i = made[apitypes.InterfacePage](w.bench, w.reader, "POST", path, w.lately())
	if !i.FromCounters || i.Out.Explained == nil || math.Abs(*i.Out.Explained-1) > 1e-9 || i.Out.Measured == nil || i.Step != 300 || len(i.CounterOut) != len(i.FlowOut) || i.Drops == nil || *i.Drops < 40 || *i.Errors != *i.Drops/2 {
		t.Fatalf("with counters: %+v, %s", i, i.Note)
	}
	if *i.In.Measured != 0 || i.In.Explained != nil || !strings.Contains(i.Note, "explain 100% out") {
		t.Errorf("nothing came in: %+v, %s", i.In, i.Note)
	}
	// A selection of the page does not change what the interface carried.
	f := w.lately()
	f.Direction, f.Selection = "in", []model.Term{{Field: "app", Values: []string{"1"}}}
	if again := made[apitypes.InterfacePage](w.bench, w.reader, "POST", path, f); again.Out.Explained == nil || math.Abs(*again.Out.Explained-1) > 1e-9 {
		t.Errorf("with a selection: %+v", again.Out)
	}
}

func TestARouterPage(t *testing.T) {
	w := used(t)
	r := made[apitypes.RouterPage](w.bench, w.reader, "POST", "/routers/"+text(w.router["S01"])+"/page", w.lately())
	if r.Router.Name != "S01-r01" || r.Router.Health.State != "reporting" || len(r.Interfaces) != 2 || len(r.Report.Domains) != 1 || len(r.Events) != 1 || r.Events[0].Kind != "restarted" || r.Interfaces[0].Router.Name != "S01-r01" {
		t.Errorf("%+v", r)
	}
	early := made[apitypes.RouterPage](w.bench, w.reader, "POST", "/routers/"+text(w.router["S01"])+"/page", apitypes.Focus{Time: apitypes.TimeRange{Last: "10m"}})
	if len(early.Events) != 0 {
		t.Errorf("an event from before the period: %+v", early.Events)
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
