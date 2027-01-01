package query

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	s05Tunnel = 3051 // the WAN of S05 in the other tests
	s05LAN    = 3052
	s05Line   = 3053
)

// onLANs is the test network with a router at S05 that measures both directions on its LAN, and nothing on its tunnel and its line.
func onLANs() *model.Settings {
	s := settings()
	for i := range s.Interfaces {
		if x := &s.Interfaces[i]; x.ID == s05Tunnel {
			x.Role, x.Measured = model.RoleTunnel, model.MeasuredLeaving
		}
	}
	own := line(s05Line, r05, "Te0/0/2", model.RoleFirewall)
	own.Measured = model.MeasuredLeaving
	s.Interfaces = append(s.Interfaces, own)
	return s
}

// TestWhyARecordOfTheOtherEndCounts: the reason names the end of the router that decides, and says what a person can do.
func TestWhyARecordOfTheOtherEndCounts(t *testing.T) {
	ix := newIndex(onLANs())
	for _, x := range []struct {
		in      uint32
		leaving bool
		dst     string
		mark    model.Mark
		want    string
	}{
		{3, true, "198.18.5.9", model.Counted, "It arrived from the firewall, and its source is outside the enterprise. The router measured it as it left, as the settings ask"},
		{1, true, "198.18.5.9", model.Kept, "It arrived through a tunnel. The router where it entered counts it. The router measured it as it left"},
		{2, true, "198.18.5.9", model.Extra, "The record of its arrival decides"},
		{3, false, "198.18.5.9", model.Extra, "measured where it leaves the router. The record of that decides"},
		{3, true, "239.1.1.1", model.Extra, "It is multicast"},
		{3, true, "198.18.5.9", model.Extra, "count the stored flows of the interface again"},
		{2, false, "198.18.5.9", model.Extra, "count the stored flows of the interface again"},
	} {
		role := map[uint32]model.Role{1: model.RoleTunnel, 2: model.RoleHosts, 3: model.RoleFirewall}[x.in]
		f := model.Flow{Record: model.Record{Router: r05, InIf: x.in, Leaving: x.leaving, Dst: ip(x.dst), Bytes: 1000, Packets: 1, Exported: now.UnixMilli(), Received: now.UnixMilli()}, SrcFacts: model.Facts{Site: model.SiteOutside, Scope: model.ScopeInternet}, InRole: role, Mark: x.mark}
		if got := ix.whyMark(&f); !strings.Contains(got, x.want) {
			t.Errorf("%s, in by %d, leaving %t: %s", x.mark, x.in, x.leaving, got)
		}
	}
}

// TestARouterMeasuredOnItsLANs: the view of the router has the tunnel beside the line, each once, by application. A record of the arrival on the
// line, and one of a LAN to itself as it leaves, are in no view.
func TestARouterMeasuredOnItsLANs(t *testing.T) {
	p, s := database(t), onLANs()
	at := now.Add(-time.Hour).Truncate(time.Hour)
	flow := func(src, dst string, in, out uint32, role model.Role, leaving bool, mark model.Mark, bytes uint64) model.Flow {
		f := between(s, src, dst, at, bytes)
		f.to = f.from + 1000
		x := f.flows()[0]
		x.Router, x.InIf, x.OutIf, x.InRole, x.Leaving, x.Mark = r05, in, out, role, leaving, mark
		return x
	}
	store(t, p, []model.Flow{
		flow("203.0.113.200", "198.18.5.9", 3, 2, model.RoleFirewall, true, model.Counted, 10_000),
		flow("203.0.113.200", "198.18.5.9", 3, 2, model.RoleFirewall, false, model.Extra, 10_000),
		flow("198.18.200.5", "198.18.5.9", 1, 2, model.RoleTunnel, true, model.Kept, 200_000),
		flow("198.18.5.9", "198.18.200.5", 2, 1, model.RoleHosts, false, model.Counted, 3_000),
		flow("198.18.5.9", "203.0.113.200", 2, 3, model.RoleHosts, false, model.Counted, 700),
		flow("198.18.5.9", "198.18.5.10", 2, 2, model.RoleHosts, true, model.Extra, 50),
	})
	healthy(t, p, at.Add(-time.Hour), now, nil)
	q := querier(p, s)
	for what, x := range map[string]struct {
		term    model.Term
		in, out float64
	}{
		"the router":     {is("router", "305"), 210_000, 3_700},
		"the line":       {is("interface", fmt.Sprint(s05Line)), 10_000, 700},
		"the tunnel":     {is("interface", fmt.Sprint(s05Tunnel)), 200_000, 3_000},
		"the LAN itself": {is("interface", fmt.Sprint(s05LAN)), 3_700, 210_000},
	} {
		a := ask(t, q, model.Query{View: "interface", Kind: "ranking", GroupBy: []string{"app"}, Selection: []model.Term{x.term}, Time: model.TimeRange{From: at.Add(-time.Minute), To: at.Add(10 * time.Minute)}})
		in, out := 0.0, 0.0
		for _, r := range a.Rows {
			if r.In != nil {
				in += *r.In
			}
			if r.Out != nil {
				out += *r.Out
			}
		}
		if in != x.in || out != x.out || len(a.Rows) == 0 {
			t.Errorf("%s: %v in and %v out, want %v and %v", what, in, out, x.in, x.out)
		}
	}
	e, err := q.ExplainInterface(t.Context(), operator, s05Line, at)
	if err != nil || !strings.Contains(e.Counts, "It is measured where the traffic leaves the router") {
		t.Errorf("%+v, %v", e, err)
	}
	// With a line that is measured as traffic arrives, the outer packets of the tunnel are there.
	s = onLANs()
	s.Interfaces[len(s.Interfaces)-1].Measured = ""
	qu := &question{ix: newIndex(s), chosen: &chosen{interfaces: map[uint32]bool{s05Tunnel: true, s05LAN: true, s05Line: true}}}
	qu.lines(map[uint32]bool{r05: true})
	if got := slices.Collect(maps.Keys(qu.chosen.interfaces)); !slices.Equal(got, []uint32{s05Line}) {
		t.Errorf("the router stands for %v", got)
	}
}

// muteLAN says what the collector learned of the router of S05: from a time on, nothing leaves by its LAN.
func muteLAN(t *testing.T, p *chpool.Pool, router uint32, since time.Time) {
	t.Helper()
	load(t, p, "router_state", "router UInt32, domain UInt32, collector UInt16, time UInt32, state String", []string{
		row(router, 0, 1, now.Unix(), fmt.Sprintf(`{"not_leaving":[%d],"not_leaving_since":%d,"last":%q}`, s05LAN, since.Unix(), now.UTC().Format(time.RFC3339))),
		row(router, 7, 1, now.Unix(), fmt.Sprintf(`{"not_leaving":[%d],"not_leaving_since":1,"last":%q}`, s05Tunnel, now.Add(-6*time.Hour).UTC().Format(time.RFC3339)))}) // a source that it left
}

// onlyArrivals gives three hours in which the router of S05 made no record of leaving traffic from minute 20 to 40, and from 80 to 100 not all.
func onlyArrivals(t *testing.T, p *chpool.Pool, from time.Time) {
	t.Helper()
	var ran, cov, health []string
	gap := during(from.Add(20*time.Minute), from.Add(40*time.Minute))    // it made no record of leaving traffic at all
	other := during(from.Add(80*time.Minute), from.Add(100*time.Minute)) // and here it made some
	for m := from; m.Before(from.Add(3 * time.Hour)); m = m.Add(time.Minute) {
		share, extra := 1.0, 50
		if gap(m) || other(m) {
			share = 0
		}
		if gap(m) {
			extra = 0
		}
		ran = append(ran, row(m.Unix(), 1))
		for _, site := range []uint32{s05, s01} {
			for _, d := range []model.Direction{model.In, model.Out} {
				x := 1.0
				if site == s05 {
					x = share
				}
				cov = append(cov, row(m.Unix(), site, uint8(d), 1, 1, 1, x))
			}
		}
		health = append(health, row(m.Unix(), r05, s05, 1, true, 100, extra, share == 0, 1), row(m.Unix(), r01, s01, 1, true, 100, 0, false, 1), row(m.Unix(), hub, dc1, 1, true, 100, 0, false, 1), row(m.Unix(), inside, dc1, 1, true, 100, 0, false, 1))
	}
	load(t, p, "collector_1m", "time UInt32, collector UInt16", ran)
	load(t, p, "coverage_1m", "time UInt32, site UInt32, direction UInt8, collector UInt16, expected UInt16, reporting UInt16, share Float32", cov)
	load(t, p, "router_1m", "time UInt32, router UInt32, site UInt32, collector UInt16, reporting Bool, records UInt64, extra UInt64, unmetered Bool, sampling UInt32", health)
}

// TestTheNotesOfARouterOnItsLANs: an answer about a site says what it lacks of the Internet. A LAN without a monitor for what leaves has a note and
// leaves the coverage, and a router that measured nothing of it takes the coverage, for the minutes in which that was so.
func TestTheNotesOfARouterOnItsLANs(t *testing.T) {
	p, s := database(t), onLANs()
	from := now.Add(-3 * time.Hour).Truncate(time.Hour)
	const muted = "s05-wan-r01 reports nothing that leaves by Te0/0/1. What the Internet sends there is in no total, and nobody knows how much it is."
	onlyArrivals(t, p, from)
	muteLAN(t, p, r05, from.Add(110*time.Minute))
	q := querier(p, s)
	about := func(site uint32, direction string, begin, end time.Duration) *model.Answer {
		return ask(t, q, model.Query{View: "counted", Kind: "total", Direction: apitypes.QueryDirection(direction), Selection: []model.Term{is("site", fmt.Sprint(site))}, Time: model.TimeRange{From: from.Add(begin), To: from.Add(end)}})
	}
	at := func(x time.Duration) string { return from.Add(x).Format("January 2, 15:04") }
	const m = time.Minute
	for name, x := range map[string]struct {
		a       *model.Answer
		status  apitypes.CoverageStatus
		has, no []string
	}{
		"nothing measured":           {about(s05, "", 0, 60*m), "incomplete", []string{"What S05 got from the Internet by s05-wan-r01 from " + at(20*m) + " to " + from.Add(40*m).Format("15:04") + " is missing. The router reports nothing that leaves by its LANs."}, []string{muted}},
		"measured in part":           {about(s05, "", 60*m, 105*m), "incomplete", []string{"from " + at(80*m) + " to " + from.Add(100*m).Format("15:04") + " can be missing. The router does not measure all that comes in there."}, []string{muted}},
		"one LAN without a monitor":  {about(s05, "", 120*m, 170*m), "complete", []string{muted}, []string{"got from the Internet"}},
		"what the site sends":        {about(s05, "out", 120*m, 170*m), "complete", nil, []string{muted}},
		"another site":               {about(s01, "", 0, 170*m), "incomplete", nil, []string{muted, "got from the Internet"}},
		"the gap, and only its ends": {about(s05, "in", 25*m, 30*m), "none", []string{"from " + at(25*m) + " to " + from.Add(30*m).Format("15:04") + " is missing."}, nil},
	} {
		c := x.a.Info.Coverage
		if name != "another site" && c.Status != x.status { // the other sites sent to it, and S05 did not say what
			t.Errorf("%s: %s, want %s: %q", name, c.Status, x.status, c.Notes)
		}
		for _, words := range x.has {
			if !strings.Contains(strings.Join(c.Notes, "\n"), words) {
				t.Errorf("%s: %q, want %q", name, c.Notes, words)
			}
		}
		for _, words := range x.no {
			if strings.Contains(strings.Join(c.Notes, "\n"), words) {
				t.Errorf("%s: %q, and not %q", name, c.Notes, words)
			}
		}
	}
}
