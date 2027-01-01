package rebuild

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/counting/madeup"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// tally says how often each packet counts by its records.
func tally(rows []row) map[uint64]int {
	out := map[uint64]int{}
	for _, r := range rows {
		if r.Mark == uint8(model.Counted) {
			out[r.Bytes]++
		}
	}
	return out
}

// TestARandomPastOfSeveralWays: people changed the gateways of sites and the sites that interfaces name while the records came, and counted nothing
// again. Then they count again by one role, by a site, and at last all. No rebuild makes a packet count in a way that is neither that of before nor that of
// now, such as nowhere where both say once: its records at the routers of other sites come along. After the last one all is by the settings of now.
func TestARandomPastOfSeveralWays(t *testing.T) {
	t.Parallel()
	networks := []uint64{273} // the cloud edge of one data center got a list of sites, the hub of another one lost its own, and no next hop ties the two
	for seed := range seeds(10) {
		networks = append(networks, seed)
	}
	for _, seed := range networks {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			r := rand.New(rand.NewPCG(seed, 88))
			w := madeup.Several(r)
			h := newHistoryOf(t, w, w.Trip, w.ChangeWays)
			now := &w.Settings
			rules := counting.New(now)
			fresh := make([]row, len(h.records)) // as new records would be
			for i, f := range h.records {
				in, role := rules.Input(&f.Record)
				fresh[i] = row{f.Router, f.SrcFacts.Site, f.Bytes, uint8(role), uint8(rules.Mark(&f.Record, in, role, f.SrcFacts, f.DstFacts))}
			}
			want := tally(fresh)
			check := func(what string, before []row) {
				t.Helper()
				was, is := tally(before), tally(h.rows())
				for number, x := range h.packets {
					n := uint64(1000 + number)
					if is[n] < min(was[n], want[n]) || is[n] > max(was[n], want[n]) {
						t.Errorf("after a rebuild by %s, a packet of %s counts %d times. Before %d, and by the settings of now %d", what, x.About, is[n], was[n], want[n])
					}
				}
				h.agrees()
			}
			for range 3 {
				before := h.rows()
				port := now.Interfaces[r.IntN(len(now.Interfaces))]
				h.rebuilt(now, "role", 0, int64(port.ID))
				check(fmt.Sprintf("the role of %d at router %d", port.ID, port.Router), before)
				before = h.rows()
				site := now.Sites[r.IntN(len(now.Sites))].ID
				h.rebuilt(now, "site", int64(site))
				check(fmt.Sprintf("the site %d", site), before)
			}
			h.rebuilt(now, "role", 0)
			got := h.rows()
			for _, list := range [][]row{got, fresh} {
				slices.SortFunc(list, func(a, b row) int {
					return cmp.Or(cmp.Compare(a.Bytes, b.Bytes), cmp.Compare(a.Router, b.Router), cmp.Compare(a.Role, b.Role), cmp.Compare(a.Mark, b.Mark))
				})
			}
			for i := range got {
				if got[i] != fresh[i] {
					t.Errorf("after a rebuild of all, a record of %s is %+v, want %+v", h.packets[got[i].Bytes-1000].About, got[i], fresh[i])
				}
			}
			h.agrees()
		})
	}
}

// named gives an interface by the name of its router and its role.
func named(s *model.Settings, router string, role model.Role) *model.Interface {
	id := s.Routers[slices.IndexFunc(s.Routers, func(x model.Router) bool { return x.Name == router })].ID
	return &s.Interfaces[slices.IndexFunc(s.Interfaces, func(x model.Interface) bool { return x.Router == id && x.Role == role })]
}

// waysOf are what a person can say wrong of several ways in, or say late. Each one spoils the settings and gives the rebuilds that put it right.
var waysOf = map[string]func(*model.Settings) []settings.RoleRebuild{
	"one gateway is missing":      gateways("DC1"),
	"no gateway at all":           gateways(),
	"a gateway too many":          gateways("DC1", "DC2", "DC3"),
	"another one of the two":      gateways("DC3", "DC2"),
	"a server network counts all": only([]string{"dc2-hub-r01"}, model.RoleHosts),
	"all of them do":              only([]string{"dc1-hub-r01", "dc2-hub-r01", "dc3-hub-r01"}, model.RoleHosts),
	"it names one of three":       only([]string{"dc2-hub-r01"}, model.RoleHosts, "DC2"),
	"it lacks one of three":       only([]string{"dc1-hub-r01"}, model.RoleHosts, "DC1", "DC2"),
	"the clouds count all":        only([]string{"dc1-cloud-r01", "dc2-cloud-r02"}, model.RoleCloud),
	"a hub had no role": func(s *model.Settings) []settings.RoleRebuild {
		x := named(s, "dc2-hub-r01", model.RoleHosts)
		x.Role = model.RoleRouter
		return []settings.RoleRebuild{{Interfaces: []int64{int64(x.ID)}, Rebuild: apitypes.Rebuild{Kind: "role"}}}
	},
}

func gateways(codes ...string) func(*model.Settings) []settings.RoleRebuild {
	return func(s *model.Settings) []settings.RoleRebuild {
		x := &s.Sites[slices.IndexFunc(s.Sites, func(x model.Site) bool { return x.Code == "POOL1" })]
		x.Gateways = nil
		for _, code := range codes {
			x.Gateways = append(x.Gateways, numbered(s, code))
		}
		return []settings.RoleRebuild{{Rebuild: apitypes.Rebuild{Kind: "site", Id: int64(x.ID)}}}
	}
}

func only(routers []string, role model.Role, codes ...string) func(*model.Settings) []settings.RoleRebuild {
	return func(s *model.Settings) []settings.RoleRebuild {
		job := settings.RoleRebuild{Rebuild: apitypes.Rebuild{Kind: "role"}}
		for _, router := range routers {
			x := named(s, router, role)
			x.Only = nil
			for _, code := range codes {
				x.Only = append(x.Only, numbered(s, code))
			}
			job.Interfaces = append(job.Interfaces, int64(x.ID))
		}
		return []settings.RoleRebuild{job}
	}
}

// A person adds a gateway to a site or takes one away, or names the sites whose traffic enters at an interface, or takes them away, and counts the stored
// flows again. Then every table says what it would say if that had been so from the start, the coverage too.
func TestARebuildAfterAChangeOfTheWays(t *testing.T) {
	t.Parallel()
	for name, spoil := range waysOf {
		for _, back := range []bool{false, true} {
			if back && !slices.Contains([]string{"one gateway is missing", "a server network counts all", "the clouds count all"}, name) {
				continue // the rest is the same the other way round
			}
			t.Run(fmt.Sprintf("%s, back %t", name, back), func(t *testing.T) {
				t.Parallel()
				run := scenario(t, "case-ways")
				right := run.Network.Settings
				wrong := clone(t, right)
				jobs := spoil(wrong)
				if back { // what was right is taken away
					right, wrong = wrong, right
				}
				a, b := collected(t, run, wrong), collected(t, scenario(t, "case-ways"), right)
				b.deliver(0)
				a.deliver(1)
				if !a.differs(b, "site_pair_1m") && !a.differs(b, "coverage_1m") {
					t.Fatal("it made no difference")
				}
				r := a.rebuilder(testdb.Postgres(t), right, &flod{world: a, version: right.Version})
				for _, in := range jobs {
					in.From, in.To = run.Scenario.From.Add(-time.Hour), run.Scenario.From.Add(2*time.Hour)
					if out := a.rebuild(r, in); out.Changed == 0 {
						t.Error("no record changed")
					}
					if out := a.rebuild(r, in); out.Changed != 0 {
						t.Errorf("a second time %d records changed", out.Changed)
					}
				}
				a.same(b)
				a.agrees()
			})
		}
	}
}

// The inside router of DC2 is silent for five minutes, and the one of DC1 reports. What the pool behind both sends is not complete then, and what DC1
// and the cloud send is. A rebuild says the same as flod did.
func TestTheCoverageWithASilentGateway(t *testing.T) {
	t.Parallel()
	run := scenario(t, "case-ways-silent")
	s := run.Network.Settings
	w := collected(t, run, s)
	w.deliver(0)
	shares := func(site string, from, to int) string {
		at := run.Scenario.From.Unix()
		return w.text(fmt.Sprintf("SELECT toString(arraySort(groupUniqArray((expected, reporting, share)))) AS n FROM coverage_1m FINAL WHERE site = %d AND direction = 2 AND time >= %d AND time < %d", numbered(s, site), at+int64(from)*60, at+int64(to)*60))
	}
	for _, x := range []struct {
		site     string
		from, to int
		want     string
	}{{"POOL1", 1, 4, "[(2,2,1)]"}, {"POOL1", 6, 9, "[(2,1,0.5)]"}, {"DC1", 6, 9, "[(4,4,1)]"}, {"DC2", 6, 9, "[(4,3,0.75)]"}, {"CLOUD1", 6, 9, "[(2,2,1)]"}} {
		if got := shares(x.site, x.from, x.to); got != x.want {
			t.Errorf("%s in the minutes %d to %d: %s, want %s", x.site, x.from, x.to, got, x.want)
		}
	}
	before := w.text("SELECT toString(groupArray((time, site, direction, expected, reporting, share))) AS n FROM (SELECT * FROM coverage_1m FINAL ORDER BY time, site, direction)")
	job := settings.RoleRebuild{Rebuild: apitypes.Rebuild{Kind: "role", From: run.Scenario.From.Add(-time.Hour), To: run.Scenario.From.Add(2 * time.Hour)}}
	w.rebuild(w.rebuilder(testdb.Postgres(t), s, &flod{world: w, version: s.Version}), job)
	if after := w.text("SELECT toString(groupArray((time, site, direction, expected, reporting, share))) AS n FROM (SELECT * FROM coverage_1m FINAL ORDER BY time, site, direction)"); after != before {
		t.Error("a rebuild gives another coverage than flod")
	}
}
