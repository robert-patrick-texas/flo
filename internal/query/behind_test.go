package query

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

const vpnEast, rangeVPN = 210, 1020

// withVPN adds VPN-EAST, whose people come in through the firewall of DC1. It has no router.
func withVPN() *model.Settings {
	s := settings()
	s.Sites = append(s.Sites, model.Site{ID: vpnEast, Code: "VPN-EAST", Name: "Example VPN", Region: east, Kind: model.FieldSite, Behind: dc1})
	s.Ranges = append(s.Ranges, model.Range{Number: rangeVPN, Prefix: prefix("198.18.77.0/24"), Parent: model.RangeUnassigned, Since: begin.AddDate(-1, 0, 0), Site: vpnEast, Scope: model.ScopePrivate, Class: model.ClassInternal})
	return s
}

// TestASiteBehindAFirewall: the router of DC1 that faces the firewall counts what VPN-EAST sends. Only its silence takes something from the
// answer: from 12:10 to 12:40 it is silent, and from 13:10 to 13:20 the hub is.
func TestASiteBehindAFirewall(t *testing.T) {
	p, s := database(t), withVPN()
	quiet, hubQuiet := during(at(12, 10), at(12, 40)), during(at(13, 10), at(13, 20))
	var list []model.Flow
	for m := at(12, 0); m.Before(at(14, 0)); m = m.Add(time.Minute) {
		if quiet(m) {
			continue
		}
		x := between(s, "198.18.77.10", "198.18.200.5", m, 6000)
		x.to = x.from + 1000
		f := x.flows()[0] // of the hub, by its interface to the WAN
		f.InIf, f.InRole, f.Mark = 3, model.RoleRouter, model.Kept
		in := f
		in.Router, in.InIf, in.OutIf, in.InRole, in.Mark = inside, 2, 1, model.RoleFirewall, model.Counted
		list = append(list, in, f)
	}
	store(t, p, list)
	healthy(t, p, at(8, 0), at(12, 0), nil)
	var cov, health, ran []string
	for m := at(12, 0); m.Before(at(15, 0)); m = m.Add(time.Minute) {
		ran = append(ran, row(m.Unix(), 1))
		share := 1.0
		if quiet(m) {
			share = 0
		}
		cov = append(cov, row(m.Unix(), vpnEast, uint8(model.Out), 1, 1, 1, share), row(m.Unix(), vpnEast, uint8(model.In), 1, 2, 2, 1))
		health = append(health, row(m.Unix(), inside, dc1, 1, !quiet(m), 100, 1), row(m.Unix(), hub, dc1, 1, !hubQuiet(m), 100, 1), row(m.Unix(), r01, s01, 1, true, 100, 1))
	}
	load(t, p, "collector_1m", "time UInt32, collector UInt16", ran)
	load(t, p, "coverage_1m", "time UInt32, site UInt32, direction UInt8, collector UInt16, expected UInt16, reporting UInt16, share Float32", cov)
	load(t, p, "router_1m", "time UInt32, router UInt32, site UInt32, collector UInt16, reporting Bool, records UInt64, sampling UInt32", health)
	q := querier(p, s)
	out := func(from, to time.Time) *model.Answer {
		return ask(t, q, model.Query{View: "counted", Kind: "total", Direction: "out", Selection: []model.Term{is("site", fmt.Sprint(vpnEast))}, Time: model.TimeRange{From: from, To: to}})
	}
	a := out(at(12, 0), at(13, 0))
	if c := a.Info.Coverage; both(a.Total)[1]+both(a.Total)[0] != 30*6000 || c.Status != "incomplete" || len(c.Silent) != 1 || c.Silent[0].Router.Name != "dc1-inside-r01" || !hasNote(a, "What VPN-EAST sent from December 26, 12:10 to 12:40 is missing.") {
		t.Errorf("%v with %+v", both(a.Total), c)
	}
	if hasNote(a, "no router of flo counts") {
		t.Errorf("a router counts it: %q", a.Info.Coverage.Notes)
	}
	if c := out(at(13, 0), at(14, 0)).Info.Coverage; c.Status != "complete" || len(c.Silent) != 0 { // the hub counts nothing of VPN-EAST
		t.Errorf("while the hub was silent: %+v", c)
	}
}

// TestWhyAFirewallRecordCounts: the reason names the site, and says what a person can do.
func TestWhyAFirewallRecordCounts(t *testing.T) {
	ix := newIndex(withVPN())
	for _, x := range []struct {
		site, router uint32
		mark         model.Mark
		want         string
	}{
		{vpnEast, inside, model.Counted, "the firewall that the site of its source lies behind"},
		{vpnEast, inside, model.Kept, "or nobody had said yet where VPN-EAST lies"},
		{vpnEast, r05, model.Kept, "a site that does not lie behind this firewall"},
		{s01, inside, model.Kept, "a site that does not lie behind this firewall"},
	} {
		f := model.Flow{Record: model.Record{Router: x.router, Bytes: 1000, Packets: 1}, SrcFacts: model.Facts{Site: x.site, Scope: model.ScopePrivate}, InRole: model.RoleFirewall, Mark: x.mark}
		if got := ix.whyMark(&f); !strings.Contains(got, x.want) {
			t.Errorf("%s from site %d at router %d: %s", x.mark, x.site, x.router, got)
		}
	}
	if got := ix.whoLiesBehind(dc1); got != " Behind it: VPN-EAST." {
		t.Errorf("behind DC1: %q", got)
	}
	if got := ix.whoLiesBehind(s05); !strings.Contains(got, "No site") {
		t.Errorf("behind S05: %q", got)
	}
}
