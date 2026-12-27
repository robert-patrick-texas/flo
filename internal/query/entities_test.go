package query

import (
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// use is what the test works out for one row of Serving.
type use struct {
	clients, outside, sites map[string]bool
	bytes, flows            uint64
	last                    int64
}

// served works out from the transfers who used what: row names the row of a transfer, or "" when it is in none.
func served(list []talk, when model.TimeRange, row func(server, client host, proto uint8, port, app uint16) string) map[string]*use {
	out := map[string]*use{}
	from, to := when.From.UnixMilli(), when.To.UnixMilli()
	for _, t := range list {
		server, client, port := t.dst, t.src, t.dport
		if t.started == model.ByDestination {
			server, client, port = t.src, t.dst, t.sport
		}
		in := t.from < to && (t.to > from || t.from >= from)
		name := row(server, client, t.proto, port, t.app)
		if !in || t.started == model.ByUnknown || name == "" {
			continue
		}
		u := out[name]
		if u == nil {
			u = &use{map[string]bool{}, map[string]bool{}, map[string]bool{}, 0, 0, 0}
			out[name] = u
		}
		if outsideEnd(client) {
			u.outside[client.addr.String()] = true
		} else {
			u.clients[client.addr.String()] = true
		}
		if client.Site >= model.FirstNumber {
			u.sites[itoa(client.Site)] = true
		}
		part := t.within(from, to)
		u.bytes, u.flows, u.last = u.bytes+part.Bytes, u.flows+part.Flows, max(u.last, min(t.to, to))
	}
	return out
}

func compareServed(t *testing.T, got *ServedPage, want map[string]*use, name func(Served) string) {
	t.Helper()
	if len(got.Rows) != len(want) || len(want) == 0 {
		t.Errorf("%d rows, want %d", len(got.Rows), len(want))
	}
	for i, r := range got.Rows {
		w := want[name(r)]
		if w == nil {
			t.Errorf("%q should not be there", name(r))
			continue
		}
		if int(r.Clients) != len(w.clients) || int(r.Outside) != len(w.outside) || int(r.Sites) != len(w.sites) || uint64(r.Bytes) != w.bytes || uint64(r.Flows) != w.flows || r.Last.UnixMilli() != w.last {
			t.Errorf("%s: %d clients, %d outside, %d sites, %.0f bytes, %d flows, last %s. Want %d, %d, %d, %d, %d, %s", name(r), r.Clients, r.Outside, r.Sites, r.Bytes, r.Flows, r.Last,
				len(w.clients), len(w.outside), len(w.sites), w.bytes, w.flows, time.UnixMilli(w.last).UTC())
		}
		if i > 0 && r.Bytes > got.Rows[i-1].Bytes {
			t.Errorf("row %d is larger than the one before it", i)
		}
	}
}

// TestServing: each client counts once for a server, whichever end of the traffic is near, and the bytes of both directions add
// up to those of the transfers.
func TestServing(t *testing.T) {
	q, list := working(t, 41)
	when := lastHours(6)
	ask := func(in Serving) *ServedPage {
		t.Helper()
		in.Limit, in.Focus.Time = 100, when
		a, err := q.Serving(t.Context(), operator, in)
		if err != nil {
			t.Fatal(err)
		}
		if a.Info.Coverage.Status != apitypes.CoverageStatusComplete || a.Info.Resolution != "records" || a.More {
			t.Errorf("%+v, more %v", a.Info, a.More)
		}
		return a
	}
	type rowOf = func(server, client host, proto uint8, port, app uint16) string
	const one = "198.18.200.5"
	is5 := inPrefix(one + "/32")
	host5 := model.Focus{Selection: []model.Term{is("host", one)}}
	for name, x := range map[string]struct {
		in   Serving
		want rowOf
		got  func(Served) string
	}{
		"what a server offers": {Serving{Focus: host5, Server: ip(one), By: []ServedBy{ByService, ByApp}}, func(s, _ host, proto uint8, port, app uint16) string {
			return ifSo(is5(s), itoa(proto)+"/"+itoa(port)+" "+itoa(app))
		}, func(r Served) string { return itoa(r.Protocol) + "/" + itoa(r.Server.Port) + " " + r.Category.Id }},
		"who uses it, by site": {Serving{Focus: host5, Server: ip(one), By: []ServedBy{ByClientSite}}, func(s, c host, _ uint8, _, _ uint16) string {
			return ifSo(is5(s), itoa(c.Site))
		}, func(r Served) string { return r.ClientSite.Id }},
		"who uses it, in all": {Serving{Focus: host5, Server: ip(one)}, func(s, _ host, _ uint8, _, _ uint16) string {
			return ifSo(is5(s), "all")
		}, func(Served) string { return "all" }},
		// S01 is near, and the server is far: the site says which end is near, and the host does not.
		"beside a site": {Serving{Focus: model.Focus{Selection: []model.Term{is("host", one), is("site", "101")}}, Server: ip(one), By: []ServedBy{ByApp}}, func(s, c host, _ uint8, _, app uint16) string {
			return ifSo(is5(s) && c.Site == s01, itoa(app))
		}, func(r Served) string { return r.Category.Id }},
		"what a host needs": {Serving{Focus: model.Focus{Selection: []model.Term{is("host", "198.18.1.10")}}, Client: ip("198.18.1.10"), By: []ServedBy{ByServer, ByApp}}, func(s, c host, _ uint8, _, app uint16) string {
			return ifSo(c.addr == ip("198.18.1.10"), s.addr.String()+" "+itoa(app))
		}, func(r Served) string { return r.Server.Address + " " + r.Category.Id }},
		"servers elsewhere that a site uses": {Serving{Focus: model.Focus{Selection: []model.Term{is("site", "101")}}, ClientSite: s01, By: []ServedBy{ByServer}}, func(s, c host, _ uint8, _, _ uint16) string {
			return ifSo(c.Site == s01 && s.Site != s01 && s.Site >= model.FirstNumber, s.addr.String())
		}, func(r Served) string { return r.Server.Address }},
		"the servers of an application": {Serving{Focus: model.Focus{Selection: []model.Term{is("app", "102")}}, By: []ServedBy{ByServer}}, func(s, _ host, _ uint8, _, app uint16) string {
			return ifSo(app == backup, s.addr.String())
		}, func(r Served) string { return r.Server.Address }},
	} {
		t.Run(name, func(t *testing.T) { compareServed(t, ask(x.in), served(list, when, x.want), x.got) })
	}
}

// TestTheLargestServers: a limit cuts the list and not the clients of those that stay.
func TestTheLargestServers(t *testing.T) {
	q, list := working(t, 42)
	when := lastHours(6)
	a, err := q.Serving(t.Context(), operator, Serving{Focus: model.Focus{Time: when}, By: []ServedBy{ByServer}, Limit: 2})
	all := served(list, when, func(s, _ host, _ uint8, _, _ uint16) string { return s.addr.String() })
	if err != nil || len(a.Rows) != 2 || !a.More {
		t.Fatalf("%+v %v", a, err)
	}
	for _, r := range a.Rows {
		if w := all[r.Server.Address]; int(r.Clients) != len(w.clients) || r.Server.Name != "" && r.Server.Address != "198.18.1.10" || r.Server.Site.Id == "" {
			t.Errorf("%+v", r)
		}
	}
	if a.Rows[0].Server.Site.Name == "Outside" && a.Rows[0].Server.AsNumber == 0 {
		t.Errorf("an outside server has no AS number: %+v", a.Rows[0].Server)
	}
}

func ifSo(yes bool, name string) string {
	if yes {
		return name
	}
	return ""
}

// TestWhoStartedIsNotKnown: such traffic has no server, and neither has multicast.
func TestWhoStartedIsNotKnown(t *testing.T) {
	p, s := database(t), settings()
	known, unknown, cast := between(s, "198.18.1.10", "198.18.200.5", at(13, 0), 5000), between(s, "198.18.1.11", "198.18.200.5", at(13, 0), 700), between(s, "198.18.1.11", "239.1.1.1", at(13, 0), 300)
	known.started, unknown.started, cast.started = model.BySource, model.ByUnknown, model.BySource
	store(t, p, counted([]talk{known, unknown, cast}))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	a, err := querier(p, s).Serving(t.Context(), operator, Serving{Focus: model.Focus{Time: lastHours(6)}, By: []ServedBy{ByServer}, Limit: 10})
	if err != nil || len(a.Rows) != 1 || a.Rows[0].Bytes != 5000 || a.Rows[0].Clients != 1 || a.Rows[0].Server.Address != "198.18.200.5" {
		t.Errorf("%+v %v", a, err)
	}
}

// TestFirstContacts: what a host sent to for the first time in the period. A new range is no new network.
func TestFirstContacts(t *testing.T) {
	p, s := database(t), settings()
	s.Ranges = append(s.Ranges, model.Range{Number: 1600, Prefix: prefix("198.18.200.0/28"), Parent: rangeDC1, Since: at(12, 0), Site: dc1, Scope: model.ScopePrivate, Class: model.ClassInternal})
	const host = "198.18.1.10"
	old := func(dst string) talk { return between(s, host, dst, at(9, 0), 100) }
	fresh := func(dst string, bytes uint64) talk { return between(s, host, dst, at(13, 0), bytes) }
	list := []talk{old("198.18.200.5"), fresh("198.18.200.5", 100), fresh("203.0.113.5", 900), old("203.0.113.200"), fresh("203.0.113.201", 50), fresh("198.18.2.10", 500),
		between(s, "198.18.5.10", host, at(13, 0), 70), between(s, "198.18.1.11", "198.18.99.9", at(13, 0), 70)} // it came from there, and another host went there
	list[0].dst.Range = rangeDC1 // before the new range
	store(t, p, counted(list))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	got, since, err := q.FirstContacts(t.Context(), operator, ip(host), model.TimeRange{From: at(12, 30), To: at(15, 0)}, 10)
	var names []string
	for _, r := range got {
		names = append(names, r.Kind+" "+r.Name)
	}
	if err != nil || !slices.Equal(names, []string{"as Example Suite", "range 198.18.2.0/24"}) || !since.Equal(at(9, 0)) {
		t.Errorf("%q since %s, %v", names, since, err)
	}
	got, since, err = q.FirstContacts(t.Context(), operator, ip(host), model.TimeRange{From: at(8, 0), To: at(15, 0)}, 10)
	if err != nil || len(got) != 0 || !since.IsZero() {
		t.Errorf("without older records: %v since %s, %v", got, since, err)
	}
}

// TestServingOfARouter: with a router in the selection, the answer is what that router saw, each direction once.
func TestServingOfARouter(t *testing.T) {
	q, list := working(t, 43)
	when := lastHours(6)
	a, err := q.Serving(t.Context(), operator, Serving{Focus: model.Focus{Time: when, Selection: []model.Term{is("router", itoa(uint32(r01)))}}, By: []ServedBy{ByServer}, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	compareServed(t, a, served(list, when, func(s, c host, _ uint8, _, _ uint16) string {
		return ifSo((s.Site == s01) != (c.Site == s01), s.addr.String()) // the rest never crossed its line
	}), func(r Served) string { return r.Server.Address })
}

// TestNothingTellsAReaderOfAServer: a read-only account sees the range around one that only the watch list names, and never the
// class of a range.
func TestNothingTellsAReaderOfAServer(t *testing.T) {
	q, _ := investigated(t)
	when := model.TimeRange{From: at(12, 0), To: at(15, 0)}
	for _, v := range []model.Viewer{operator, reader} {
		a, err := q.Serving(t.Context(), v, Serving{Focus: model.Focus{Time: when}, Client: ip("198.18.1.10"), By: []ServedBy{ByServer}, Limit: 10})
		if err != nil || len(a.Rows) != 3 {
			t.Fatalf("%+v %v", a, err)
		}
		for _, r := range a.Rows {
			hidden := r.Server.Range.Name == "Internet" && r.Server.Class == "internet"
			if watched := prefix("203.0.113.96/27").Contains(netip.MustParseAddr(r.Server.Address)); watched && hidden != (v.Role == model.ReadOnly) {
				t.Errorf("%s sees %+v", v.Role, r.Server)
			}
			if v.Role == model.ReadOnly && r.Server.Class == "threat" {
				t.Errorf("a reader sees the class of %+v", r.Server)
			}
		}
	}
}

// TestFirstContactsOfAReader: the same for the networks that are new. Without an AS number, a hidden range is only the Internet.
func TestFirstContactsOfAReader(t *testing.T) {
	p, s := database(t), settings()
	for i, x := range []string{"203.0.113.96/27", "203.0.113.128/27"} {
		s.Ranges = append(s.Ranges, model.Range{Number: uint32(1777 + i), Prefix: prefix(x), Parent: model.RangeInternet, Since: begin.AddDate(-1, 0, 0), Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet | model.ClassThreat, WatchOnly: i == 0})
	}
	list := []talk{between(s, "198.18.1.11", "198.18.200.5", at(9, 0), 1), between(s, "198.18.1.10", "203.0.113.100", at(13, 0), 700), between(s, "198.18.1.10", "203.0.113.130", at(13, 0), 300)}
	for i := range list {
		list[i].dst.AS = 0
	}
	store(t, p, counted(list))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	for v, want := range map[model.Viewer][]string{operator: {"203.0.113.96/27", "203.0.113.128/27"}, reader: {"203.0.113.128/27"}} {
		got, _, err := querier(p, s).FirstContacts(t.Context(), v, ip("198.18.1.10"), model.TimeRange{From: at(12, 0), To: at(15, 0)}, 10)
		var names []string
		for _, r := range got {
			names = append(names, r.Name)
		}
		if err != nil || !slices.Equal(names, want) {
			t.Errorf("%s: %q, want %q. %v", v.Role, names, want, err)
		}
	}
}
