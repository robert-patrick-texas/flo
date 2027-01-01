package rebuild

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

func numbered(s *model.Settings, code string) uint32 {
	return s.Sites[slices.IndexFunc(s.Sites, func(x model.Site) bool { return x.Code == code })].ID
}

// lies says of each site behind a firewall another one, and gives the rebuilds that put it right.
func lies(s *model.Settings, behind func(model.Site) uint32) (out []settings.RoleRebuild) {
	for i := range s.Sites {
		if s.Sites[i].Walled() {
			s.Sites[i].Gateways = []uint32{behind(s.Sites[i])}
			out = append(out, settings.RoleRebuild{Rebuild: apitypes.Rebuild{Kind: "site", Id: int64(s.Sites[i].ID)}})
		}
	}
	return out
}

// mistakes are those of a person. Each one spoils the settings, and gives the rebuilds that put it right.
var mistakes = map[string]func(*model.Settings) []settings.RoleRebuild{
	"nobody had said it": func(s *model.Settings) []settings.RoleRebuild {
		return lies(s, func(model.Site) uint32 { return 0 })
	},
	"behind the wrong firewall": func(s *model.Settings) []settings.RoleRebuild {
		return lies(s, func(x model.Site) uint32 { return numbered(s, "DC1") + numbered(s, "DC2") - x.Gateways[0] })
	},
	"the firewall had no role": func(s *model.Settings) []settings.RoleRebuild {
		return []settings.RoleRebuild{{Interfaces: without("dc1-inside-r01", model.RoleNotSet)(s), Rebuild: apitypes.Rebuild{Kind: "role"}}}
	},
	"its addresses had another site": func(s *model.Settings) (out []settings.RoleRebuild) {
		dmz := numbered(s, "DMZ1")
		for i := range s.Ranges {
			if s.Ranges[i].Site == dmz {
				s.Ranges[i].Site = numbered(s, "S01")
				out = append(out, settings.RoleRebuild{Rebuild: apitypes.Rebuild{Kind: "range", Id: int64(s.Ranges[i].Number)}})
			}
		}
		return out
	},
	"its addresses had another site, and nobody had said where it lies": func(s *model.Settings) []settings.RoleRebuild {
		for i := range s.Ranges {
			if slices.ContainsFunc(s.Sites, func(x model.Site) bool { return x.ID == s.Ranges[i].Site && x.Walled() }) {
				s.Ranges[i].Site = numbered(s, "S01")
			}
		}
		return lies(s, func(model.Site) uint32 { return 0 })
	},
	"it had no range at all": func(s *model.Settings) []settings.RoleRebuild {
		dmz := numbered(s, "DMZ1")
		s.Ranges = slices.DeleteFunc(s.Ranges, func(x model.Range) bool { return x.Site == dmz })
		return []settings.RoleRebuild{{Rebuild: apitypes.Rebuild{Kind: "site", Id: int64(dmz)}}}
	},
}

// A person says late where a DMZ and a VPN lie, or corrects it, or gives an address range or a role late. After the rebuild every table says
// what it would say if that had been right from the start.
func TestARebuildIsAsIfTheSiteHadLainThere(t *testing.T) {
	t.Parallel()
	for name, spoil := range mistakes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run := scenario(t, "case-behind")
			right := run.Network.Settings
			wrong := clone(t, right)
			jobs := spoil(wrong)
			a, b := collected(t, run, wrong), collected(t, scenario(t, "case-behind"), right)
			b.deliver(0)
			a.deliver(1)
			if !a.differs(b, "site_pair_1m") || !a.differs(b, "coverage_1m") {
				t.Fatal("the mistake made no difference")
			}
			r := a.rebuilder(testdb.Postgres(t), right, &flod{world: a, version: right.Version})
			changed := uint64(0)
			for _, in := range jobs {
				in.From, in.To = run.Scenario.From.Add(-time.Hour), run.Scenario.From.Add(2*time.Hour)
				changed += a.rebuild(r, in).Changed
			}
			if changed == 0 {
				t.Error("no record changed")
			}
			a.same(b)
			a.agrees()
			for _, in := range jobs {
				in.From, in.To = run.Scenario.From.Add(-time.Hour), run.Scenario.From.Add(2*time.Hour)
				if out := a.rebuild(r, in); out.Changed != 0 {
					t.Errorf("a second time %d records changed", out.Changed)
				}
			}
		})
	}
}

// bench is DC1 with a DMZ behind its firewall, and a router in the DMZ that sees the same packet. flow is its record at one of the two.
type bench struct {
	at       time.Time
	settings *model.Settings
}

func newBench() *bench {
	port := func(id, router uint32, role model.Role) model.Interface {
		return model.Interface{ID: id, Router: router, Name: "Te0/0/1", Role: role, Indexes: []model.IndexPeriod{{Index: 1}}}
	}
	return &bench{at: time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC), settings: &model.Settings{Format: model.SettingsFormat, Version: 3,
		Sites: []model.Site{{ID: 101, Code: "DC1", Kind: model.Gateway}, {ID: 102, Code: "DMZ-EAST", Kind: model.DataCenter, Gateways: []uint32{101}}, {ID: 103, Code: "S09", Kind: model.FieldSite},
			{ID: 104, Code: "DC2", Kind: model.Gateway}},
		Routers:    []model.Router{{ID: 301, Name: "dc1", Site: 101}, {ID: 302, Name: "dmz", Site: 102}},
		Interfaces: []model.Interface{port(501, 301, model.RoleFirewall), port(502, 302, model.RoleHosts)},
		Ranges:     []model.Range{{Number: 1001, Prefix: netip.MustParsePrefix("198.18.0.0/24"), Site: 102, Scope: model.ScopePrivate, Class: model.ClassInternal}}}}
}

func (b *bench) flow(router uint32, role model.Role, mark model.Mark) model.Flow {
	return model.Flow{Record: model.Record{Router: router, Start: b.at.UnixMilli(), End: b.at.UnixMilli() + 1000, Exported: b.at.UnixMilli() + 1000, Received: b.at.UnixMilli() + 1000,
		Src: netip.MustParseAddr("198.18.0.9"), Dst: netip.MustParseAddr("198.19.1.9"), Protocol: 6, Bytes: 1000, Packets: 1, InIf: 1, OutIf: 2},
		SrcFacts: model.Facts{Range: 1001, Site: 102, Scope: model.ScopePrivate, Class: model.ClassInternal}, DstFacts: model.Facts{Range: 2, Site: 101, Scope: model.ScopePrivate, Class: model.ClassInternal},
		InRole: role, Mark: mark, Category: 1, Rule: 1, Initiator: 1, Settings: 2}
}

// The router in the DMZ went, moved or changed its role after the records came, or the site got its gateway after them. Whatever is counted
// again, the packet counts once. Where the site lies behind another gateway now, the packet did not arrive from there, so it does not count.
func TestThePastOfADMZWithARouter(t *testing.T) {
	t.Parallel()
	jobs := map[string]settings.RoleRebuild{"site": {Rebuild: apitypes.Rebuild{Kind: "site", Id: 102}}, "range": {Rebuild: apitypes.Rebuild{Kind: "range", Id: 1001}},
		"role of the gateway": {Interfaces: []int64{501}, Rebuild: apitypes.Rebuild{Kind: "role"}}, "role in the DMZ": {Interfaces: []int64{502}, Rebuild: apitypes.Rebuild{Kind: "role"}}}
	live, untold := [2]model.Mark{model.Counted, model.Kept}, [2]model.Mark{model.Kept, model.Counted} // at the gateway, and in the DMZ
	for name, x := range map[string]struct {
		since  func(*model.Settings)
		stored [2]model.Mark
		want   string
	}{
		"nothing changed":               {func(*model.Settings) {}, live, "1000"},
		"the router retired":            {func(s *model.Settings) { s.Routers[1].Retired = true }, live, "1000"},
		"the router moved":              {func(s *model.Settings) { s.Routers[1].Site = 103 }, live, "1000"},
		"the router stands at DC1":      {func(s *model.Settings) { s.Routers[1].Site = 101 }, live, "1000"},
		"the router lost its role":      {func(s *model.Settings) { s.Interfaces[1].Role = model.RoleRouter }, live, "1000"},
		"nobody had said it":            {func(*model.Settings) {}, untold, "1000"},
		"nobody had, and it moved":      {func(s *model.Settings) { s.Routers[1].Site = 103 }, untold, "1000"},
		"it lies behind none any more":  {func(s *model.Settings) { s.Sites[1].Gateways = nil }, live, "1000"},
		"it lies behind another one":    {func(s *model.Settings) { s.Sites[1].Gateways = []uint32{104} }, live, "0"},
		"the firewall lost its role":    {func(s *model.Settings) { s.Interfaces[0].Role = model.RoleRouter }, live, "0"},
		"none, and the router retired":  {func(s *model.Settings) { s.Sites[1].Gateways, s.Routers[1].Retired = nil, true }, live, "1000"},
		"nobody had, the router stayed": {func(s *model.Settings) { s.Routers[1].Site = 101 }, untold, "1000"},
	} {
		for kind, job := range jobs {
			t.Run(name+"/"+kind, func(t *testing.T) {
				t.Parallel()
				b, w := newBench(), empty(t, model.SystemClock{})
				w.waiting, w.number = []*spool.Batch{{Number: 1, Collector: 1, Flows: []model.Flow{b.flow(301, model.RoleFirewall, x.stored[0]), b.flow(302, model.RoleHosts, x.stored[1])}}}, 1
				w.deliver(0)
				x.since(b.settings)
				job.From, job.To = b.at.Add(-time.Hour), b.at.Add(time.Hour)
				w.rebuild(w.rebuilder(testdb.Postgres(t), b.settings, &flod{world: w, version: 3}), job)
				if got := w.text("SELECT toString(sum(bytes)) AS n FROM site_pair_1m"); got != x.want {
					t.Errorf("the total is %s, want %s: %s", got, x.want, w.text("SELECT toString(groupArray((router, in_role, mark))) AS n FROM (SELECT * FROM flow ORDER BY router)"))
				}
				w.agrees()
			})
		}
	}
}

// A site rebuild finds the addresses of its ranges in IPv4 and IPv6, and leaves those of nobody.
func TestTheAddressesOfASite(t *testing.T) {
	t.Parallel()
	b, w := newBench(), empty(t, model.SystemClock{})
	b.settings.Ranges = append(b.settings.Ranges, model.Range{Number: 1002, Prefix: netip.MustParsePrefix("2001:db8:d1::/48"), Site: 102, Scope: model.ScopeRegistered, Class: model.ClassInternal})
	flow := func(src, dst string) model.Flow {
		f := b.flow(301, model.RoleFirewall, model.Kept)
		f.Src, f.Dst, f.SrcFacts = netip.MustParseAddr(src), netip.MustParseAddr(dst), model.Facts{Range: 2, Site: 2, Scope: model.ScopePrivate, Class: model.ClassInternal}
		return f
	}
	w.waiting, w.number = []*spool.Batch{{Number: 1, Collector: 1, Flows: []model.Flow{flow("2001:db8:d1::9", "2001:db8:d0::9"), flow("198.18.0.9", "198.19.1.9"), flow("198.18.7.9", "198.19.1.9")}}}, 1
	w.deliver(0)
	w.rebuild(w.rebuilder(testdb.Postgres(t), b.settings, &flod{world: w, version: 3}), settings.RoleRebuild{Rebuild: apitypes.Rebuild{Kind: "site", Id: 102, From: b.at.Add(-time.Hour), To: b.at.Add(time.Hour)}})
	if got := w.text("SELECT toString(groupArray((toString(src_addr), src_site, mark))) AS n FROM (SELECT * FROM flow ORDER BY toString(src_addr))"); got != "[('2001:db8:d1::9',102,1),('::ffff:198.18.0.9',102,1),('::ffff:198.18.7.9',2,2)]" {
		t.Error(got)
	}
}

// sent says what flo counts of what a site sends, and its coverage. In the last minutes nobody sends any more: then the routers are silent.
func (w *world) sent(site uint32) string {
	w.t.Helper()
	return w.text(fmt.Sprintf("SELECT toString(sum(bytes)) AS n FROM site_pair_1m WHERE src_site = %d", site)) + " " +
		w.text(fmt.Sprintf("SELECT toString(arraySort(groupUniqArray((expected, reporting, share)))) AS n FROM coverage_1m FINAL WHERE site = %d AND direction = 2", site))
}

// The interface at the firewall had another role as the flows came, or its router stood at another site in flo. A person corrected that without
// counting again. Counting the site again then goes by what the settings say now.
func TestAMistakeAtTheGatewayBefore(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(*model.Settings){
		"the role router": func(s *model.Settings) { without("dc1-inside-r01", model.RoleRouter)(s) },
		"no role":         func(s *model.Settings) { without("dc1-inside-r01", model.RoleNotSet)(s) },
		"at DC2": func(s *model.Settings) {
			i := slices.IndexFunc(s.Routers, func(r model.Router) bool { return r.Name == "dc1-inside-r01" })
			s.Routers[i].Site = numbered(s, "DC2")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run := scenario(t, "case-behind")
			right := run.Network.Settings
			wrong := clone(t, right)
			spoil(wrong)
			a, b := collected(t, run, wrong), collected(t, scenario(t, "case-behind"), right)
			a.deliver(0)
			b.deliver(0)
			dmz := numbered(right, "DMZ1")
			const want = "79500420 [(1,0,0),(1,1,1)]"
			if a.sent(dmz) == want || b.sent(dmz) != want {
				t.Fatalf("with the mistake %s, and right from the start %s, want %s", a.sent(dmz), b.sent(dmz), want)
			}
			r := a.rebuilder(testdb.Postgres(t), right, &flod{world: a, version: right.Version})
			job := apitypes.Rebuild{Kind: "site", Id: int64(dmz), From: run.Scenario.From.Add(-time.Hour), To: run.Scenario.From.Add(2 * time.Hour)}
			a.rebuild(r, settings.RoleRebuild{Rebuild: job})
			if got := a.sent(dmz); !strings.HasPrefix(got, "79500420 ") || got != want && name != "no role" {
				t.Errorf("DMZ1 counted again: %s, want %s", got, want)
			}
			// The answers of the Internet came in there without a role too. They still count nowhere, and the coverage says so until all are counted again.
			job.Kind, job.Id = "role", 0
			a.rebuild(r, settings.RoleRebuild{Rebuild: job})
			for _, code := range []string{"DMZ1", "DMZ2", "VPN1", "VPN2"} {
				if id := numbered(right, code); a.sent(id) != b.sent(id) {
					t.Errorf("all counted again, %s: %s, want %s", code, a.sent(id), b.sent(id))
				}
			}
		})
	}
}

// DMZ1 has a router of its own with hosts, which never sends. It measures nothing of what DMZ1 sends, live and after a rebuild.
func TestARouterOfTheDMZThatNeverSends(t *testing.T) {
	t.Parallel()
	run := scenario(t, "case-behind")
	right := run.Network.Settings
	dmz := numbered(right, "DMZ1")
	right.Routers = append(right.Routers, model.Router{ID: 9990, Name: "dmz1-r01", Address: netip.MustParseAddr("198.19.99.250"), Site: dmz})
	right.Interfaces = append(right.Interfaces, model.Interface{ID: 99901, Router: 9990, Name: "Te0/0/0", Role: model.RoleHosts, Indexes: []model.IndexPeriod{{Index: 1, From: run.Scenario.From.Add(-24 * time.Hour)}}})
	wrong := clone(t, right)
	jobs := lies(wrong, func(model.Site) uint32 { return 0 })
	a, b := collected(t, run, wrong), collected(t, scenario(t, "case-behind"), right)
	a.deliver(0)
	b.deliver(0)
	r := a.rebuilder(testdb.Postgres(t), right, &flod{world: a, version: right.Version})
	for _, in := range jobs {
		in.From, in.To = run.Scenario.From.Add(-time.Hour), run.Scenario.From.Add(2*time.Hour)
		a.rebuild(r, in)
	}
	a.same(b)
	if got := b.sent(dmz); got != "79500420 [(1,0,0),(1,1,1)]" {
		t.Errorf("DMZ1 sends %s", got)
	}
}
