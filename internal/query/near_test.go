package query

import (
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// between makes one transfer of a minute, by the web.
func between(s *model.Settings, src, dst string, from time.Time, bytes uint64) talk {
	return talk{src: hostOf(s, ip(src)), dst: hostOf(s, ip(dst)), sport: 40000, dport: 443, proto: 6, app: web, bytes: bytes, packets: 1 + bytes/1000, from: from.UnixMilli(), to: from.Add(time.Minute).UnixMilli(), started: model.BySource}
}

func hasNote(a *model.Answer, text string) bool {
	return strings.Contains(strings.Join(a.Info.Coverage.Notes, " "), text)
}

// TestAHostInANewRange: 203.0.113.64/28 is registered at 11:00. host_5m has nothing of its hosts from before.
func TestAHostInANewRange(t *testing.T) {
	p, s := database(t), settings()
	old := between(s, "198.18.1.10", "203.0.113.70", at(9, 0), 1000)
	s.Ranges = append(s.Ranges, model.Range{Number: 1600, Prefix: prefix("203.0.113.64/28"), Parent: model.RangeInternet, Since: at(11, 0), Site: dc1, Scope: model.ScopeRegisteredRaw, Class: model.ClassInternal})
	store(t, p, counted([]talk{old, between(s, "198.18.1.10", "203.0.113.70", at(13, 0), 50)}))
	healthy(t, p, at(7, 0), at(15, 0), nil)
	in := model.Query{View: "counted", Kind: "total", Selection: []model.Term{is("host", "203.0.113.70")}, Time: model.TimeRange{From: at(8, 0), To: at(14, 0)}}
	if a := ask(t, querier(p, s), in); both(a.Total) != [2]uint64{1050, 0} || !hasNote(a, "by their addresses") {
		t.Errorf("%v from %s, notes %q", both(a.Total), a.Info.Resolution, a.Info.Coverage.Notes)
	}
	in.Kind, in.GroupBy = "ranking", []string{"near.host"}
	if a := ask(t, querier(p, s), in); len(a.Rows) != 1 || both(a.Rows[0]) != [2]uint64{1050, 0} {
		t.Errorf("%+v", a.Rows)
	}
	in.Time.From = at(12, 0)
	if a := ask(t, querier(p, s), in); both(a.Total) != [2]uint64{50, 0} || a.Info.Resolution != "5-minutes" {
		t.Errorf("%v from %s", both(a.Total), a.Info.Resolution)
	}
}

// TestEnterpriseSince: only what the settings are sure of comes from host_5m.
func TestEnterpriseSince(t *testing.T) {
	s := settings()
	ended := at(12, 0)
	add := func(n uint32, p string, since time.Time, ended *time.Time) {
		s.Ranges = append(s.Ranges, model.Range{Number: n, Prefix: prefix(p), Since: since, Ended: ended, Site: dc1, Scope: model.ScopeRegisteredRaw, Class: model.ClassInternal})
	}
	add(1600, "203.0.113.64/28", at(9, 0), nil)
	add(1601, "203.0.113.72/29", at(11, 0), nil)    // inside one that was there
	add(1602, "203.0.113.128/28", at(8, 0), &ended) // what it was is not known
	add(1603, "203.0.113.128/27", at(10, 0), nil)
	add(1604, "198.18.1.8/29", at(11, 0), nil) // private space was always ours
	ix := newIndex(s)
	for a, want := range map[string]time.Time{"203.0.113.65": at(9, 0), "203.0.113.73": at(9, 0), "203.0.113.130": at(12, 0), "203.0.113.150": at(10, 0), "198.18.1.10": {}, "10.1.1.1": {}} {
		if got := ix.enterpriseSince(ip(a)); got != max(want.UnixMilli(), 0) {
			t.Errorf("%s since %v, want %v", a, time.UnixMilli(got).UTC(), want)
		}
	}
	// The records of the time before have expired: the period begins later, and says so.
	q := &question{ix: ix, family: hosts5m, zone: time.UTC, terms: []term{{field: "host", addrs: parsedHosts("203.0.113.65")}}}
	q.renumber(at(1, 0).UnixMilli())
	p := q.plan(&kept{since: map[string]int64{"flow": at(6, 0).UnixMilli()}}, at(1, 0), at(14, 0))
	if p.from != at(6, 0).UnixMilli() || !strings.Contains(strings.Join(p.notes, " "), "The period begins at December 26, 06:00") {
		t.Errorf("from %v, notes %q", time.UnixMilli(p.from).UTC(), p.notes)
	}
}

// TestOnlyBetween: with <->, one end cannot stand for both sides.
func TestOnlyBetween(t *testing.T) {
	p, s := database(t), settings()
	store(t, p, counted([]talk{between(s, "198.18.1.10", "198.18.1.11", at(13, 0), 1000), between(s, "198.18.1.10", "203.0.113.200", at(13, 0), 7), between(s, "198.18.2.10", "198.18.1.10", at(13, 0), 300)}))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	for text, want := range map[string][2]uint64{"198.18.1.10 <-> 198.18.1.0/24": {0, 1000}, "S01 <-> S01": {0, 1000}, "S01 <-> S02": {300, 0}, "S02 <-> 198.18.1.10": {0, 300}, "S01 <-> 198.18.1.8/29": {0, 1000}} {
		if a := ask(t, querier(p, s), model.Query{View: "counted", Kind: "total", Search: text, Time: lastHours(6)}); both(a.Total) != want {
			t.Errorf("%s: %v, want %v", text, both(a.Total), want)
		}
	}
}

// TestTheRecordsBehindOut: what arrives and leaves by chosen interfaces is in and out in a chart. The list behind each
// direction has it.
func TestTheRecordsBehindOut(t *testing.T) {
	p, s := database(t), settings()
	f := between(s, "198.18.1.10", "198.18.2.10", at(13, 0), 1000).flows()[1]
	f.Router, f.InIf, f.OutIf, f.InRole = hub, 1, 1, model.RoleWAN
	g := between(s, "198.18.1.10", "198.18.200.5", at(13, 5), 500).flows()[0] // from the hosts to the WAN of S01
	store(t, p, []model.Flow{f, g})
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	for name, c := range map[string]struct {
		terms []model.Term
		want  map[apitypes.QueryDirection]uint64
	}{
		"a hub":          {[]model.Term{is("router", "311")}, map[apitypes.QueryDirection]uint64{"in": 1000, "out": 1000, "both": 2000}},
		"two interfaces": {[]model.Term{is("interface", "3011", "3012")}, map[apitypes.QueryDirection]uint64{"in": 500, "out": 500, "both": 1000}},
		"a WAN line":     {[]model.Term{is("interface", "3011")}, map[apitypes.QueryDirection]uint64{"in": 0, "out": 500, "both": 500}},
	} {
		for dir, want := range c.want {
			a := ask(t, q, model.Query{View: "interface", Kind: "total", Direction: dir, Selection: c.terms, Time: lastHours(6)})
			page, err := q.Flows(t.Context(), operator, model.FlowQuery{View: "interface", Direction: apitypes.FlowQueryDirection(dir), Selection: c.terms, Time: lastHours(6)})
			if err != nil {
				t.Fatal(err)
			}
			if got := both(a.Total); got[0]+got[1] != want || len(page.Items) != map[bool]int{true: 1}[want > 0] {
				t.Errorf("%s %s: %v and %d records, want %d", name, dir, got, len(page.Items), want)
			}
		}
	}
}

// TestTheRouterThatSawTheMost: only what a router saw in the period says which of several routers in a row is asked.
func TestTheRouterThatSawTheMost(t *testing.T) {
	p, s := database(t), settings()
	first := between(s, "198.18.1.10", "198.18.200.5", at(12, 50), 1_000_000)
	first.to = at(13, 0).UnixMilli() // it ends as the period begins
	long := first
	long.sport, long.to = 40001, at(13, 0).UnixMilli()+1000 // a second of it, about 1,664 bytes, is in the period
	then := between(s, "198.18.1.10", "198.18.200.5", at(13, 10), 1000)
	more := then
	more.sport, more.bytes = 40001, 5000
	store(t, p, []model.Flow{first.flows()[0], long.flows()[0], then.flows()[1], more.flows()[1]})
	healthy(t, p, at(8, 0), at(15, 0), nil)
	a := ask(t, querier(p, s), model.Query{View: "interface", Kind: "total", Selection: []model.Term{is("router", "301", "311")}, Time: model.TimeRange{From: at(13, 0), To: at(14, 0)}})
	if both(a.Total) != [2]uint64{6000, 0} {
		t.Errorf("%v, and the hub saw 6000 arrive", both(a.Total))
	}
}
