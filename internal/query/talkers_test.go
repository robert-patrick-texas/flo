package query

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/servers"
)

const (
	byHost = apitypes.TopTalkersQueryByHost
	bySite = apitypes.TopTalkersQueryBySite
	byApp  = apitypes.TopTalkersQueryByApp
)

func top(t *testing.T, q *Querier, in apitypes.TopTalkersQuery) *apitypes.TopTalkers {
	t.Helper()
	out, err := q.TopTalkers(t.Context(), operator, in)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// String writes a list as "id value", the largest first.
func (x listOf) String() string {
	var out []string
	for _, r := range x.Rows {
		out = append(out, fmt.Sprintf("%s %.0f", r.Key.Id, r.Value))
	}
	return strings.Join(out, ", ")
}

type listOf apitypes.TalkerList

// value gives the number of a row. 0: it is not there.
func value(l apitypes.TalkerList, id string) float64 {
	for _, r := range l.Rows {
		if r.Key.Id == id {
			return r.Value
		}
	}
	return 0
}

// began is what the three lists of the flow records should say of one row.
type begunBy struct{ connections, clients, destinations map[string]bool }

// begunTruth works the three lists out from the transfers. A row is an address, a site or an application.
func begunTruth(list []talk, c choice, by apitypes.TopTalkersQueryBy, from, to int64) map[string]*begunBy {
	out := map[string]*begunBy{}
	row := func(key string) *begunBy {
		if out[key] == nil {
			out[key] = &begunBy{map[string]bool{}, map[string]bool{}, map[string]bool{}}
		}
		return out[key]
	}
	for _, x := range list {
		if x.from >= to || x.to <= from && x.from < from {
			continue
		}
		ends := []string{fmt.Sprint(x.src.addr, x.sport), fmt.Sprint(x.dst.addr, x.dport)}
		slices.Sort(ends)
		name := fmt.Sprint(ends, x.proto)
		client, server := x.src.addr.String(), x.dst.addr.String()
		if x.started == model.ByDestination {
			client, server = server, client
		}
		see := func(out bool) {
			near := farOf(x, !out)
			if c.keep != nil && !c.keep(x, out) {
				return
			}
			r := row(map[apitypes.TopTalkersQueryBy]string{byHost: near.addr.String(), bySite: itoa(near.Site), byApp: itoa(x.app)}[by])
			r.connections[name] = true
			switch {
			case x.started == model.ByUnknown:
			case by == byApp:
				r.clients[client], r.destinations[server] = true, true
			case near.addr.String() == client:
				r.destinations[server] = true
			default:
				r.clients[client] = true
			}
		}
		if c.anchor == nil && c.near == nil && c.far == nil && by != byApp {
			if !outsideEnd(x.src) {
				see(true)
			}
			if !outsideEnd(x.dst) {
				see(false)
			}
			continue
		}
		if out, shown := c.direction(x); shown {
			see(out)
		}
	}
	return out
}

// largest gives the first rows of one of the three as "id value".
func largest(all map[string]*begunBy, of func(*begunBy) map[string]bool, limit int, by apitypes.TopTalkersQueryBy) string {
	keys := slices.DeleteFunc(slices.Collect(maps.Keys(all)), func(k string) bool { return len(of(all[k])) == 0 })
	slices.SortFunc(keys, func(a, b string) int {
		if n := cmp.Compare(len(of(all[b])), len(of(all[a]))); n != 0 || by != byHost {
			return cmp.Or(n, cmp.Compare(numbersIn(a), numbersIn(b)))
		}
		return address(a).Compare(address(b))
	})
	var out []string
	for _, k := range keys[:min(limit, len(keys))] {
		out = append(out, fmt.Sprintf("%s %d", k, len(of(all[k]))))
	}
	return strings.Join(out, ", ")
}

// TestTheThreeListsOfTheRecords holds connections, clients and destinations against the transfers, for every selection and kind of row.
func TestTheThreeListsOfTheRecords(t *testing.T) {
	p, s := database(t), settings()
	list := append(talks(s, 900, 7*time.Hour, 5), talks(s, 700, 4*24*time.Hour, 6)...)
	store(t, p, counted(list))
	healthy(t, p, now.Add(-7*time.Hour).Truncate(time.Hour), now, nil)
	q := querier(p, s)
	for _, when := range stretches {
		for _, c := range choices {
			for _, by := range []apitypes.TopTalkersQueryBy{byHost, bySite, byApp} {
				t.Run(when.name+"/"+c.name+"/"+string(by), func(t *testing.T) {
					want := begunTruth(list, c, by, when.from.UnixMilli(), when.to.UnixMilli())
					got := top(t, q, apitypes.TopTalkersQuery{By: by, Limit: 5, Selection: c.terms, Time: model.TimeRange{From: when.from, To: when.to}})
					for name, x := range map[string]struct {
						got  apitypes.TalkerList
						want func(*begunBy) map[string]bool
					}{"connections": {got.Connections, func(r *begunBy) map[string]bool { return r.connections }}, "clients": {got.Clients, func(r *begunBy) map[string]bool { return r.clients }},
						"destinations": {got.Destinations, func(r *begunBy) map[string]bool { return r.destinations }}} {
						if have, wants := listOf(x.got).String(), largest(want, x.want, 5, by); have != wants || x.got.About || x.got.Note != "" {
							t.Errorf("%s: %s, want %s (about %v, %q)", name, have, wants, x.got.About, x.got.Note)
						}
					}
				})
			}
		}
	}
}

// known are transfers whose lists a person can work out: one long connection, a server that only answers, a host that asks many and gets no
// answer, a ping, a name that goes to a multicast group, and one of which nobody knows who began it.
func known(s *model.Settings) (list []talk) {
	add := func(src, dst string, sport, dport uint16, proto uint8, from time.Time, bytes uint64, by model.Initiator) {
		list = append(list, talk{src: hostOf(s, ip(src)), dst: hostOf(s, ip(dst)), sport: sport, dport: dport, proto: proto, app: web, bytes: bytes, packets: 1, from: from.UnixMilli(), to: from.Add(time.Minute).UnixMilli(), started: by})
	}
	for m := range 60 {
		add("198.18.1.10", "198.18.200.5", 40000, 443, 6, at(12, m), 1000, model.BySource)
		add("198.18.200.5", "198.18.1.10", 443, 40000, 6, at(12, m), 9000, model.ByDestination)
	}
	for i := range 20 { // the server only answers. Each client has two connections
		for port := range uint16(2) {
			client := fmt.Sprintf("198.18.2.%d", 100+i)
			add(client, "198.18.200.6", 41000+port, 443, 6, at(12, 10), 50, model.BySource)
			add("198.18.200.6", client, 443, 41000+port, 6, at(12, 10), 70, model.ByDestination)
		}
	}
	for i := range 20 {
		add("198.18.5.10", fmt.Sprintf("198.18.1.%d", 100+i), 42000, 445, 6, at(12, 20), 40, model.BySource)
	}
	add("198.18.5.11", "198.18.200.5", 8, 0, 1, at(12, 30), 84, model.BySource) // what a router puts into the ports of ICMP
	add("198.18.200.5", "198.18.5.11", 0, 0, 1, at(12, 30), 84, model.ByDestination)
	add("198.18.5.12", "224.0.0.251", 5353, 5353, 17, at(12, 40), 100, model.BySource)
	add("198.18.5.13", "203.0.113.200", 5000, 5001, 17, at(12, 50), 1_000_000, model.ByUnknown)
	return list
}

func TestTopTalkersOfKnownFlows(t *testing.T) {
	p, s := database(t), settings()
	list := known(s)
	store(t, p, counted(list))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s, func(o *Options) {
		table, err := servers.New([]servers.Entry{{Server: 101, Range: prefix("198.18.200.6/32"), Protocol: 6, Ports: []servers.PortRange{{From: 443, To: 443}}, Own: true}})
		if err != nil {
			t.Fatal(err)
		}
		o.Directory = fake.Directory{Table: *table, Named: []servers.Server{{Number: 101, Name: "Payroll", Slug: "payroll"}}}
	})
	hour := model.TimeRange{From: at(12, 0), To: at(13, 0)}
	got := top(t, q, apitypes.TopTalkersQuery{By: byHost, Limit: 50, Time: hour})
	for id, want := range map[string][3]float64{ // connections, clients, destinations
		"198.18.1.10":   {1, 0, 1}, // 120 records
		"198.18.200.5":  {2, 2, 0},
		"198.18.200.6":  {40, 20, 0},
		"198.18.5.10":   {20, 0, 20},
		"198.18.1.100":  {1, 1, 0}, // it never answered, and somebody asked it all the same
		"198.18.5.11":   {1, 0, 1}, // one ping has one connection, whatever stands in the ports
		"198.18.5.12":   {1, 0, 0}, // a multicast group is no host
		"198.18.5.13":   {1, 0, 0},
		"224.0.0.251":   {},
		"203.0.113.200": {},
	} {
		if have := [3]float64{value(got.Connections, id), value(got.Clients, id), value(got.Destinations, id)}; have != want {
			t.Errorf("%s has %v connections, clients and destinations, want %v", id, have, want)
		}
	}
	if first := got.Connections.Rows[0]; first.Key.Id != "198.18.200.6" || got.Connections.More || got.Clients.Rows[0].Server != (apitypes.Ref{Kind: "server", Id: "101", Name: "Payroll"}) || got.Clients.Rows[1].Server != (apitypes.Ref{}) {
		t.Errorf("connections %s, more %v, the first of the clients is %+v", listOf(got.Connections), got.Connections.More, got.Clients.Rows[0])
	}
	var all, unknown float64
	for _, x := range list {
		all += float64(x.bytes)
		if x.started == model.ByUnknown {
			unknown += float64(x.bytes)
		}
	}
	for _, l := range []apitypes.TalkerList{got.Clients, got.Destinations} {
		if l.Unstarted == nil || math.Abs(*l.Unstarted-unknown/all) > 1e-9 {
			t.Errorf("nobody knows of the start of %v, want %v", l.Unstarted, unknown/all)
		}
	}
	knownByApp(t, q, hour, all)
}

// knownByApp asks for the same by application, and for what came in alone.
func knownByApp(t *testing.T, q *Querier, hour model.TimeRange, all float64) {
	t.Helper()
	app := top(t, q, apitypes.TopTalkersQuery{By: byApp, Time: hour})
	if c, d := listOf(app.Clients).String(), listOf(app.Destinations).String(); c != "101 24" || d != "101 22" || listOf(app.Volume).String() != "101 "+fmt.Sprintf("%.0f", all) {
		t.Errorf("clients %s, destinations %s, volume %s", c, d, listOf(app.Volume))
	}
	in := top(t, q, apitypes.TopTalkersQuery{By: byHost, Time: hour, Direction: "in"})
	if len(in.Sent.Rows) != 0 || in.Sent.Note == "" || value(in.Connections, "198.18.5.10") != 0 || value(in.Destinations, "198.18.5.10") != 20 {
		t.Errorf("inbound alone: sent %q %s, connections %s, destinations %s", in.Sent.Note, listOf(in.Sent), listOf(in.Connections), listOf(in.Destinations))
	}
}

// TestTopTalkersHaveAllOfTheirTraffic: with nothing selected each host and each site stands there with what its own page says, at both ends
// of a flow. So the server of the data center that talks the most is first.
func TestTopTalkersHaveAllOfTheirTraffic(t *testing.T) {
	p, s := database(t), settings()
	list := talks(s, 900, 5*time.Hour, 8)
	for _, client := range []string{"198.18.1.10", "198.18.2.10", "198.18.5.10"} {
		list = append(list, between(s, client, "198.18.200.5", at(12, 0), 1<<47)) // more than all of talks
	}
	store(t, p, counted(list))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	when := model.TimeRange{From: at(10, 0), To: at(15, 0)}
	for by, first := range map[apitypes.TopTalkersQueryBy]string{byHost: "198.18.200.5", bySite: "201"} {
		got := top(t, q, apitypes.TopTalkersQuery{By: by, Limit: 50, Time: when})
		if !got.BothEnds || len(got.Volume.Rows) == 0 || got.Volume.Rows[0].Key.Id != first {
			t.Errorf("by %s: both ends %v, volume %s", by, got.BothEnds, listOf(got.Volume))
		}
		for name, l := range map[string]apitypes.TalkerList{"volume": got.Volume, "received": got.Received, "sent": got.Sent} {
			for _, r := range l.Rows {
				own := ask(t, q, model.Query{View: "counted", Kind: "total", Selection: []model.Term{is(string(by), r.Key.Id)}, Time: when}).Total
				if want := map[string]uint64{"volume": number(own.In) + number(own.Out), "received": number(own.In), "sent": number(own.Out)}[name]; uint64(r.Value) != want {
					t.Errorf("%s of the %s %s is %.0f, and its page says %d", name, by, r.Key.Id, r.Value, want)
				}
			}
		}
	}
	one := top(t, q, apitypes.TopTalkersQuery{By: byHost, Selection: []model.Term{is("site", "101")}, Time: when})
	if one.BothEnds {
		t.Error("a selected site says which end is near")
	}
}

// TestTopTalkersOfARouter: as on every page, a router in the selection asks for what it saw, counted or not. Outside the firewall that is the
// firewall's own address, and it has a row in each list.
func TestTopTalkersOfARouter(t *testing.T) {
	p, s := database(t), settings()
	list := talks(s, 900, 5*time.Hour, 12)
	store(t, p, counted(list))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q, when := querier(p, s), model.TimeRange{From: at(10, 0), To: at(15, 0)}
	var branch, outside []talk
	for _, x := range list {
		if (x.src.Site == s01) != (x.dst.Site == s01) {
			branch = append(branch, x)
		}
		switch firewall := hostOf(s, ip("198.51.100.1")); {
		case outsideEnd(x.dst):
			x.src = firewall
			outside = append(outside, x)
		case outsideEnd(x.src) && lineOf(x.dst.Site) != 0:
			x.dst = firewall
			outside = append(outside, x)
		}
	}
	for router, seen := range map[string][]talk{"s01-wan-r01": branch, "dc1-inet-r01": outside} {
		for _, by := range []apitypes.TopTalkersQueryBy{byHost, bySite, byApp} {
			want := begunTruth(seen, choice{}, by, when.From.UnixMilli(), when.To.UnixMilli())
			got := top(t, q, apitypes.TopTalkersQuery{By: by, Search: "router:" + router, Time: when})
			if have, wants := listOf(got.Connections).String(), largest(want, func(r *begunBy) map[string]bool { return r.connections }, 10, by); have != wants || have == "" {
				t.Errorf("%s: connections by %s: %s, want %s", router, by, have, wants)
			}
			if have, wants := listOf(got.Destinations).String(), largest(want, func(r *begunBy) map[string]bool { return r.destinations }, 10, by); have != wants || got.Destinations.Unstarted == nil {
				t.Errorf("%s: destinations by %s: %s, want %s", router, by, have, wants)
			}
			if len(got.Volume.Rows) == 0 {
				t.Errorf("%s: no volume by %s", router, by)
			}
		}
	}
}
