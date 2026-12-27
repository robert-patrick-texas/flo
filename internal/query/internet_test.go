package query

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// visit is one client at a published server of DC1, as the routers send it: contract/flows.md, number 10 and its answer.
func visit(s *model.Settings, client, public, server string, port, inner uint16, from time.Time, length time.Duration, bytes uint64, through bool) []model.Flow {
	a, z := from.UnixMilli(), from.Add(length).UnixMilli()
	far, near := hostOf(s, ip(client)), hostOf(s, ip(server))
	hop := func(router, in, out uint32, role model.Role, mark model.Mark, src, dst host, sport, dport uint16) model.Flow {
		return model.Flow{Record: model.Record{Router: router, Start: a, End: z, Exported: z + 1000, Received: z + 1100, Src: src.addr, Dst: dst.addr, SrcPort: sport, DstPort: dport, Protocol: 6, Bytes: bytes, Packets: 1 + bytes/1000, InIf: in, OutIf: out},
			SrcFacts: src.Facts, DstFacts: dst.Facts, InRole: role, Mark: mark, Category: web, Rule: 500, Initiator: model.BySource, Settings: 57}
	}
	shown := host{ip(public), model.Facts{Range: nat, Site: dc1, Scope: model.ScopeFirewallNAT, Class: model.ClassInternal}}
	out := []model.Flow{hop(edge, 1, 2, model.RoleOutside, model.Outside, far, shown, 40000, port)}
	if through {
		out = append(out, hop(inside, 2, 1, model.RoleFirewall, model.Counted, far, near, 40000, inner), hop(hub, 2, 3, model.RoleHosts, model.Counted, near, far, inner, 40000), hop(edge, 2, 1, model.RoleOutside, model.Outside, shown, far, port, 40000))
	}
	return out
}

func TestReached(t *testing.T) {
	p, s := database(t), settings()
	start := at(12, 0)
	const public, server = "198.51.100.8", "198.18.200.5"
	var flows []model.Flow
	add := func(client string, port, inner uint16, from time.Time, length time.Duration, bytes uint64, through bool) {
		flows = append(flows, visit(s, client, public, server, port, inner, from, length, bytes, through)...)
	}
	add("203.0.113.5", 443, 8443, start.Add(10*time.Minute), 30*time.Second, 1000, true)
	add("203.0.113.200", 443, 8443, start.Add(20*time.Minute), time.Minute, 500, true)
	add("203.0.113.201", 443, 8443, start.Add(25*time.Minute), time.Second, 60, false)     // the firewall stopped it
	add("203.0.113.5", 80, 8080, start.Add(30*time.Minute), time.Second, 7, true)          // another port
	add("203.0.113.9", 443, 8443, start.Add(-10*time.Minute), 20*time.Minute, 1<<40, true) // half of it is in the hour
	inner := talk{src: hostOf(s, ip("198.18.1.10")), dst: hostOf(s, ip(server)), sport: 50000, dport: 8443, proto: 6, app: web, bytes: 1 << 30, packets: 1 << 20, from: start.UnixMilli(), to: start.Add(time.Minute).UnixMilli()}
	flows = append(flows, inner.flows()...) // a client inside the enterprise is no part of it
	store(t, p, flows)
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	of := func(port, inner uint16) Published {
		return Published{Protocol: 6, Public: netip.AddrPortFrom(ip(public), port), Server: netip.AddrPortFrom(ip(server), inner)}
	}
	ended, udp := of(443, 8443), of(443, 8443)
	ended.To, udp.Protocol = start.Add(15*time.Minute), 17
	list := []Published{of(443, 8443), of(80, 8080), of(0, 0), ended, udp}
	got, info, err := q.Reached(t.Context(), reader, model.TimeRange{From: start, To: start.Add(time.Hour)}, list)
	if err != nil {
		t.Fatal(err)
	}
	const half = 1 << 40 // half of what the client sent, and half of the answer
	want := []Reached{
		{OutsideBytes: half + 2*1500 + 60, InsideBytes: half + 2*1500, OutsideClients: 4, InsideClients: 3, BothClients: 3},
		{OutsideBytes: 14, InsideBytes: 14, OutsideClients: 1, InsideClients: 1, BothClients: 1},
		{OutsideBytes: half + 2*1500 + 60 + 14, InsideBytes: half + 2*1500 + 14, OutsideClients: 4, InsideClients: 3, BothClients: 3},
		{OutsideBytes: half + 2*1000, InsideBytes: half + 2*1000, OutsideClients: 2, InsideClients: 2, BothClients: 2},
		{},
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("server %d: %+v, and not %+v", i, got[i], want[i])
		}
	}
	if info.Coverage.Status != apitypes.CoverageStatusComplete || info.Resolution != apitypes.InfoResolutionRecords || !info.From.Equal(start) {
		t.Errorf("the answer is about %+v", info)
	}
	if _, _, err := q.Reached(t.Context(), reader, model.TimeRange{Last: "1h"}, make([]Published, maxPublished+1)); err == nil || !strings.Contains(err.Error(), "too many") {
		t.Errorf("over the limit: %v", err)
	}
	for name, when := range map[string]model.TimeRange{"the whole day of today": {From: at(8, 0), To: at(23, 0)}, "since then": {From: at(8, 0)}} {
		if _, info, err := q.Reached(t.Context(), reader, when, list); err != nil || !info.To.Equal(at(15, 0)) || info.Coverage.Status != apitypes.CoverageStatusComplete {
			t.Errorf("%s: %+v %v", name, info, err)
		}
	}
	if got, info, err := q.Reached(t.Context(), reader, model.TimeRange{Last: "1h"}, nil); err != nil || len(got) != 0 || info.To.IsZero() {
		t.Errorf("without a server: %v %v %v", got, info, err)
	}
}

func TestAllRowsAndTerms(t *testing.T) {
	p, s := database(t), settings()
	list := talks(s, 300, 4*time.Hour, 7)
	store(t, p, counted(list))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	from, to := at(10, 0), at(15, 0)
	a, err := q.AllRows(t.Context(), reader, model.Query{View: apitypes.QueryViewCounted, GroupBy: []string{"src.site", "dst.site"}, Time: model.TimeRange{From: from, To: to}})
	if err != nil {
		t.Fatal(err)
	}
	want := map[[2]string]uint64{}
	for _, x := range list {
		want[[2]string{itoa(x.src.Site), itoa(x.dst.Site)}] += x.within(from.UnixMilli(), to.UnixMilli()).Bytes
	}
	for _, r := range a.Rows {
		k := [2]string{r.Key[0].Id, r.Key[1].Id}
		if got := number(r.In) + number(r.Out); got != want[k] {
			t.Errorf("%v: %d bytes, and not %d", k, got, want[k])
		}
		delete(want, k)
	}
	for k, n := range want {
		if n > 0 {
			t.Errorf("%v with %d bytes is missing", k, n)
		}
	}
	in := model.Query{View: apitypes.QueryViewCounted, GroupBy: []string{"src.site", "dst.site"}, Time: model.TimeRange{From: from, To: to}}
	if a, err := q.allRows(t.Context(), reader, in, 2); err == nil || !strings.Contains(err.Error(), "too many rows") {
		t.Errorf("a part of the rows came as all of them: %v, %v", a, err)
	}
	terms, err := q.Terms(t.Context(), reader, apitypes.Focus{Selection: []model.Term{is("site", "101")}, Search: "app:backup"})
	if err != nil || len(terms) != 2 || terms[1].Field != "app" {
		t.Errorf("the terms are %v, %v", terms, err)
	}
	if _, err := q.Terms(t.Context(), reader, apitypes.Focus{Search: "site:S77"}); err == nil {
		t.Error("a name that is not there is no mistake")
	}
	for _, x := range []model.Term{is("nonsense", "1"), is("class", "threat")} {
		if _, err := q.Terms(t.Context(), reader, apitypes.Focus{Selection: []model.Term{x}}); err == nil {
			t.Errorf("%s: nobody checked it", x.Field)
		}
	}
}

func TestMeasuredSites(t *testing.T) {
	p, s := database(t), settings()
	from, to := at(12, 5), at(13, 0)
	healthy(t, p, at(8, 0), at(15, 0), func(site uint32, d model.Direction, now time.Time) float64 {
		switch m := now.Sub(at(12, 0)).Minutes(); {
		case site == s02 && d == model.Out && m >= 20 && m < 31:
			return 0
		case site == s05 && m >= 45:
			return -1 // no row: the site is not there any more
		case site == s05 && d == model.In:
			return 0.5
		}
		return 1
	})
	got, err := querier(p, s).MeasuredSites(t.Context(), reader, from, to, []time.Time{at(12, 0)}, 900)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		site  uint32
		d     model.Direction
		share float64
		whole bool
		cells string
	}{{s01, model.Out, 1, true, "123"}, {s02, model.In, 1, true, "123"}, {s02, model.Out, 44.0 / 55, false, "3"}, {s05, model.Out, 40.0 / 55, false, "12"}, {s05, model.In, 20.0 / 55, false, "12"}} {
		m := got[SiteDirection{x.site, x.d}]
		cells := ""
		for c := range int64(4) {
			if m.Cells[c] {
				cells += itoa(c)
			}
		}
		if d := m.Share - x.share; d > 1e-6 || d < -1e-6 || m.Whole != x.whole || cells != x.cells {
			t.Errorf("site %d, %s: %+v, and not %+v", x.site, x.d, m, x)
		}
	}
	if _, there := got[SiteDirection{s99, model.Out}]; there {
		t.Error("a site without a router was measured")
	}
}
