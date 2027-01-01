package query

import (
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const dc2, inside2, edge2, nat2 = 202, 322, 323, 1013

// gateways is the network with a second data center that leads to the Internet, and a line of its own at S05.
func gateways() *model.Settings {
	s := settings()
	s.Sites = append(s.Sites, model.Site{ID: dc2, Code: "DC2", Name: "Example DC2", Region: west, Kind: model.Gateway})
	s.Routers = append(s.Routers, model.Router{ID: inside2, Name: "dc2-inside-r01", Site: dc2}, model.Router{ID: edge2, Name: "dc2-inet-r01", Site: dc2})
	s.Interfaces = append(s.Interfaces, line(3053, r05, "Te0/0/2", model.RoleFirewall), line(3221, inside2, "Te0/0/0", model.RoleRouter), line(3222, inside2, "Te0/0/1", model.RoleFirewall),
		line(3231, edge2, "Te0/0/0", model.RoleOutside), line(3232, edge2, "Te0/0/1", model.RoleOutside))
	s.Ranges = append(s.Ranges, model.Range{Number: nat2, Prefix: prefix("198.51.100.16/28"), Parent: model.RangeUnassigned, Since: begin.AddDate(-1, 0, 0), Site: dc2, Scope: model.ScopeFirewallNAT, Class: model.ClassInternal})
	return s
}

// send is one transfer of a minute or less, with the records that a test gives it.
func send(s *model.Settings, src, dst string, at time.Time, bytes uint64) talk {
	return talk{src: hostOf(s, ip(src)), dst: hostOf(s, ip(dst)), sport: 50001, dport: 443, proto: 6, app: web, bytes: bytes, packets: bytes / 100, from: at.UnixMilli(), to: at.UnixMilli() + 20_000, started: model.BySource}
}

// seen is the record of one router.
func (t talk) seen(router, in, out uint32, role model.Role, mark model.Mark) model.Flow {
	return model.Flow{Record: model.Record{Router: router, Start: t.from, End: t.to, Exported: t.to + 1000, Received: t.to + 1100, Src: t.src.addr, Dst: t.dst.addr, SrcPort: t.sport, DstPort: t.dport, Protocol: t.proto,
		Bytes: t.bytes, Packets: t.packets, InIf: in, OutIf: out}, SrcFacts: t.src.Facts, DstFacts: t.dst.Facts, InRole: role, Mark: mark, Category: t.app, Rule: 500, Initiator: t.started, Settings: 57}
}

// The places of a way: where it enters, the router at a firewall, and the router outside it with the address that the firewall gave.
func (t talk) enters(router uint32) model.Flow {
	return t.seen(router, 2, 1, model.RoleHosts, model.Counted)
}

func (t talk) leaves(router uint32) model.Flow {
	return t.seen(router, 1, 2, model.RoleRouter, model.Kept)
}

func (t talk) comesIn(router uint32) model.Flow {
	return t.seen(router, 2, 1, model.RoleFirewall, model.Counted)
}

func (t talk) outside(s *model.Settings, router uint32, as string) model.Flow {
	if t.src.Site == model.SiteOutside {
		t.dst = hostOf(s, ip(as))
	} else {
		t.src = hostOf(s, ip(as))
	}
	return t.seen(router, 1, 2, model.RoleOutside, model.Outside)
}

// parts of a transfer: so many bytes of it.
func (t talk) part(bytes uint64) talk { t.bytes, t.packets = bytes, bytes/100; return t }

func byGateway(sel ...model.Term) model.Query {
	return model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"gateway"}, Selection: sel, Limit: 500, Time: model.TimeRange{From: at(12, 0), To: at(13, 0)}}
}

// texts writes each row with its key, in and out.
func texts(a *model.Answer) (out []string) {
	for _, r := range a.Rows {
		var names []string
		for _, k := range r.Key {
			names = append(names, k.Name)
		}
		v := both(r)
		out = append(out, fmt.Sprintf("%s: in %d, out %d", strings.Join(names, " "), v[0], v[1]))
	}
	slices.Sort(out)
	return out
}

const there = "203.0.113.200" // an address outside

// everyWay has the records of each way to it that contract/query.md tells apart.
func everyWay(s *model.Settings) []model.Flow {
	m := func(minute int) time.Time { return at(12, minute) }
	list := []model.Flow{}
	add := func(f ...model.Flow) { list = append(list, f...) }

	one := send(s, "198.18.1.10", there, m(1), 1000) // S01 out by DC1, and the answer in by DC2
	add(one.enters(r01), one.seen(hub, 1, 3, model.RoleWAN, model.Kept), one.leaves(inside), one.outside(s, edge, "198.51.100.1"))
	back := send(s, there, "198.18.1.10", m(1), 7000)
	add(back.comesIn(inside2), back.outside(s, edge2, "198.51.100.17"), back.seen(r01, 1, 2, model.RoleWAN, model.Kept))

	two := send(s, "198.18.2.10", there, m(2), 5000) // S02: the packets of one conversation take both
	add(two.enters(r02), two.part(3000).leaves(inside), two.part(2000).leaves(inside2), two.part(3000).outside(s, edge, "198.51.100.2"))

	five := send(s, "198.18.5.10", there, m(3), 400) // S05 by its own line: one record says it all
	add(five.seen(r05, 2, 3, model.RoleHosts, model.Counted), send(s, there, "198.18.5.10", m(3), 900).seen(r05, 3, 2, model.RoleFirewall, model.Counted))

	server := send(s, "198.18.200.5", there, m(4), 60) // DC1 sends by its firewall, which turns it back, and then by that of DC2
	first, second := server.leaves(inside), server.leaves(inside2)
	second.Start, second.End = second.Start+2, second.End+2
	add(server.seen(hub, 2, 3, model.RoleHosts, model.Counted), first, server.seen(inside, 2, 1, model.RoleFirewall, model.Kept), second)

	mute := send(s, "198.18.2.11", there, m(5), 30) // no router at a firewall saw it, or its record says nothing of the way out
	silent := mute.leaves(inside)
	silent.OutIf = 0
	add(mute.enters(r02), silent)
	add(send(s, "198.18.1.10", "198.18.2.10", m(6), 99).enters(r01)) // it stays inside
	extra := one.leaves(inside)                                      // measured twice: in no total, and no gateway of its own
	extra.Mark, extra.OutIf = model.Extra, 2
	add(extra)
	return list
}

// TestGateways: the amounts are worked out by hand.
func TestGateways(t *testing.T) {
	p, s := database(t), gateways()
	store(t, p, everyWay(s))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)

	for name, c := range map[string]struct {
		in   model.Query
		want string
	}{
		"to one address":          {byGateway(is("far.host", there)), "DC1: in 0, out 4060|DC2: in 7000, out 2000|Not seen: in 0, out 30|S05: in 900, out 400"},
		"of all traffic":          {byGateway(), "DC1: in 0, out 4060|DC2: in 7000, out 2000|Not seen: in 0, out 129|S05: in 900, out 400"},
		"of one site":             {byGateway(is("site", "102"), is("far.scope", "internet")), "DC1: in 0, out 3000|DC2: in 0, out 2000|Not seen: in 0, out 30"},
		"seen from the outside":   {byGateway(is("near.host", there)), "DC1: in 4060, out 0|DC2: in 2000, out 7000|Not seen: in 30, out 0|S05: in 400, out 900"},
		"one that nobody reached": {byGateway(is("far.host", "203.0.113.99")), ""},
	} {
		t.Run(name, func(t *testing.T) {
			a := ask(t, q, c.in)
			if got := strings.Join(texts(a), "|"); got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
			alike(t, q, c.in, a)
		})
	}
	t.Run("the sites of each", func(t *testing.T) {
		in := byGateway(is("far.host", there))
		in.Kind, in.GroupBy = "cross", []string{"near.site", "gateway"}
		want := "DC1 DC1: in 0, out 60|S01 DC1: in 0, out 1000|S01 DC2: in 7000, out 0|S02 DC1: in 0, out 3000|S02 DC2: in 0, out 2000|S02 Not seen: in 0, out 30|S05 S05: in 900, out 400"
		if got := strings.Join(texts(ask(t, q, in)), "|"); got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	})
	t.Run("as the outside sees them", func(t *testing.T) {
		seen := map[string]string{}
		for _, r := range ask(t, q, byGateway(is("far.host", there), is("near.site", "101", "102", "105", "201"))).Rows {
			seen[r.Key[0].Name] = strings.Join(r.Key[0].SeenAs, " ")
		}
		if want := map[string]string{"DC1": "198.51.100.2 198.51.100.1", "DC2": "198.51.100.17", "S05": "", "Not seen": ""}; !maps.Equal(seen, want) {
			t.Errorf("%q, want %q", seen, want)
		}
	})
	t.Run("the hosts that use each", func(t *testing.T) { // seen from the outside address, they are the far end
		in := byGateway(is("near.host", there))
		in.Measure = "hosts"
		if got, want := strings.Join(texts(ask(t, q, in)), "|"), "DC1: in 3, out 0|DC2: in 1, out 1|Not seen: in 1, out 0|S05: in 1, out 1"; got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	})
}

// alike asks the same without the gateway: the rows add up to it, to the byte, and so does the total.
func alike(t *testing.T, q *Querier, in model.Query, a *model.Answer) {
	t.Helper()
	in.GroupBy, in.Kind = nil, "total"
	want := both(ask(t, q, in).Total)
	var sum [2]uint64
	for _, r := range a.Rows {
		v := both(r)
		sum[0], sum[1] = sum[0]+v[0], sum[1]+v[1]
	}
	if both(a.Total) != want || sum != want {
		t.Errorf("the rows add up to %v with the total %v, and without the gateway it is %v", sum, both(a.Total), want)
	}
}

// TestAnotherNameForTheApplication: the router where traffic entered decides what it is. The one at the firewall has another category for it, and
// the way out is known all the same.
func TestAnotherNameForTheApplication(t *testing.T) {
	p, s := database(t), gateways()
	x := send(s, "198.18.1.10", "203.0.113.200", at(12, 1), 1000)
	other := x.leaves(inside)
	other.Category, other.App, other.Tags = backup, "named by the router", []uint32{101}
	store(t, p, []model.Flow{x.enters(r01), other})
	q := querier(p, s)
	for app, want := range map[string]string{"101": "DC1: in 0, out 1000", "102": ""} {
		if got := strings.Join(texts(ask(t, q, byGateway(is("app", app)))), "|"); got != want {
			t.Errorf("application %s: %q, want %q", app, got, want)
		}
	}
}

// TestGatewaysAddUp: random transfers of up to an hour, over the ends of each period and each step.
func TestGatewaysAddUp(t *testing.T) {
	p, s := database(t), gateways()
	list := talks(s, 500, 5*time.Hour, 77)
	store(t, p, counted(list))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	for name, in := range map[string]model.Query{
		"a ranking":           {Kind: "ranking", GroupBy: []string{"gateway"}},
		"by site":             {Kind: "ranking", GroupBy: []string{"near.site", "gateway"}},
		"packets":             {Kind: "ranking", GroupBy: []string{"gateway"}, Measure: "packets"},
		"flows":               {Kind: "ranking", GroupBy: []string{"gateway"}, Measure: "flows"},
		"out alone":           {Kind: "ranking", GroupBy: []string{"gateway"}, Direction: "out"},
		"of an application":   {Kind: "ranking", GroupBy: []string{"gateway"}, Selection: []model.Term{is("app", "101")}},
		"not of a site":       {Kind: "ranking", GroupBy: []string{"gateway"}, Selection: []model.Term{isNot("site", "101")}},
		"at an hour":          {Kind: "ranking", GroupBy: []string{"gateway"}, Selection: []model.Term{is("hour", "13")}},
		"a matrix":            {Kind: "cross", GroupBy: []string{"near.site", "gateway"}},
		"with an outside end": {Kind: "ranking", GroupBy: []string{"gateway"}, Selection: []model.Term{is("far.provider", "1301")}},
	} {
		t.Run(name, func(t *testing.T) {
			in.View, in.Limit, in.Time = "counted", 100, model.TimeRange{From: at(11, 7), To: at(14, 13)}
			a := ask(t, q, in)
			if rows := texts(a); len(rows) < 1 || name == "a ranking" && len(rows) != 2 {
				t.Errorf("rows %q", rows)
			}
			alike(t, q, in, a)
		})
	}
	t.Run("over time", func(t *testing.T) {
		in := model.Query{View: "counted", Kind: "series", GroupBy: []string{"gateway"}, Limit: 100, Step: 900, Time: model.TimeRange{From: at(11, 0), To: at(14, 0)}}
		a := ask(t, q, in)
		in.GroupBy = nil
		all := ask(t, q, in)
		for i := range all.Total.PointsOut {
			var out, in float64
			for _, r := range a.Rows {
				out, in = out+model.OrZero(r.PointsOut[i]), in+model.OrZero(r.PointsIn[i])
			}
			if out != model.OrZero(all.Total.PointsOut[i]) || in != model.OrZero(all.Total.PointsIn[i]) {
				t.Errorf("point %d: %.0f and %.0f, want %.0f and %.0f", i, in, out, model.OrZero(all.Total.PointsIn[i]), model.OrZero(all.Total.PointsOut[i]))
			}
		}
	})
}

// severalGateways plays a made-up network with two gateways, sites behind their firewalls, and lines of their own.
func severalGateways(t *testing.T) (*flogen.Run, *model.Truth, []model.Flow) {
	t.Helper()
	from := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	byLine := func(site string, bytes uint64) flogen.Spec {
		return flogen.Spec{From: site + " users 3", To: "internet 2", Start: 5, Length: 100, Bytes: bytes, Packets: 1000, ReplyBytes: 3 * bytes, ReplyPackets: 1000, Via: []string{"line"}, ReplyVia: []string{"line"}, Family: 4}
	}
	usual := func(site string) flogen.Spec {
		x := byLine(site, 600_000)
		x.Via, x.ReplyVia = nil, nil
		return x
	}
	run := &flogen.Run{Scenario: &flogen.Scenario{Name: "gateways", Seed: 11, From: from, Minutes: 6, Flows: []flogen.Spec{byLine("S05", 400_000), byLine("S06", 500_000), usual("VPN1"), usual("VPN2")},
		Network: flogen.Plan{Centers: 3, Gateways: 2, SiteList: []int{1, 2, 3, 4, 5, 6}, LANs: []int{6}, Behind: true}, Traffic: flogen.Traffic{RecordsPerSecond: 60, IPv6: 0.25}}}
	if err := run.Prepare(); err != nil {
		t.Fatal(err)
	}
	var flows []model.Flow
	run.OnFlow = func(f *model.Flow) error { flows = append(flows, *f); return nil }
	truth, err := run.Play(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return run, truth, flows
}

// TestGatewaysAgainstTheTruth: a made-up network with two gateways, sites behind their firewalls, and lines of their own, one of them with a router
// that measures on its LANs only (D-66). The scenario says by which gateway each site goes, and the truth file how much it sent and got.
func TestGatewaysAgainstTheTruth(t *testing.T) {
	p := database(t)
	run, truth, flows := severalGateways(t)
	from := truth.From
	store(t, p, flows)
	q := querier(p, run.Network.Settings)
	when := model.TimeRange{From: from.Add(-time.Hour), To: from.Add(time.Hour)}
	a := ask(t, q, model.Query{View: "counted", Kind: "cross", GroupBy: []string{"near.site", "gateway"}, Selection: []model.Term{is("far.scope", "internet")}, Limit: 100, Time: when})
	got := map[string]map[string][2]uint64{}
	for _, r := range a.Rows {
		site := r.Key[0].Name
		if got[site] == nil {
			got[site] = map[string][2]uint64{}
		}
		got[site][r.Key[1].Name] = both(r)
	}
	want := func(site string) [2]uint64 {
		return [2]uint64{truth.SitePairs["outside>"+site].Bytes, truth.SitePairs[site+">outside"].Bytes}
	}
	for site, home := range map[string]string{"S01": "DC2", "S02": "DC1", "S03": "DC2", "S04": "DC1", "DC1": "DC1", "DC2": "DC2", "VPN1": "DC1", "VPN2": "DC2"} {
		if one := map[string][2]uint64{home: want(site)}; !maps.Equal(got[site], one) || want(site)[1] == 0 {
			t.Errorf("%s: %v, want %v", site, got[site], one)
		}
	}
	for site, home := range map[string]string{"S05": "DC2", "S06": "DC1"} {
		line, center := got[site][site], got[site][home]
		if sum := [2]uint64{line[0] + center[0], line[1] + center[1]}; sum != want(site) || len(got[site]) != 2 || line[1] < 400_000 || line[0] < 1_200_000 || center[1] == 0 {
			t.Errorf("%s: %v, want %v in all", site, got[site], want(site))
		}
		for d, way := range pathOf(t, q, run, site, when) { // Path divides the same traffic by the same gateways
			for _, g := range way.Gateways {
				if uint64(g.Bytes) != got[site][g.Gateway.Name][d] || len(g.Hops) == 0 || g.Gateway.Name == site && slices.ContainsFunc(g.Hops, func(h apitypes.Hop) bool { return h.Site.Name != site }) {
					t.Errorf("%s by %s, direction %d: a path of %.0f bytes, want %d\n%q", site, g.Gateway.Name, d, g.Bytes, got[site][g.Gateway.Name][d], hops(apitypes.PathWay{Hops: g.Hops}))
				}
			}
			if len(way.Gateways) != 2 {
				t.Errorf("%s, direction %d: %d ways", site, d, len(way.Gateways))
			}
		}
	}
	for _, r := range ask(t, q, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"gateway"}, Selection: []model.Term{is("far.scope", "internet")}, Limit: 100, Time: when}).Rows {
		id, seen := r.Key[0].Name, r.Key[0].SeenAs
		if strings.HasPrefix(id, "DC") != (len(seen) > 0) || len(seen) > maxSeenAs || slices.ContainsFunc(seen, func(x string) bool { return netip.MustParseAddr(x).IsPrivate() }) {
			t.Errorf("the outside sees %s as %q", id, seen)
		}
	}
}

// TestASilentGateway: what left by a gateway that was silent is in "Not seen", and the answer says why.
func TestASilentGateway(t *testing.T) {
	p, s := database(t), gateways()
	x := send(s, "198.18.1.10", "203.0.113.200", at(12, 1), 1000)
	store(t, p, []model.Flow{x.enters(r01)})
	quiet := during(at(12, 0), at(12, 30))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	var health []string
	for m := at(12, 0); m.Before(at(13, 0)); m = m.Add(time.Minute) {
		health = append(health, row(m.Unix(), inside2, dc2, 1, !quiet(m), 100, 1))
	}
	load(t, p, "router_1m", "time UInt32, router UInt32, site UInt32, collector UInt16, reporting Bool, records UInt64, sampling UInt32", health)
	a := ask(t, querier(p, s), byGateway(is("far.scope", "internet")))
	if got := strings.Join(texts(a), "|"); got != "Not seen: in 0, out 1000" || !hasNote(a, "A gateway can be missing: dc2-inside-r01 sent nothing") || a.Info.Coverage.Status != apitypes.CoverageStatusIncomplete {
		t.Errorf("%s with %+v", got, a.Info.Coverage)
	}
}

// TestGatewaysForAReader: a range on the watch list shows in no way to a read-only account.
func TestGatewaysForAReader(t *testing.T) {
	p, s := database(t), gateways()
	x := send(s, "198.18.1.10", "203.0.113.200", at(12, 1), 1000)
	store(t, p, []model.Flow{x.enters(r01), x.leaves(inside)})
	q := querier(p, s)
	a, err := q.Query(t.Context(), reader, byGateway(is("far.host", "203.0.113.200")))
	if err != nil || strings.Join(texts(a), "|") != "DC1: in 0, out 1000" {
		t.Errorf("%v %v", a, err)
	}
	for what, in := range map[string]model.Query{"beside an application": {View: "counted", Kind: "ranking", GroupBy: []string{"gateway", "app"}}, "of an interface": {View: "interface", Kind: "ranking", GroupBy: []string{"gateway"}, Selection: []model.Term{is("router", "301")}}} {
		in.Time = byGateway().Time
		if _, err := q.Query(t.Context(), reader, in); err == nil {
			t.Errorf("%s: it was answered", what)
		}
	}
}

// TestAGatewayThatChanges: one conversation goes by DC1 for half an hour and then by DC2. The points of a series say when.
func TestAGatewayThatChanges(t *testing.T) {
	p, s := database(t), gateways()
	var list []model.Flow
	for m := range 60 {
		x := send(s, "198.18.1.10", there, at(12, m), 1000)
		by := uint32(inside)
		if m >= 30 {
			by = inside2
		}
		list = append(list, x.enters(r01), x.leaves(by))
	}
	store(t, p, list)
	healthy(t, p, at(8, 0), at(15, 0), nil)
	in := byGateway(is("far.host", there))
	in.Kind, in.GroupBy, in.Step = "series", []string{"near.site", "gateway"}, 600
	got := map[string][]float64{}
	for _, r := range ask(t, querier(p, s), in).Rows {
		for _, v := range r.PointsOut {
			got[r.Key[1].Name] = append(got[r.Key[1].Name], model.OrZero(v))
		}
	}
	if len(got) != 2 || !slices.Equal(got["DC1"], []float64{10_000, 10_000, 10_000, 0, 0, 0}) || !slices.Equal(got["DC2"], []float64{0, 0, 0, 10_000, 10_000, 10_000}) {
		t.Errorf("%v", got)
	}
}
