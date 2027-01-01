package api

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestWhatFloProposes has each row of the table in the design.
func TestWhatFloProposes(t *testing.T) {
	for name, x := range map[string]struct {
		role       model.Role
		leaving    bool // what flo is told
		by         meteredBy
		undirected bool
		want       apitypes.Measured
	}{
		"only as it leaves":                         {model.RoleWAN, false, meteredBy{0, 100}, false, "leaving"},
		"only as it leaves, as flo is told":         {model.RoleWAN, true, meteredBy{0, 100}, false, ""},
		"too few":                                   {model.RoleWAN, false, meteredBy{0, 99}, false, ""},
		"only as it arrives":                        {model.RoleTunnel, true, meteredBy{100, 0}, false, "arriving"},
		"only as it arrives, as flo is told":        {model.RoleTunnel, false, meteredBy{100, 0}, false, ""},
		"both":                                      {model.RoleFirewall, false, meteredBy{1, 1000}, false, ""},
		"both, and flo is told where it leaves":     {model.RoleFirewall, true, meteredBy{1000, 1}, false, ""},
		"the records do not say their direction":    {model.RoleWAN, true, meteredBy{1000, 0}, true, ""},
		"only some of them do not":                  {model.RoleWAN, false, meteredBy{0, 1000}, true, "leaving"},
		"a LAN":                                     {model.RoleHosts, false, meteredBy{0, 1000}, false, ""},
		"a LAN that is told where traffic leaves":   {model.RoleHosts, true, meteredBy{1000, 0}, false, ""},
		"a cloud":                                   {model.RoleCloud, false, meteredBy{0, 1000}, false, ""},
		"a cloud that is told where traffic leaves": {model.RoleCloud, true, meteredBy{1000, 0}, false, "arriving"},
		"no traffic is meant to come":               {model.RoleUnused, false, meteredBy{0, 1000}, false, ""}, // it counts in no total either way
		"none, and it is told where traffic leaves": {model.RoleUnused, true, meteredBy{1000, 0}, false, ""},
		"no role":                                   {model.RoleNotSet, false, meteredBy{0, 1000}, false, ""},
	} {
		i := model.Interface{Role: x.role}
		if x.leaving {
			i.Measured = model.MeasuredLeaving
		}
		how, why := proposal(&i, &x.by, x.undirected)
		if how != x.want || (how == "") != (why == "") {
			t.Errorf("%s: flo proposes %q, because %q. want %q", name, how, why, x.want)
		}
	}
}

// leaves makes the records of what came in by the WAN of a site records of leaving traffic, and as many of them as a proposal needs.
func (w *world) leaves(code string, minutes int) {
	at := w.clock.Now().Add(-time.Duration(minutes) * time.Minute).Unix()
	w.sql("INSERT INTO flow SELECT * REPLACE (toUInt8(1) AS leaving, toUInt8(4) AS mark, toDateTime(%d, 'UTC') AS time) FROM flow ARRAY JOIN range(100) AS n WHERE router = %d AND in_if = 2 LIMIT 100", at, w.router[code])
	w.sql("ALTER TABLE flow DELETE WHERE router = %d AND in_if = 2 AND leaving = 0", w.router[code])
}

// withProposal is a world in which flo has one proposal, for the WAN of S01.
func withProposal(t *testing.T) *world {
	w := newWorld(t)
	w.carry(append(usual, flow{"203.0.113.9", "198.18.1.10", "S01 wan", 443, 500}, flow{"203.0.113.9", "198.18.2.10", "S02 wan", 443, 500})...)
	w.leaves("S01", 30)
	w.leaves("S02", 70) // longer ago than an hour
	return w
}

// open holds the proposals against what they should be.
func (w *world) open(what, path string, want ...string) {
	w.t.Helper()
	var got []string
	l := made[listOf[apitypes.MeasuredProposal]](w.bench, w.admin, "GET", "/interfaces/proposals"+path, nil)
	for _, p := range l.Items {
		got = append(got, fmt.Sprintf("%s %s %s %d %d", p.Router.Name, p.Interface.Name, p.Propose, p.Arriving, p.Leaving))
	}
	if !slices.Equal(got, want) || l.Total != int64(len(want)) {
		w.t.Errorf("%s: %q, want %q", what, got, want)
	}
}

const oneProposal = "S01-r01 Te2 leaving 0 100"

// TestAProposalThatIsTurnedDown stays away until the interface has another role.
func TestAProposalThatIsTurnedDown(t *testing.T) {
	w := withProposal(t)
	w.open("all", "", oneProposal)
	w.open("of its router", "?router="+text(w.router["S01"]), oneProposal)
	w.open("of another router", "?router="+text(w.router["S02"]))
	wan, version := w.ports["S01 wan"], w.store.Current().Version
	no := apitypes.MeasuredChange{Interfaces: []int64{wan}, Measured: "leaving", Dismiss: true}
	if e := made[apitypes.Effect](w.bench, w.admin, "POST", "/interfaces/measured?dry_run=true", no); !strings.Contains(e.Summary, "Turned down for 1 interface.") {
		t.Errorf("%+v", e)
	}
	w.open("a look at what it would do", "", oneProposal)
	made[apitypes.Effect](w.bench, w.admin, "POST", "/interfaces/measured", no)
	w.open("turned down", "")
	if w.store.Current().Version != version {
		t.Error("turning it down changed the settings")
	}
	for _, x := range []struct {
		role apitypes.InterfaceRole
		want []string
	}{{"tunnel", []string{oneProposal}}, {"wan", nil}} { // the last one is the role of then
		made[apitypes.Effect](w.bench, w.admin, "POST", "/interfaces/roles", apitypes.RoleChange{Interfaces: []int64{wan}, Role: x.role})
		w.open("with the role "+string(x.role), "", x.want...)
	}
}

// TestACloudIsMeasuredAsTrafficArrives: flo proposes nothing else for it, as Check advises against it. So First week asks for the monitor with input.
func TestACloudIsMeasuredAsTrafficArrives(t *testing.T) {
	w := withProposal(t)
	cloud := []int64{w.ports["S01 wan"]}
	deaf := func() bool {
		t.Helper()
		m, err := w.s.metered(t.Context(), own, 0)
		must(t, err)
		return m.deaf[uint32(w.router["S01"])]
	}
	if deaf() {
		t.Error("a line to the WAN counts as a LAN that is not measured as traffic arrives")
	}
	made[apitypes.Effect](w.bench, w.admin, "POST", "/interfaces/roles", apitypes.RoleChange{Interfaces: cloud, Role: "cloud"})
	w.open("a cloud", "")
	if !deaf() {
		t.Error("nothing of the cloud is measured as it arrives, and flo does not say so")
	}
	leaving := apitypes.MeasuredChange{Interfaces: cloud, Measured: "leaving"}
	if e := made[apitypes.Effect](w.bench, w.admin, "POST", "/interfaces/measured?dry_run=true", leaving); !strings.Contains(strings.Join(e.Warnings, " "), "Measure such an interface as traffic arrives.") {
		t.Errorf("%q", e.Warnings)
	}
	made[apitypes.Effect](w.bench, w.admin, "POST", "/interfaces/measured", leaving)
	if deaf() {
		t.Error("an admin said that it is measured where traffic leaves, and so it is")
	}
}

// TestTheProposalsAreAskedOnce: First week asks for the checks and for the proposals, and both read all flow records of an hour.
func TestTheProposalsAreAskedOnce(t *testing.T) {
	w := withProposal(t)
	w.clock.Set(w.clock.Now().Truncate(time.Minute))
	for _, path := range []string{"/routers/checks", "/interfaces/proposals", "/routers/checks"} {
		made[map[string]any](w.bench, w.admin, "GET", path, nil)
		w.clock.Add(time.Second)
	}
	must(t, chdb.Exec(t.Context(), w.flows, "SYSTEM FLUSH LOGS query_log"))
	n, err := chdb.Number(t.Context(), w.flows, "SELECT count() AS n FROM system.query_log WHERE current_database = currentDatabase() AND type = 'QueryFinish' AND query LIKE '%countIf(leaving = 0)%' AND query NOT LIKE '%query_log%'")
	must(t, err)
	if n != 1 {
		t.Errorf("three requests within a minute asked the flow records %d times", n)
	}
}

// TestAConfirmedProposal is one line in the audit for each request, however many interfaces it names.
func TestAConfirmedProposal(t *testing.T) {
	w := withProposal(t)
	lines := func() (n int) {
		t.Helper()
		must(t, w.db.QueryRow(t.Context(), "SELECT count(*) FROM audit").Scan(&n))
		return n
	}
	wan, before := w.ports["S01 wan"], lines()
	yes := apitypes.MeasuredChange{Interfaces: []int64{wan, w.ports["DC1 wan"], wan}, Measured: "leaving"}
	made[apitypes.Effect](w.bench, w.admin, "POST", "/interfaces/measured", yes)
	if n := lines() - before; n != 1 {
		t.Errorf("one request is %d lines in the audit", n)
	}
	var was, is string
	must(t, w.db.QueryRow(t.Context(), "SELECT coalesce(before->>'measured', ''), after->>'measured' FROM audit ORDER BY id DESC LIMIT 1").Scan(&was, &is))
	if was != "arriving" || is != "leaving" {
		t.Errorf("the audit says that it was measured %q, and is %q", was, is)
	}
	w.open("confirmed", "")
	if e := made[apitypes.Effect](w.bench, w.admin, "POST", "/interfaces/measured", yes); e.Summary != "Nothing changes." || lines()-before != 1 {
		t.Errorf("a second time: %+v", e)
	}
	w.wants(w.admin, "POST", "/interfaces/measured", apitypes.MeasuredChange{Interfaces: []int64{wan, 999_999}, Measured: "arriving"}, 404, "not_found")
	for _, i := range w.store.Current().Interfaces {
		if want := int64(i.ID) == wan || int64(i.ID) == w.ports["DC1 wan"]; i.Leaving() != want {
			t.Errorf("%s of %d is measured where traffic leaves: %v", i.Name, i.Router, i.Leaving())
		}
	}
}

// TestAnIndexThatTwoInterfacesHad: the records of this hour can be of either, so flo proposes nothing for it.
func TestAnIndexThatTwoInterfacesHad(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	half := now.Add(-30 * time.Minute)
	long := now.AddDate(0, -1, 0)
	s := &model.Settings{Interfaces: []model.Interface{
		{ID: 501, Router: 301, Indexes: []model.IndexPeriod{{Index: 1, From: long, To: &half}, {Index: 7, From: half}}},
		{ID: 502, Router: 301, Indexes: []model.IndexPeriod{{Index: 7, From: long, To: &half}}},
		{ID: 503, Router: 301, Indexes: []model.IndexPeriod{{Index: 9, From: long, To: &long}}},
	}}
	of := holders(s, now.Add(-time.Hour), now)
	if x, there := of[port{301, 7}]; !there || x != nil {
		t.Errorf("the index 7 is of %+v", x)
	}
	if x := of[port{301, 1}]; x == nil || x.ID != 501 {
		t.Errorf("the index 1 is of %+v", x)
	}
	if _, there := of[port{301, 9}]; there {
		t.Error("an interface has an index that it had long ago")
	}
}
