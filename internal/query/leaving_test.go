package query

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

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
		{3, true, "198.18.5.9", model.Counted, "It arrived from the firewall, and its source is outside the enterprise. The router metered it as it left, as the settings ask"},
		{1, true, "198.18.5.9", model.Kept, "It arrived through a tunnel. The router where it entered counts it. The router metered it as it left"},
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
