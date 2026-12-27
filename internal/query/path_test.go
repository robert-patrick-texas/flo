package query

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// linked is the test network with an address of its own for each interface: 198.18.24x.y. The router of S05 has none.
func linked() *model.Settings {
	s := settings()
	for i := range s.Interfaces {
		x := &s.Interfaces[i]
		x.Addresses = []netip.Addr{addressOf(x.ID)}
		if x.Router == r05 {
			x.Addresses = nil
		}
	}
	return s
}

func addressOf(line uint32) netip.Addr {
	return netip.AddrFrom4([4]byte{198, 18, byte(210 + line/10%100), byte(line % 10)})
}

// nextHops gives each record of a transfer the address of the interface where the next router got it.
func nextHops(flows []model.Flow) []model.Flow {
	for i := range flows[:len(flows)-1] {
		if next := &flows[i+1]; flows[i].Mark != model.Outside && next.Mark != model.Outside {
			flows[i].NextHop = addressOf(next.Router*10 + next.InIf)
		}
	}
	return flows
}

func trace(t *testing.T, q *Querier, in apitypes.PathQuery) *apitypes.PathAnswer {
	t.Helper()
	a, err := q.Path(t.Context(), reader, in)
	if err != nil {
		t.Fatalf("%+v: %v", in, err)
	}
	return a
}

// hops writes a way as names and bytes, with "?" at each guess, and "+" before one that stands beside the one before.
func hops(w apitypes.PathWay) (out []string) {
	for _, h := range w.Hops {
		guess := map[bool]string{false: "?"}[h.Sure]
		out = append(out, fmt.Sprintf("%s%s%s %s>%s %.0f", map[bool]string{true: "+"}[h.Beside], h.Router.Name, guess, h.InInterface.Name, h.OutInterface.Name, h.Bytes))
	}
	return out
}

func names(list []apitypes.Ref) string {
	var out []string
	for _, r := range list {
		out = append(out, r.Name)
	}
	return strings.Join(out, " ")
}

// TestPath holds the bytes at each hop against the records that the routers sent, for some hours of transfers. What a router metered on
// leaving is there too, and in no hop.
func TestPath(t *testing.T) {
	p, s := database(t), linked()
	list := talks(s, 700, 5*time.Hour, 21)
	var flows []model.Flow
	for _, x := range list {
		flows = append(flows, nextHops(x.flows())...)
	}
	double := slices.Clone(flows)
	for i := range double {
		double[i].Mark = model.Extra
	}
	store(t, p, slices.Concat(flows, double))
	healthy(t, p, now.Add(-7*time.Hour).Truncate(time.Hour), now, nil)
	q := querier(p, s)
	when := lastHours(3)
	for _, c := range []struct {
		near, far string
		fits      func(src, dst host) bool
		out, in   string
	}{
		{"site/101", "site/201", func(a, b host) bool { return a.Site == s01 && b.Site == dc1 }, "s01-wan-r01 dc1-hub-r01", "dc1-hub-r01 s01-wan-r01"},
		{"site/101", "site/102", func(a, b host) bool { return a.Site == s01 && b.Site == s02 }, "s01-wan-r01 s02-wan-r01", "s02-wan-r01 s01-wan-r01"},
		{"site/102", "site/1", func(a, b host) bool { return a.Site == s02 && b.Site == model.SiteOutside }, "s02-wan-r01 dc1-hub-r01 dc1-inside-r01", "dc1-inside-r01 dc1-hub-r01 s02-wan-r01"},
		{"198.18.1.10", "198.18.200.5", func(a, b host) bool { return a.addr == ip("198.18.1.10") && b.addr == ip("198.18.200.5") }, "s01-wan-r01 dc1-hub-r01", "dc1-hub-r01 s01-wan-r01"},
		{"site/102", "203.0.113.200", func(a, b host) bool { return a.Site == s02 && b.addr == ip("203.0.113.200") }, "s02-wan-r01 dc1-hub-r01 dc1-inside-r01", "dc1-inside-r01 dc1-hub-r01 s02-wan-r01"},
	} {
		t.Run(c.near+" and "+c.far, func(t *testing.T) {
			a := trace(t, q, apitypes.PathQuery{Near: c.near, Far: c.far, Time: when})
			asSent(t, a.Out, c.out, flows, when, c.fits)
			asSent(t, a.In, c.in, flows, when, func(src, dst host) bool { return c.fits(dst, src) })
			if a.Differ == nil || *a.Differ || len(a.Changes) != 0 || a.Info.Coverage.Status != "complete" || a.Info.Resolution != "records" {
				t.Errorf("differ %v, changes %v, %+v", a.Differ, a.Changes, a.Info)
			}
		})
	}
}

// asSent holds one way against the records that fit it.
func asSent(t *testing.T, w apitypes.PathWay, order string, flows []model.Flow, when model.TimeRange, fits func(src, dst host) bool) {
	t.Helper()
	want := map[string]uint64{}
	for _, f := range flows {
		if fits(host{f.Src, f.SrcFacts}, host{f.Dst, f.DstFacts}) {
			from, to := f.Span()
			want[fmt.Sprint(f.Router, " ", f.InIf, " ", f.OutIf)] += talk{bytes: f.Bytes, from: from, to: to}.within(when.From.UnixMilli(), when.To.UnixMilli()).Bytes
		}
	}
	var got []string
	for _, h := range w.Hops {
		got = append(got, h.Router.Name)
		in, out := numbersIn(h.InInterface.Id)%10, numbersIn(h.OutInterface.Id)%10
		if n := want[fmt.Sprint(h.Router.Id, " ", in, " ", out)]; uint64(h.Bytes) != n || n == 0 {
			t.Errorf("%s from %d to %d: %.0f, want %d", h.Router.Name, in, out, h.Bytes, n)
		}
		if !h.Sure {
			t.Errorf("the place of %s is a guess: %s", h.Router.Name, w.Inferred)
		}
	}
	if strings.Join(got, " ") != order || len(want) != len(got) {
		t.Errorf("%q, want %q. The records have %d places", got, order, len(want))
	}
	if outside := strings.Contains(w.Inferred, "Outside the firewall"); outside != strings.Contains(order, "inside") {
		t.Errorf("%q", w.Inferred)
	}
}

// detour sends a transfer from S01 to DC1 by way of the router of S02.
func detour(x talk) []model.Flow {
	flows := x.flows()
	mid := flows[1]
	mid.Router, mid.InIf, mid.OutIf = r02, 1, 1
	return nextHops([]model.Flow{flows[0], mid, flows[1]})
}

// rerouted is S01 and DC1 from 10:00 to 13:00, a transfer of 40 seconds each minute and each way. From 12:17 to 12:40 what S01 sends goes by
// way of S02.
func rerouted(t *testing.T, p *chpool.Pool, s *model.Settings) {
	t.Helper()
	var flows []model.Flow
	for m := at(10, 0); m.Before(at(13, 0)); m = m.Add(time.Minute) {
		up, down := between(s, "198.18.1.10", "198.18.200.5", m.Add(7*time.Second), 6000), between(s, "198.18.200.5", "198.18.1.10", m.Add(7*time.Second), 90_000)
		up.to, down.to = up.from+40_000, down.from+40_000
		if during(at(12, 17), at(12, 40))(m) {
			flows = append(flows, detour(up)...)
		} else {
			flows = append(flows, nextHops(up.flows())...)
		}
		flows = append(flows, nextHops(down.flows())...)
	}
	store(t, p, flows)
}

// TestARouteThatChanged: the moment is that of the first record by the new way, and of the last one by it when it ends.
func TestARouteThatChanged(t *testing.T) {
	p, s := database(t), linked()
	rerouted(t, p, s)
	healthy(t, p, at(9, 0), at(15, 0), nil)
	q := querier(p, s)
	a := trace(t, q, apitypes.PathQuery{Near: "site/101", Far: "site/201", Time: model.TimeRange{From: at(10, 0), To: at(13, 0)}})
	want := []string{"s01-wan-r01 Te0/0/1>Te0/0/0 1080000", "s02-wan-r01 Te0/0/0>Te0/0/0 138000", "dc1-hub-r01 Te0/0/0>Te0/0/1 1080000"}
	if got := hops(a.Out); !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	if a.Differ == nil || !*a.Differ {
		t.Errorf("differ is %v", a.Differ)
	}
	const before, after = "s01-wan-r01 dc1-hub-r01", "s01-wan-r01 s02-wan-r01 dc1-hub-r01"
	var got []string
	for _, x := range a.Changes {
		got = append(got, fmt.Sprintf("%s %s: %s > %s", x.At.Format(time.TimeOnly), x.Direction, names(x.From), names(x.To)))
	}
	if want := []string{"12:17:07 out: " + before + " > " + after, "12:39:47 out: " + after + " > " + before}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	// Seen from the other end, it is the way in.
	b := trace(t, q, apitypes.PathQuery{Near: "198.18.200.5", Far: "site/101", Selection: []model.Term{is("port", "443")}, Time: model.TimeRange{From: at(12, 0), To: at(12, 30)}})
	if len(b.Changes) != 1 || b.Changes[0].Direction != "in" || len(b.In.Hops) != 3 || len(b.Out.Hops) != 2 {
		t.Errorf("%+v", b)
	}
	d, err := q.PathDifferences(t.Context(), reader, model.Focus{Time: model.TimeRange{From: at(12, 0), To: at(13, 0)}})
	if err != nil || len(d.Items) != 1 || d.Items[0].Near.Name != "S01" || d.Items[0].Far.Name != "DC1" || names(d.Items[0].Out) != after || names(d.Items[0].In) != "dc1-hub-r01 s01-wan-r01" || d.Items[0].Bytes != 60*96_000 {
		t.Errorf("%+v, %v", d, err)
	}
	// The selected site is the near one. Before 12:17 nothing differs.
	d, err = q.PathDifferences(t.Context(), reader, model.Focus{Selection: []model.Term{is("site", "201")}, Time: model.TimeRange{From: at(12, 0), To: at(13, 0)}})
	if err != nil || len(d.Items) != 1 || d.Items[0].Near.Name != "DC1" || names(d.Items[0].In) != after || d.Info.Coverage.Status != "complete" {
		t.Errorf("%+v, %v", d, err)
	}
	if d, err = q.PathDifferences(t.Context(), reader, model.Focus{Time: model.TimeRange{From: at(10, 0), To: at(12, 0)}}); err != nil || len(d.Items) != 0 {
		t.Errorf("%+v, %v", d, err)
	}
}

// TestASilentHub: the records of the hub are missing from 11:00 to 12:00. That is a gap, and no other route.
func TestASilentHub(t *testing.T) {
	p, s := database(t), linked()
	var flows []model.Flow
	for m := at(10, 0); m.Before(at(13, 0)); m = m.Add(time.Minute) {
		for _, x := range []talk{between(s, "198.18.1.10", "198.18.200.5", m, 6000), between(s, "198.18.1.10", "198.18.2.10", m, 600), between(s, "198.18.2.10", "198.18.1.10", m, 600)} {
			x.to = x.from + 40_000
			for _, f := range nextHops(x.flows()) {
				if f.Router != hub || !during(at(11, 0), at(12, 0))(m) {
					flows = append(flows, f)
				}
			}
		}
	}
	store(t, p, flows)
	for r, site := range map[uint32]uint32{r01: s01, r02: s02, hub: dc1, inside: dc1, edge: dc1} {
		routerRows(t, p, r, site, at(9, 0), at(15, 0), func(m time.Time) bool { return r == hub && during(at(11, 0), at(12, 0))(m) })
	}
	q := querier(p, s)
	when := model.TimeRange{From: at(10, 0), To: at(13, 0)}
	a := trace(t, q, apitypes.PathQuery{Near: "site/101", Far: "site/201", Time: when})
	if got, want := hops(a.Out), []string{"s01-wan-r01 Te0/0/1>Te0/0/0 1080000", "dc1-hub-r01 Te0/0/0>Te0/0/1 720000"}; !slices.Equal(got, want) || len(a.Changes) != 0 {
		t.Errorf("%q, want %q. Changes: %+v", got, want, a.Changes)
	}
	if c := a.Info.Coverage; c.Status != "incomplete" || len(c.Silent) != 1 || c.Silent[0].Router.Name != "dc1-hub-r01" {
		t.Errorf("%+v", c)
	}
	// Nothing comes back, so nobody can say that it takes another way.
	if a.Differ != nil || len(a.In.Hops) != 0 || !strings.Contains(a.In.Inferred, "No router saw this direction") {
		t.Errorf("differ %v, %+v", a.Differ, a.In)
	}
	// The traffic between two field sites may have crossed the hub.
	b := trace(t, q, apitypes.PathQuery{Near: "site/101", Far: "site/102", Time: when})
	if c := b.Info.Coverage; c.Status != "incomplete" || len(c.Silent) != 0 || !strings.Contains(strings.Join(c.Notes, " "), "A router on the way can be missing: dc1-hub-r01 sent nothing for a part of this period.") {
		t.Errorf("%+v", c)
	}
	if later := trace(t, q, apitypes.PathQuery{Near: "site/101", Far: "site/102", Time: model.TimeRange{From: at(12, 0), To: at(13, 0)}}); later.Info.Coverage.Status != "complete" {
		t.Errorf("%+v", later.Info.Coverage)
	}
}

// TestABlindRouter: the router of S01 does not report what arrives from the WAN. The way back lacks it, and that proves nothing.
func TestABlindRouter(t *testing.T) {
	p, s := database(t), linked()
	var flows []model.Flow
	for m := at(10, 0); m.Before(at(11, 0)); m = m.Add(time.Minute) {
		flows = append(flows, nextHops(between(s, "198.18.1.10", "198.18.200.5", m, 6000).flows())...)
		flows = append(flows, between(s, "198.18.200.5", "198.18.1.10", m, 6000).flows()[:1]...)
	}
	store(t, p, flows)
	healthy(t, p, at(9, 0), at(15, 0), nil)
	q := querier(p, s)
	when := model.TimeRange{From: at(10, 0), To: at(11, 0)}
	ask := func() (*apitypes.PathAnswer, *apitypes.PathDifferences) {
		d, err := q.PathDifferences(t.Context(), reader, model.Focus{Time: when})
		if err != nil {
			t.Fatal(err)
		}
		return trace(t, q, apitypes.PathQuery{Near: "site/101", Far: "site/201", Time: when}), d
	}
	if a, d := ask(); a.Differ == nil || !*a.Differ || len(d.Items) != 1 {
		t.Errorf("without a word about it, the ways differ: %v, %+v", a.Differ, d.Items)
	}
	var rows []string
	for m := at(9, 0); m.Before(at(15, 0)); m = m.Add(time.Minute) {
		rows = append(rows, row(m.Unix(), r01, s01, 1, true, 100, 1, true))
	}
	load(t, p, "router_1m", "time UInt32, router UInt32, site UInt32, collector UInt16, reporting Bool, records UInt64, sampling UInt32, unmetered Bool", rows)
	a, d := ask()
	if a.Differ != nil || len(d.Items) != 0 {
		t.Errorf("differ %v, %+v", a.Differ, d.Items)
	}
	for _, c := range []model.Coverage{a.Info.Coverage, d.Info.Coverage} {
		if c.Status != "incomplete" || !strings.Contains(strings.Join(c.Notes, " "), "Not every interface of s01-wan-r01 reports what arrives.") {
			t.Errorf("%+v", c)
		}
	}
}

// TestPathOutside: what the firewall sent under its own address stands in no path of its site, but where that address was asked for.
func TestPathOutside(t *testing.T) {
	p, s := database(t), linked()
	list := []talk{between(s, "198.18.1.10", "203.0.113.200", at(10, 0), 5000), between(s, "198.18.200.5", "203.0.113.200", at(10, 0), 300), between(s, "203.0.113.200", "198.18.2.10", at(10, 0), 70),
		between(s, "198.18.1.10", "203.0.113.200", at(15, 0).Add(30*time.Second), 1)}
	store(t, p, counted(list))
	healthy(t, p, at(9, 0), at(15, 0), nil)
	q := querier(p, s)
	when := model.TimeRange{From: at(10, 0), To: at(11, 0)}
	if a := trace(t, q, apitypes.PathQuery{Near: "site/201", Far: "site/1", Time: when}); !slices.Equal(hops(a.Out), []string{"dc1-hub-r01 Te0/0/1>Te0/0/0 300", "dc1-hub-r01 Te0/0/0>Te0/0/2 300", "dc1-inside-r01 Te0/0/0>Te0/0/1 300"}) {
		t.Errorf("%q", hops(a.Out))
	}
	if a := trace(t, q, apitypes.PathQuery{Near: "198.51.100.1", Far: "203.0.113.200", Time: when}); len(a.Out.Hops) != 1 || a.Out.Hops[0].Router.Name != "dc1-inet-r01" {
		t.Errorf("%q", hops(a.Out))
	}
	// No next hop is there. The sites and the roles alone give the way in.
	back := trace(t, q, apitypes.PathQuery{Near: "site/102", Far: "site/1", Time: when})
	if want := []string{"dc1-inside-r01 Te0/0/1>Te0/0/0 70", "dc1-hub-r01 Te0/0/2>Te0/0/0 70", "s02-wan-r01 Te0/0/0>Te0/0/1 70"}; !slices.Equal(hops(back.In), want) || back.Differ != nil {
		t.Errorf("%q, want %q", hops(back.In), want)
	}
	// The newest two minutes are never full, so the period ends before them.
	if a := trace(t, q, apitypes.PathQuery{Near: "site/101", Far: "site/1", Time: model.TimeRange{From: at(14, 0), To: at(16, 0)}}); len(a.Out.Hops) != 0 || !a.Info.To.Equal(at(15, 0)) {
		t.Errorf("%q up to %s", hops(a.Out), a.Info.To)
	}
	nobody := trace(t, q, apitypes.PathQuery{Near: "site/105", Far: "site/102", Time: when})
	if len(nobody.Out.Hops)+len(nobody.In.Hops)+len(nobody.Changes) != 0 || nobody.Differ != nil || nobody.Info.Coverage.Status != "complete" {
		t.Errorf("%+v", nobody)
	}
	if a := trace(t, q, apitypes.PathQuery{Near: "site/101", Far: "site/1", Time: model.TimeRange{Last: "1m"}}); len(a.Out.Hops) != 0 {
		t.Errorf("%+v", a)
	}
}

// TestServersWithoutTranslation: some servers of DC1 have public addresses, and the Internet edge sees those as they are. The other ones
// are translated. So the edge shows in the way in and hardly in the way out, and both ways are the same.
func TestServersWithoutTranslation(t *testing.T) {
	p, s := database(t), linked()
	s.Ranges = append(s.Ranges, model.Range{Number: 1700, Prefix: prefix("198.51.100.64/28"), Parent: model.RangeInternet, Since: begin.AddDate(-1, 0, 0), Site: dc1, Scope: model.ScopeRegisteredRaw, Class: model.ClassInternal})
	const public, client = "198.51.100.70", "203.0.113.200"
	seen := func(x talk, places ...[3]uint32) (out []model.Flow) {
		for _, at := range places {
			f := x.flows()[0]
			f.Router, f.InIf, f.OutIf, f.Mark, f.InRole = at[0], at[1], at[2], model.Kept, model.RoleRouter
			switch {
			case at[0] == edge && at[1] != 3: // 3 is the link between two edge routers
				f.Mark, f.InRole = model.Outside, model.RoleOutside
			case at[0] == inside && at[1] == 2, at[0] == hub && at[1] == 2:
				f.Mark = model.Counted
			}
			out = append(out, f)
		}
		return out
	}
	out := [][3]uint32{{hub, 2, 3}, {inside, 1, 2}, {edge, 2, 1}}
	flows := seen(between(s, public, client, at(10, 0), 100), out...)
	flows = append(flows, seen(between(s, "198.18.200.5", client, at(10, 0), 9000), out[:2]...)...)
	back := between(s, "198.18.200.5", client, at(10, 0), 9000)
	back.src, back.dst = hostOf(s, ip(client)), hostOf(s, ip(public))
	for _, f := range [][3]uint32{{edge, 1, 9}, {edge, 3, 2}, {inside, 2, 1}, {hub, 3, 2}} {
		x := talk{src: hostOf(s, ip("198.18.1.10")), dst: back.dst, sport: 443, dport: 40000, proto: 6, app: web, bytes: 9000, packets: 9, from: back.from, to: back.to}
		one := seen(x, f)[0]
		one.Src, one.SrcFacts = back.src.addr, back.src.Facts
		flows = append(flows, one)
	}
	store(t, p, flows)
	healthy(t, p, at(9, 0), at(15, 0), nil)
	q := querier(p, s)
	when := model.TimeRange{From: at(10, 0), To: at(11, 0)}
	a := trace(t, q, apitypes.PathQuery{Near: "site/201", Far: "site/1", Time: when})
	if len(a.Out.Hops) != 2 || len(a.In.Hops) != 2 || a.Differ == nil || *a.Differ {
		t.Errorf("%q and %q, differ %v", hops(a.Out), hops(a.In), a.Differ)
	}
	if d, err := q.PathDifferences(t.Context(), reader, model.Focus{Time: when}); err != nil || len(d.Items) != 0 {
		t.Errorf("%+v, %v", d, err)
	}
	// The server itself can be followed all the way.
	b := trace(t, q, apitypes.PathQuery{Near: public, Far: client, Time: when})
	if want := []string{"dc1-hub-r01 Te0/0/1>Te0/0/2 100", "dc1-inside-r01 Te0/0/0>Te0/0/1 100", "dc1-inet-r01 Te0/0/1>Te0/0/0 100"}; !slices.Equal(hops(b.Out), want) || b.In.Hops[0].Router.Name != "dc1-inet-r01" || b.Differ == nil || *b.Differ {
		t.Errorf("%q and %q, want %q", hops(b.Out), hops(b.In), want)
	}
}

func TestPathRefusals(t *testing.T) {
	q := offline()
	hour := model.TimeRange{Last: "1h"}
	for name, c := range map[string]struct {
		in   apitypes.PathQuery
		code string
	}{
		"one end twice":           {apitypes.PathQuery{Near: "site/101", Far: "site/101", Time: hour}, "not_possible"},
		"a site in two ways":      {apitypes.PathQuery{Near: "site/101", Far: "site/0101", Time: hour}, "not_possible"},
		"a host in two ways":      {apitypes.PathQuery{Near: "198.18.1.10", Far: "::ffff:198.18.1.10", Time: hour}, "not_possible"},
		"IPv6 in two ways":        {apitypes.PathQuery{Near: "2001:db8::1", Far: "2001:DB8:0::1", Time: hour}, "not_possible"},
		"no such site":            {apitypes.PathQuery{Near: "site/999", Far: "site/101", Time: hour}, "unknown_name"},
		"no site at all":          {apitypes.PathQuery{Near: "site/x' OR 1", Far: "site/101", Time: hour}, "invalid"},
		"a router":                {apitypes.PathQuery{Near: "site/102", Far: "site/101", Time: hour, Selection: []model.Term{is("router", "301")}}, "not_possible"},
		"a router in the text":    {apitypes.PathQuery{Near: "site/102", Far: "site/101", Time: hour, Search: "router:s01-wan-r01"}, "not_possible"},
		"a size":                  {apitypes.PathQuery{Near: "site/102", Far: "site/101", Time: hour, Search: ">1GB"}, "not_possible"},
		"one way":                 {apitypes.PathQuery{Near: "site/102", Far: "site/101", Time: hour, Direction: "in"}, "invalid"},
		"threats, for a reader":   {apitypes.PathQuery{Near: "site/102", Far: "site/101", Time: hour, Selection: []model.Term{is("class", "threat")}}, "refused"},
		"a period that is no one": {apitypes.PathQuery{Near: "site/102", Far: "site/101"}, "invalid"},
	} {
		if _, err := q.Path(t.Context(), reader, c.in); string(problem(err).Code) != c.code {
			t.Errorf("%s: %v, want %s", name, err, c.code)
		}
	}
	for name, in := range map[string]model.Focus{"a router": {Time: hour, Selection: []model.Term{is("circuit", "801")}}, "one way": {Time: hour, Direction: "out"}} {
		if _, err := q.PathDifferences(t.Context(), reader, in); err == nil {
			t.Errorf("differences with %s are answered", name)
		}
	}
}

// TestPathSinceLongAgo: 56 years have 112 changes of the clocks, and the question about them is not too long for the database.
func TestPathSinceLongAgo(t *testing.T) {
	p, s := database(t), linked()
	x := between(s, "198.18.1.10", "198.18.200.5", at(12, 0), 6000)
	store(t, p, nextHops(x.flows()))
	healthy(t, p, at(11, 0), at(15, 0), nil)
	q := querier(p, s, inZone(t, "America/New_York", now))
	when := model.TimeRange{From: time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC), To: at(15, 0)}
	if a := trace(t, q, apitypes.PathQuery{Near: "site/101", Far: "site/201", Time: when}); len(a.Out.Hops) != 2 {
		t.Errorf("%q", hops(a.Out))
	}
	if _, err := q.PathDifferences(t.Context(), reader, model.Focus{Time: when}); err != nil {
		t.Error(err)
	}
}

func TestPathSinceLongAgoWithoutAnyFlow(t *testing.T) {
	q := querier(database(t), linked(), inZone(t, "America/New_York", now))
	if _, err := q.PathDifferences(t.Context(), reader, model.Focus{Time: model.TimeRange{From: time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC)}}); err != nil {
		t.Error(err)
	}
}
