package rebuild

import (
	"net/netip"
	"slices"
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
		if s.Sites[i].Behind != 0 {
			s.Sites[i].Behind = behind(s.Sites[i])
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
		return lies(s, func(x model.Site) uint32 { return numbered(s, "DC1") + numbered(s, "DC2") - x.Behind })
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
			if slices.ContainsFunc(s.Sites, func(x model.Site) bool { return x.ID == s.Ranges[i].Site && x.Behind != 0 }) {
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

// A router of the DMZ itself gets the role hosts late. It counts what the DMZ sends then, so the router at the firewall of DC1 does no more.
func TestARoleReachesTheGateway(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	port := func(id, router uint32, role model.Role) model.Interface {
		return model.Interface{ID: id, Router: router, Name: "Te0/0/1", Role: role, Indexes: []model.IndexPeriod{{Index: 1}}}
	}
	s := &model.Settings{Format: model.SettingsFormat, Version: 3, Sites: []model.Site{{ID: 101, Code: "DC1", Kind: model.Gateway}, {ID: 102, Code: "DMZ-EAST", Kind: model.DataCenter, Behind: 101}, {ID: 103, Code: "DC2", Kind: model.Gateway}},
		Routers:    []model.Router{{ID: 301, Name: "dc1", Site: 101}, {ID: 302, Name: "dmz", Site: 102}, {ID: 303, Name: "elsewhere", Site: 103}},
		Interfaces: []model.Interface{port(501, 301, model.RoleFirewall), port(502, 302, model.RoleHosts), port(503, 303, model.RoleFirewall)}}
	w := empty(t, model.SystemClock{})
	flow := func(router uint32, role model.Role, mark model.Mark) model.Flow {
		return model.Flow{Record: model.Record{Router: router, Start: at.UnixMilli(), End: at.UnixMilli() + 1000, Exported: at.UnixMilli() + 1000, Received: at.UnixMilli() + 1000, Src: netip.MustParseAddr("198.18.0.9"), Dst: netip.MustParseAddr("198.18.1.9"),
			Protocol: 6, Bytes: 1000, Packets: 1, InIf: 1, OutIf: 2}, SrcFacts: model.Facts{Range: 2, Site: 102, Scope: model.ScopePrivate, Class: model.ClassInternal},
			DstFacts: model.Facts{Range: 2, Site: 101, Scope: model.ScopePrivate, Class: model.ClassInternal}, InRole: role, Mark: mark, Category: 1, Rule: 1, Initiator: 1, Settings: 2}
	}
	w.waiting, w.number = []*spool.Batch{{Number: 1, Collector: 1, Flows: []model.Flow{flow(301, model.RoleFirewall, model.Counted), flow(302, model.RoleNotSet, model.Kept), flow(303, model.RoleFirewall, model.Kept)}}}, 1
	w.deliver(0)
	out := w.rebuild(w.rebuilder(testdb.Postgres(t), s, &flod{world: w, version: 3}), settings.RoleRebuild{Interfaces: []int64{502}, Rebuild: apitypes.Rebuild{Kind: "role", From: at.Add(-time.Hour), To: at.Add(time.Hour)}})
	if got := w.text("SELECT toString(groupArray((router, mark))) AS n FROM (SELECT router, mark FROM flow ORDER BY router)"); got != "[(301,2),(302,1),(303,2)]" || out.Changed != 2 || out.Read != 2 {
		t.Errorf("%s: %+v", got, out)
	}
	w.agrees()
}
