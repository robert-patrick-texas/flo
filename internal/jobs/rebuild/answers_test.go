package rebuild

import (
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// longer plays case-lans again and again for half an hour. faults change what its routers do.
func longer(t *testing.T, faults ...flogen.Fault) *flogen.Run {
	t.Helper()
	s, err := flogen.Load(filepath.Join("..", "..", "..", "testdata", "scenarios", "case-lans.toml"))
	must(t, err)
	s.Minutes, s.Faults = 32, append(s.Faults, faults...)
	flows := slices.Clone(s.Flows)
	for k := 1; k < 14; k++ {
		for _, f := range flows {
			f.Start += float64(k * 130)
			s.Flows = append(s.Flows, f)
		}
	}
	r := &flogen.Run{Scenario: s}
	must(t, r.Prepare())
	r.Network.Settings.ASFile = ""
	return r
}

// People say late where the interfaces of S06 and S16 are measured, or take it back. A rebuild gives each minute the coverage that flod would have
// given it with the settings of now, also where the routers have no monitor for what leaves for a time, or at all.
func TestTheCoverageLiveAndRebuilt(t *testing.T) {
	t.Parallel()
	none := func(x *model.Interface) { x.Measured = "" }
	all := func(x *model.Interface) { x.Measured = model.MeasuredLeaving }
	silent := func(router string, from, to int64) flogen.Fault {
		return flogen.Fault{Kind: "no-output", Router: router, From: from, To: to}
	}
	for name, x := range map[string]struct {
		faults []flogen.Fault
		spoil  func(*model.Interface)
		back   bool // the spoiled settings are those of now
	}{
		"nobody had said it":      {nil, none, false},
		"it is taken back":        {nil, none, true},
		"the LANs said it too":    {nil, all, false},
		"the LANs say it too now": {nil, all, true},
		"the line has no role now": {nil, func(x *model.Interface) {
			if x.Description == "To the Internet" {
				x.Role, x.Measured = model.RoleNotSet, ""
			}
		}, true},
		"no monitor for what leaves, said late":       {[]flogen.Fault{silent("s06-wan-r01", 0, 0)}, none, false},
		"none from minute 7 to 23, and one at S16":    {[]flogen.Fault{silent("s06-wan-r01", 420, 1380), silent("s16-wan-r01", 900, 1440)}, none, false},
		"none from minute 7 to 23, and it is no more": {[]flogen.Fault{silent("s06-wan-r01", 420, 1380)}, none, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run := longer(t, x.faults...)
			right := run.Network.Settings
			was, now := clone(t, right), right
			jobs := []settings.RoleRebuild{remeasured(right, was, "S06", apitypes.RebuildKindRole, x.spoil), remeasured(right, was, "S16", apitypes.RebuildKindRole, x.spoil)}
			if x.back {
				was, now = now, was
			}
			a, b := collected(t, run, was), collected(t, longer(t, x.faults...), now)
			a.deliver(0)
			b.deliver(0)
			if !a.differs(b, "coverage_1m") && !a.differs(b, "site_pair_1m") {
				t.Fatal("the settings make no difference")
			}
			r := a.rebuilder(testdb.Postgres(t), now, &flod{world: a, version: now.Version})
			for _, in := range jobs {
				in.From, in.To = run.Scenario.From.Add(-time.Hour), run.Scenario.From.Add(2*time.Hour)
				a.rebuild(r, in)
			}
			a.same(b)
			a.agrees()
		})
	}
}

// Nobody turned on what leaves by the LANs of S06. All that the Internet answers there is missing, and the answer says so: what, where and when.
func TestAnAnswerWithoutWhatTheInternetSends(t *testing.T) {
	t.Parallel()
	run := scenario(t, "case-lans-mute")
	s := run.Network.Settings
	w := collected(t, run, s)
	w.deliver(0)
	clock := new(model.TestClock)
	clock.Set(run.Scenario.From.Add(time.Hour))
	q := query.New(query.Options{Pool: w.db, Settings: fake.Settings{S: s}, Clock: clock, Limits: func() query.Limits {
		return query.Limits{Timeout: time.Minute, Memory: 16 << 30, ReadRecords: 1e10, AtOnce: 8, PerAccount: 8, Cores: 8, ExportRows: 1e6, ExportSize: 1 << 30}
	}})
	who := model.Viewer{Key: "account:1", Account: 1, Name: "Example Admin", Role: model.Admin}
	for site, of := range map[string][]model.Term{"S06": {{Field: "site", Values: []string{listed([]uint32{numbered(s, "S06")})}}}, "all": nil} {
		a, err := q.Query(t.Context(), who, model.Query{Kind: "total", View: "counted", Measure: "bytes", Selection: of, Time: model.TimeRange{From: run.Scenario.From.Add(2 * time.Minute), To: run.Scenario.From.Add(22 * time.Minute)}})
		must(t, err)
		notes := strings.Join(a.Info.Coverage.Notes, "\n")
		if c := a.Info.Coverage; c.Status != "incomplete" || !strings.Contains(notes, "What S06 got from the Internet by s06-wan-r01 from December 14, 10:02 to 10:22 is missing") {
			t.Errorf("%s: %s, %q", site, c.Status, notes)
		}
	}
	// Also of the first minute, in which nothing was reported yet.
	if got := w.text("SELECT toString(groupUniqArray(share)) AS n FROM coverage_1m FINAL WHERE direction = 2 AND site = " + listed([]uint32{numbered(s, "S06")}) + " AND time >= '2026-12-14 10:00:00' AND time < '2026-12-14 10:24:00'"); got != "[0]" {
		t.Errorf("the coverage of S06 is %s", got)
	}
}

// The index of the line went to another interface at noon. While the records of the morning came, the settings said that the line is measured where
// traffic leaves, and people took that back later. A rebuild of a range that only one of the two records of a packet has counts the packet once all
// the same, whatever the settings say of the interface that has the index now.
func TestAnIndexOfTwoInterfaces(t *testing.T) {
	t.Parallel()
	for name, since := range map[string]string{"which is measured as traffic arrives": "", "which is measured where it leaves": model.MeasuredLeaving} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, w := newBench(), empty(t, model.SystemClock{})
			noon := b.at.Add(2 * time.Hour)
			b.settings.Interfaces[0].Indexes = []model.IndexPeriod{{Index: 1, To: &noon}}
			b.settings.Interfaces = append(b.settings.Interfaces, model.Interface{ID: 503, Router: 301, Name: "Te0/0/9", Role: model.RoleFirewall, Measured: since, Indexes: []model.IndexPeriod{{Index: 1, From: noon}}})
			b.settings.Ranges = append(b.settings.Ranges, model.Range{Number: 1009, Prefix: netip.MustParsePrefix("198.51.100.7/32"), Site: 101, Scope: model.ScopeRegisteredRaw, Class: model.ClassInternal})
			arrived, left := b.flow(301, model.RoleFirewall, model.Extra), b.flow(301, model.RoleFirewall, model.Counted) // by the settings of then
			left.Leaving, arrived.Dst = true, netip.MustParseAddr("198.51.100.7")
			for _, f := range []*model.Flow{&arrived, &left} {
				f.Src, f.SrcFacts = netip.MustParseAddr("203.0.113.9"), model.Facts{Range: model.RangeInternet, Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet}
			}
			w.waiting, w.number = []*spool.Batch{{Number: 1, Collector: 1, Flows: []model.Flow{arrived, left}}}, 1
			w.deliver(0)
			w.rebuild(w.rebuilder(testdb.Postgres(t), b.settings, &flod{world: w, version: 3}), settings.RoleRebuild{Rebuild: apitypes.Rebuild{Kind: "range", Id: 1009, From: b.at.Add(-time.Hour), To: b.at.Add(time.Hour)}})
			if got := w.text("SELECT toString(groupArray((leaving, mark))) AS n FROM (SELECT * FROM flow ORDER BY leaving)"); got != "[(0,1),(1,4)]" {
				t.Errorf("(leaving, mark): %s", got)
			}
		})
	}
}
