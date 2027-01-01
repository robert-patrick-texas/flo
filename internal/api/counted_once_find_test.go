package api

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spool"
)

// Three data centers with one server network, a cloud and a pool behind DC1, and a site without a router. A hub is number 11, 12 or 13, and the router at the
// firewall 21, 22 or 23. Its interface 1 has hosts, 2 is the WAN and 3 the firewall.
const oDC1, oDC2, oDC3, oS01, oPool, oLab = 101, 102, 103, 104, 105, 106

func onceNetwork() *model.Settings {
	s := &model.Settings{Sites: []model.Site{{ID: oDC1, Kind: model.Gateway}, {ID: oDC2, Kind: model.Gateway}, {ID: oDC3, Kind: model.Gateway}, {ID: oS01, Kind: model.FieldSite}, {ID: oPool, Kind: model.FieldSite, Gateways: []uint32{oDC1}}, {ID: oLab, Kind: model.FieldSite}}}
	for i := range uint32(3) {
		hub, inside := 11+i, 21+i
		s.Routers = append(s.Routers, model.Router{ID: hub, Site: oDC1 + i}, model.Router{ID: inside, Site: oDC1 + i})
		for _, x := range []model.Interface{{Router: hub, Role: model.RoleHosts}, {Router: hub, Role: model.RoleWAN}, {Router: inside, Role: model.RoleFirewall}} {
			index := map[model.Role]uint32{model.RoleHosts: 1, model.RoleWAN: 2, model.RoleFirewall: 3}[x.Role]
			x.ID, x.Indexes = x.Router*10+index, []model.IndexPeriod{{Index: index}}
			s.Interfaces = append(s.Interfaces, x)
		}
	}
	return s
}

func onceAt(router, index uint32) seat { return seat(uint64(router)<<32 | uint64(index)) }

// judged gives what flo finds in some groups of conversations.
func judged(s *model.Settings, groups ...onceGroup) []apitypes.CountedOnceFinding {
	f := newFinder(s, onceHour.UnixMilli(), nil, nil)
	for i := range groups {
		groups[i].Number = 1
		f.take(&groups[i])
	}
	return f.findings(plainRef)
}

func sitesOf(t *testing.T, x apitypes.CountedOnceFinding) (out []uint32) {
	for _, r := range x.Mend.Sites {
		out = append(out, number(t, r))
	}
	return out
}

// Two gateways lack in the list of a pool, and an interface both counts a site twice and leaves one out. An admin confirms all that one look proposes: the second mend takes
// nothing away from the first.
func TestTheMendsOfOneLookFitTogether(t *testing.T) {
	s := onceNetwork()
	hub := &s.Interfaces[0]
	hub.Only = []uint32{oDC1, oS01}
	found := judged(s, onceGroup{Site: oPool, Kept: []seat{onceAt(22, 3)}, Bytes: 500}, onceGroup{Site: oPool, Kept: []seat{onceAt(23, 3)}, Bytes: 400},
		onceGroup{Site: oDC1, Counted: []seat{onceAt(11, 1)}, Bytes: 900}, onceGroup{Site: oS01, Counted: []seat{onceAt(11, 1), onceAt(12, 1)}, Same: true, Exact: true, Judged: true, Bytes: 300}, onceGroup{Site: oDC2, Kept: []seat{onceAt(11, 1)}, Bytes: 200})
	if len(found) != 4 {
		t.Fatalf("%d findings: %+v", len(found), found)
	}
	for _, x := range found {
		if x.Mend.Field == "" {
			t.Errorf("no mend: %+v", x)
			continue
		}
		confirm(t, s, x)
	}
	if got := s.Sites[4].Gateways; !slices.Equal(got, []uint32{oDC1, oDC2, oDC3}) {
		t.Errorf("the pool lies behind %d", got)
	}
	for _, x := range found[:2] {
		if got := sitesOf(t, x); !slices.Equal(got, []uint32{oDC1, oDC2, oDC3}) || !strings.Contains(x.Next, "site-101, site-102, site-103") {
			t.Errorf("a mend for the pool names %d: %s", got, x.Next)
		}
	}
}

// Where addresses without a range count at an interface, a list of sites would leave them out of every total. So flo asks for their ranges first.
func TestAddressesWithoutARangeComeFirst(t *testing.T) {
	groups := func(site uint32, bytes float64) []onceGroup {
		return []onceGroup{{Site: oS01, Counted: []seat{onceAt(12, 1), onceAt(13, 1)}, Same: true, Exact: true, Judged: true, Bytes: 100}, {Site: oDC2, Counted: []seat{onceAt(12, 1)}, Bytes: 100}, {Site: oDC3, Counted: []seat{onceAt(13, 1)}, Bytes: 100},
			{Site: site, Counted: []seat{onceAt(12, 1)}, Bytes: bytes}, {Site: site, Counted: []seat{onceAt(13, 1)}, Bytes: bytes}}
	}
	for _, x := range []struct {
		site  uint32
		bytes float64
		mend  bool
	}{{model.SiteUnknown, 100, false}, {model.SiteOutside, 100, false}, {model.SiteOutside, 1, true}} {
		found := judged(onceNetwork(), groups(x.site, x.bytes)...)
		if len(found) != 1 || (found[0].Mend.Field != "") != x.mend || strings.Contains(found[0].Next, "33% of what counts here comes from addresses that no range covers. Give them ranges first") == x.mend {
			t.Errorf("%+v: %+v", x, found)
		}
	}

	s := onceNetwork()
	s.Interfaces[0].Only = []uint32{oDC1} // somebody did it all the same: then nobody counts a public range that is not entered
	lost := onceGroup{Site: model.SiteOutside, Kept: []seat{onceAt(11, 1)}, Bytes: 100}
	if found := judged(s, lost); len(found) != 1 || found[0].Kind != "nowhere" || found[0].Mend.Field != "" || !strings.Contains(found[0].Next, "Give them a range") {
		t.Errorf("a public address without a range: %+v", found)
	}
	lost.Kept = []seat{onceAt(11, 1), onceAt(12, 2)}
	if found := judged(s, lost); len(found) != 0 {
		t.Errorf("it came over the WAN, so its own site should count it: %+v", found)
	}
}

// A site that lies behind a firewall counts only there. So flo proposes the first gateway of a site only where nothing of it counts elsewhere.
func TestAFirstGatewayTakesNothingAway(t *testing.T) {
	atFirewall := onceGroup{Site: oLab, Kept: []seat{onceAt(22, 3)}, Bytes: 20}
	if found := judged(onceNetwork(), atFirewall); len(found) != 1 || found[0].Mend.Field != "behind_ids" || !slices.Equal(sitesOf(t, found[0]), []uint32{oDC2}) {
		t.Errorf("all of it comes in there: %+v", found)
	}
	if found := judged(onceNetwork(), atFirewall, onceGroup{Site: oLab, Counted: []seat{onceAt(11, 1)}, Bytes: 1000}); len(found) != 1 || found[0].Mend.Field != "" || !strings.Contains(found[0].Next, "site-106 counts elsewhere too") {
		t.Errorf("most of it counts on hosts: %+v", found)
	}
}

// A server answers all its clients from one port. One client gets its answers by the gateway that the settings name, and fifty by another one: these count nowhere. So does
// a session that goes on for the whole hour. But one that only touches the edge of the hour can have counted in the hour before.
func TestWhatOneServerAnswersByTwoGateways(t *testing.T) {
	w := &world{bench: newBench(t)}
	hour := w.clock.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour)
	batch := &spool.Batch{Number: 1, Collector: 1}
	send := func(site uint32, router uint32, mark model.Mark, client, minute int) {
		at := hour.Add(time.Duration(minute) * time.Minute).UnixMilli()
		batch.Flows = append(batch.Flows, model.Flow{Record: model.Record{Router: router, InIf: 3, Start: at, End: at + 1000, Exported: at + 1000, Received: at + 1000, Src: ip("198.18.5.9"), Dst: ip("198.18.4.9"),
			SrcPort: uint16(443 + site), DstPort: uint16(1024 + client), Protocol: 6, Packets: 100, Bytes: 100_000}, SrcFacts: model.Facts{Site: site, Scope: model.ScopePrivate}, DstFacts: model.Facts{Site: oS01, Scope: model.ScopePrivate}, InRole: model.RoleFirewall, Mark: mark})
	}
	send(oPool, 21, model.Counted, 0, 20)
	for client := range 50 {
		send(oPool, 22, model.Kept, 1+client, 20)
	}
	for minute := range 60 {
		send(oPool, 23, model.Kept, 100, minute)
	}
	send(oLab, 22, model.Kept, 0, 1)
	w.put(batch)
	found := judged(onceNetwork(), w.groups(hour, 1)...)
	if len(found) != 2 {
		t.Fatalf("%d findings: %+v", len(found), found)
	}
	for _, x := range found {
		if x.Kind != "nowhere" || number(t, x.Mend.Site) != oPool || !slices.Equal(sitesOf(t, x), []uint32{oDC1, oDC3, oDC2}) {
			t.Errorf("%+v", x)
		}
	}
}
