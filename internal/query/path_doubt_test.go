package query

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const r03 = 303

// twoRouters is the test network with a second router at S01: s01-wan-r02.
func twoRouters() *model.Settings {
	s := linked()
	s.Routers = append(s.Routers, model.Router{ID: r03, Name: "s01-wan-r02", Site: s01})
	for _, x := range []model.Interface{line(3031, r03, "Te0/0/0", model.RoleWAN), line(3032, r03, "Te0/0/1", model.RoleHosts)} {
		x.Addresses = append(x.Addresses, addressOf(x.ID))
		s.Interfaces = append(s.Interfaces, x)
	}
	return s
}

// quietly stores the health of all routers from 9:00 to 15:00. Some are silent in some minutes.
func quietly(t *testing.T, p *chpool.Pool, silent func(router uint32, m time.Time) bool) {
	t.Helper()
	for r, site := range map[uint32]uint32{r01: s01, r03: s01, r02: s02, hub: dc1, inside: dc1, edge: dc1} {
		routerRows(t, p, r, site, at(9, 0), at(15, 0), func(m time.Time) bool { return silent(r, m) })
	}
}

func timeout(t *testing.T, p *chpool.Pool, router uint32, long time.Duration) {
	t.Helper()
	load(t, p, "router_state", "router UInt32, domain UInt32, collector UInt16, time UInt32, state String", []string{
		row(router, 0, 1, now.Unix(), fmt.Sprintf(`{"active_ms":%d,"last":%q}`, long.Milliseconds(), now.UTC().Format(time.RFC3339))),
		row(router, 7, 1, now.Unix(), fmt.Sprintf(`{"active_ms":7200000,"last":%q}`, now.Add(-6*time.Hour).UTC().Format(time.RFC3339)))}) // a source that it left
}

// compared asks for the path between S01 and DC1, and for the pairs of sites that differ. It gives differ in words, and the pairs.
func compared(t *testing.T, q *Querier, when model.TimeRange) (*apitypes.PathAnswer, string, []apitypes.PathDifference) {
	t.Helper()
	a := trace(t, q, apitypes.PathQuery{Near: "site/101", Far: "site/201", Time: when})
	d, err := q.PathDifferences(t.Context(), reader, model.Focus{Time: when})
	if err != nil {
		t.Fatal(err)
	}
	if a.Differ == nil {
		return a, "not known", d.Items
	}
	return a, map[bool]string{true: "yes", false: "no"}[*a.Differ], d.Items
}

// TestBothRoutersOnBothWays: S01 has two routers, and both are on both ways. The amounts say whether the two ways take different ones.
func TestBothRoutersOnBothWays(t *testing.T) {
	for _, c := range []struct {
		name    string
		out, in [2]uint64 // by s01-wan-r01 and by s01-wan-r02
		differ  string
		only    [2][]string
	}{
		{"most out by one, and most back by the other", [2]uint64{930, 70}, [2]uint64{70, 930}, "yes", [2][]string{{"s01-wan-r01"}, {"s01-wan-r02"}}},
		{"less so", [2]uint64{270, 730}, [2]uint64{860, 140}, "yes", [2][]string{{"s01-wan-r02"}, nil}},
		{"a little back by the other one", [2]uint64{0, 1000}, [2]uint64{53, 947}, "no", [2][]string{}},
		{"shared in both ways", [2]uint64{600, 400}, [2]uint64{450, 550}, "no", [2][]string{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, s := database(t), twoRouters()
			var flows []model.Flow
			for m := at(10, 0); m.Before(at(11, 0)); m = m.Add(time.Minute) {
				for i, pc := range []string{"198.18.1.10", "198.18.1.11"} {
					for _, x := range slices.Concat(nextHops(between(s, pc, "198.18.200.5", m, c.out[i]).flows()), nextHops(between(s, "198.18.200.5", pc, m, c.in[i]).flows())) {
						if x.Router == r01 && i == 1 {
							x.Router = r03
						}
						if x.Bytes > 0 {
							flows = append(flows, x)
						}
					}
				}
			}
			store(t, p, flows)
			quietly(t, p, func(uint32, time.Time) bool { return false })
			a, differ, pairs := compared(t, querier(p, s), model.TimeRange{From: at(10, 0), To: at(11, 0)})
			if differ != c.differ || (len(pairs) == 1) != (differ == "yes") || !slices.Equal(onlyThere(a.Out), c.only[0]) || !slices.Equal(onlyThere(a.In), c.only[1]) {
				t.Errorf("%s, want %s. Pairs: %+v\nout %q, only %q\nin %q, only %q", differ, c.differ, pairs, hops(a.Out), onlyThere(a.Out), hops(a.In), onlyThere(a.In))
			}
			if len(pairs) == 1 && (pairs[0].Out[0].Name == pairs[0].In[len(pairs[0].In)-1].Name && len(pairs[0].Out) == len(pairs[0].In)) {
				t.Errorf("the pair does not show what differs: %+v", pairs[0])
			}
		})
	}
}

func onlyThere(w apitypes.PathWay) (out []string) {
	for _, h := range w.Hops {
		if h.Only {
			out = append(out, h.Router.Name)
		}
	}
	return out
}

// TestDifferWithSilentRouters: what a silent router did not say makes no difference between two ways, and does not make them the same.
func TestDifferWithSilentRouters(t *testing.T) {
	when := model.TimeRange{From: at(10, 0), To: at(12, 0)}
	minutes := func(fill func(m time.Time) []model.Flow) (flows []model.Flow) {
		for m := at(10, 0); m.Before(at(12, 0)); m = m.Add(time.Minute) {
			flows = append(flows, fill(m)...)
		}
		return flows
	}
	talkAt := func(s *model.Settings, src, dst string, m time.Time) []model.Flow {
		x := between(s, src, dst, m, 6000)
		x.to = x.from + 40_000
		return nextHops(x.flows())
	}
	const pc, server = "198.18.1.10", "198.18.200.5"
	for _, c := range []struct {
		name    string
		silent  func(router uint32, m time.Time) bool
		flows   func(s *model.Settings, m time.Time) []model.Flow
		differ  string
		pairs   int
		out, in []string
	}{
		{"the answers come only while the hub is silent", func(r uint32, m time.Time) bool { return r == hub && !m.Before(at(11, 0)) }, func(s *model.Settings, m time.Time) []model.Flow {
			if m.Before(at(11, 0)) {
				return talkAt(s, pc, server, m)
			}
			return slices.Concat(talkAt(s, pc, server, m)[:1], talkAt(s, server, pc, m)[1:])
		}, "not known", 0, nil, nil},
		{"two routers of a site, one for each way, and both silent", func(r uint32, _ time.Time) bool { return r == r01 || r == r03 }, func(s *model.Settings, m time.Time) []model.Flow {
			return slices.Concat(talkAt(s, pc, server, m)[1:], talkAt(s, server, pc, m)[:1])
		}, "not known", 0, nil, nil},
		{"a silence of one minute hides no route", func(r uint32, m time.Time) bool { return (r == hub || r == r03) && m.Equal(at(11, 0)) }, func(s *model.Settings, m time.Time) []model.Flow {
			back := talkAt(s, server, pc, m)
			back[1].Router = r03
			return slices.Concat(talkAt(s, pc, server, m), back)
		}, "yes", 1, []string{"s01-wan-r01"}, []string{"s01-wan-r02"}},
		{"nor does it hide that both are the same", func(r uint32, m time.Time) bool { return r == r03 && m.Equal(at(11, 0)) }, func(s *model.Settings, m time.Time) []model.Flow {
			return slices.Concat(talkAt(s, pc, server, m), talkAt(s, server, pc, m))
		}, "no", 0, nil, nil},
		{"a tunnel by a second router passes it both ways, beside a large backup", func(r uint32, m time.Time) bool { return r == r03 && m.Equal(at(11, 0)) }, func(s *model.Settings, m time.Time) []model.Flow {
			there, back, large := talkAt(s, pc, server, m), talkAt(s, server, pc, m), talkAt(s, server, "198.18.1.11", m)
			there[0].Router, back[1].Router = r03, r03
			for i := range large {
				large[i].Bytes *= 200
			}
			return slices.Concat(there, back, talkAt(s, "198.18.1.11", server, m), large)
		}, "no", 0, nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, s := database(t), twoRouters()
			store(t, p, minutes(func(m time.Time) []model.Flow { return c.flows(s, m) }))
			quietly(t, p, c.silent)
			a, differ, pairs := compared(t, querier(p, s), when)
			if differ != c.differ || len(pairs) != c.pairs || !slices.Equal(onlyThere(a.Out), c.out) || !slices.Equal(onlyThere(a.In), c.in) || a.Info.Coverage.Status != "incomplete" {
				t.Errorf("%s, want %s. Pairs: %+v\nout %q, only %q\nin %q, only %q\n%+v", differ, c.differ, pairs, hops(a.Out), onlyThere(a.Out), hops(a.In), onlyThere(a.In), a.Info.Coverage)
			}
		})
	}
}

// TestABlindHubOnTheWay: S01 and S02 send to each other straight. The hub does not report all that arrives, so it can have been on one way.
func TestABlindHubOnTheWay(t *testing.T) {
	p, s := database(t), linked()
	var flows []model.Flow
	for m := at(10, 0); m.Before(at(11, 0)); m = m.Add(time.Minute) {
		flows = slices.Concat(flows, nextHops(between(s, "198.18.1.10", "198.18.2.10", m, 6000).flows()), nextHops(between(s, "198.18.2.10", "198.18.1.10", m, 6000).flows()))
	}
	store(t, p, flows)
	healthy(t, p, at(9, 0), at(15, 0), nil)
	ask := func() *apitypes.PathAnswer {
		return trace(t, querier(p, s), apitypes.PathQuery{Near: "site/101", Far: "site/102", Time: model.TimeRange{From: at(10, 0), To: at(11, 0)}})
	}
	if a := ask(); a.Differ == nil || *a.Differ {
		t.Errorf("differ %v, %q and %q", a.Differ, hops(a.Out), hops(a.In))
	}
	load(t, p, "router_1m", "time UInt32, router UInt32, site UInt32, collector UInt16, reporting Bool, records UInt64, sampling UInt32, unmetered Bool", []string{row(at(10, 30).Unix(), hub, dc1, 1, true, 100, 1, true)})
	if a := ask(); a.Differ != nil || !strings.Contains(strings.Join(a.Info.Coverage.Notes, " "), "Not every interface of dc1-hub-r01 reports what arrives.") {
		t.Errorf("differ %v, %+v", a.Differ, a.Info.Coverage)
	}
}

// TestPathWithALongTimeout: the hub reports a long transfer every 30 minutes, and flo knows it. That it says nothing of the newest part is
// no change of the route, and no difference.
func TestPathWithALongTimeout(t *testing.T) {
	p, s := database(t), linked()
	var flows []model.Flow
	piece := func(m time.Time, long time.Duration, which int) {
		x := between(s, "198.18.1.10", "198.18.200.5", m, uint64(long.Seconds())*1000)
		x.to = x.from + long.Milliseconds()
		flows = append(flows, nextHops(x.flows())[which])
	}
	for m := at(12, 0).Add(time.Second); !m.Add(time.Minute).After(now); m = m.Add(time.Minute) {
		piece(m, time.Minute, 0)
		down := between(s, "198.18.200.5", "198.18.1.10", m, 6000)
		down.to = down.from + 1000
		flows = append(flows, nextHops(down.flows())...)
	}
	for m := at(12, 0).Add(time.Second); !m.Add(30 * time.Minute).After(at(14, 40)); m = m.Add(30 * time.Minute) {
		piece(m, 30*time.Minute, 1)
	}
	store(t, p, flows)
	healthy(t, p, at(9, 0), at(15, 0), nil)
	q := querier(p, s)
	if a, differ, pairs := compared(t, q, model.TimeRange{Last: "15m"}); differ != "yes" || len(pairs) != 1 {
		t.Errorf("as long as flo knows no timeout: %s, %+v, %q", differ, pairs, hops(a.Out))
	}
	timeout(t, p, hub, 30*time.Minute)
	for last, want := range map[string]string{"15m": "not known", "1h": "no", "3h": "no"} {
		a, differ, pairs := compared(t, q, model.TimeRange{Last: last})
		if differ != want || len(pairs) != 0 || len(a.Changes) != 0 || !strings.Contains(strings.Join(a.Info.Coverage.Notes, " "), "A long transfer shows up to 30 minutes late") {
			t.Errorf("%s: %s, %+v, changes %+v, %v", last, differ, pairs, a.Changes, a.Info.Coverage.Notes)
		}
	}
	// Between two field sites the hub is only on the way. It can be missing there too.
	timeout(t, p, hub, 31*time.Minute)
	if a := trace(t, q, apitypes.PathQuery{Near: "site/101", Far: "site/102", Time: model.TimeRange{Last: "1h"}}); a.Info.Coverage.Status != "incomplete" || !strings.Contains(strings.Join(a.Info.Coverage.Notes, " "), "31 minutes late") {
		t.Errorf("%+v", a.Info.Coverage)
	}
}

// TestDetours: a route that changed for some minutes is found where the steps of the period are short enough, and the answer says how long
// a new route must last.
func TestDetours(t *testing.T) {
	for _, c := range []struct {
		last     string
		from, to time.Time
		settles  int64
		changes  int
	}{{"6h", at(12, 17), at(12, 40), 3 * 300, 2}, {"24h", at(12, 17), at(12, 40), 3 * 300, 2}, {"24h", at(12, 17), at(12, 25), 3 * 300, 0}, {"4d", at(10, 5), at(12, 55), 3 * 1800, 2}, {"4d", at(10, 5), at(10, 55), 3 * 1800, 0}} {
		t.Run(c.last+c.from.Format(" 1504")+c.to.Format("-1504"), func(t *testing.T) {
			p, s := database(t), linked()
			var flows []model.Flow
			for m := begin; m.Before(at(15, 0)); m = m.Add(time.Minute) {
				up := between(s, "198.18.1.10", "198.18.200.5", m.Add(7*time.Second), 6000)
				up.to = up.from + 40_000
				if during(c.from, c.to)(m) {
					flows = append(flows, detour(up)...)
				} else {
					flows = append(flows, nextHops(up.flows())...)
				}
			}
			store(t, p, flows)
			healthy(t, p, begin, at(15, 0), nil)
			a := trace(t, querier(p, s), apitypes.PathQuery{Near: "site/101", Far: "site/201", Time: model.TimeRange{Last: c.last}})
			if a.SettlesSeconds != c.settles || len(a.Changes) != c.changes {
				t.Errorf("%d seconds, want %d. %d changes, want %d: %+v", a.SettlesSeconds, c.settles, len(a.Changes), c.changes, a.Changes)
			}
			if len(a.Changes) == 2 && !a.Changes[0].At.Equal(c.from.Add(7*time.Second)) {
				t.Errorf("it changed at %s", a.Changes[0].At)
			}
		})
	}
}

// TestSharedLoad: two routers of S01 share the traffic, each conversation by one of them. They stand beside each other.
func TestSharedLoad(t *testing.T) {
	p, s := database(t), twoRouters()
	var flows []model.Flow
	for m := at(10, 0); m.Before(at(11, 0)); m = m.Add(time.Minute) {
		one, two := nextHops(between(s, "198.18.1.10", "198.18.200.5", m, 6000).flows()), nextHops(between(s, "198.18.1.11", "198.18.200.5", m, 5000).flows())
		two[0].Router = r03
		flows = slices.Concat(flows, one, two)
	}
	store(t, p, flows)
	healthy(t, p, at(9, 0), at(15, 0), nil)
	a := trace(t, querier(p, s), apitypes.PathQuery{Near: "site/101", Far: "site/201", Time: model.TimeRange{From: at(10, 0), To: at(11, 0)}})
	if want := []string{"s01-wan-r01 Te0/0/1>Te0/0/0 360000", "+s01-wan-r02 Te0/0/1>Te0/0/0 300000", "dc1-hub-r01 Te0/0/0>Te0/0/1 660000"}; !slices.Equal(hops(a.Out), want) || !strings.Contains(a.Out.Inferred, "Side by side, each with a part of the traffic: s01-wan-r01, s01-wan-r02.") {
		t.Errorf("%q, want %q\n%s", hops(a.Out), want, a.Out.Inferred)
	}
}

func TestLimitsOfAPath(t *testing.T) {
	c := &coverage{}
	c.out.Notes = make([]string, maxNotes)
	c.lacks("one more")
	c.note("the last")
	if n := len(c.out.Notes); n != maxNotes || c.out.Notes[n-1] != "the last" {
		t.Errorf("%d notes, the last is %q", n, c.out.Notes[n-1])
	}
	many := make([]uint32, 30)
	if n := len(offline().current().routersAt(many)); n != 20 {
		t.Errorf("a change names %d routers", n)
	}
}

// TestPathSinceLongAgo: 56 years have 112 changes of the clocks, and the question about them is not too long for the database.
func TestPathSinceLongAgo(t *testing.T) {
	p, s := database(t), linked()
	x := between(s, "198.18.1.10", "198.18.200.5", at(12, 0), 6000)
	store(t, p, nextHops(x.flows()))
	healthy(t, p, at(11, 0), at(15, 0), nil)
	q := querier(p, s, inZone(t, "America/New_York", now), func(o *Options) {
		few := o.Limits()
		few.Memory = 500 << 20 // each minute of 56 years takes more
		o.Limits = func() Limits { return few }
	})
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
