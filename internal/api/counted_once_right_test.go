package api

import (
	"math"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spool"
)

// judgedWith is judged with what arrived at each interface, and with sites whose routers all report.
func judgedWith(s *model.Settings, arrived map[seat]float64, whole []uint32, groups ...onceGroup) []apitypes.CountedOnceFinding {
	full := map[uint32]bool{}
	for _, id := range whole {
		full[id] = true
	}
	f := newFinder(s, onceHour.UnixMilli(), arrived, full)
	for i := range groups {
		groups[i].Number = 1
		f.take(&groups[i])
	}
	return f.findings(plainRef)
}

// The sample has one large sender whole, and not 64 of its size. So it stands for itself, and the small ones beside it for 64 each. No finding is larger than what
// the interface got.
func TestALargeSenderStandsForItself(t *testing.T) {
	at := onceAt(22, 3)
	lost := onceGroup{Site: oPool, Kept: []seat{at}, Bytes: 100e9, Largest: 100e9}
	small := onceGroup{Site: oPool, Kept: []seat{at}, Bytes: 0.5e9, Largest: 1e6, Public: true}
	for _, x := range []struct {
		groups       []onceGroup
		arrived      float64
		share, bytes float64
		text         string
	}{
		{[]onceGroup{lost}, 200e9, 0.5, 100e9, "About 222 Mbps from site-105 count nowhere."},
		{[]onceGroup{lost}, 0, 1, 100e9, "About 222 Mbps from"},
		{[]onceGroup{lost, small}, 200e9, 0.66, 132e9, "About 293 Mbps from"},
		{[]onceGroup{small}, 20e9, 1, 20e9, "About 44.4 Mbps from"}, // the sample can say too much
		{[]onceGroup{{Site: oPool, Kept: []seat{at}, Bytes: 1e9, Largest: 1e6}}, 128e9, 0.5, 64e9, "About 142 Mbps from"},
	} {
		found := judgedWith(onceNetwork(), map[seat]float64{at: x.arrived}, nil, x.groups...)
		if len(found) != 1 || math.Abs(found[0].Share-x.share) > 0.001 || math.Abs(found[0].Bytes/x.bytes-1) > 0.001 || !strings.HasPrefix(found[0].Text, x.text) {
			t.Errorf("want %g and %g bytes: %+v", x.share, x.bytes, found)
		}
	}

	hub := onceAt(12, 1) // the large sender counts once there, and many small ones twice
	twice := onceGroup{Site: oS01, Counted: []seat{onceAt(11, 1), hub}, Same: true, Exact: true, Judged: true, Bytes: 0.5e9, Largest: 1e6}
	alone := onceGroup{Site: oDC2, Counted: []seat{hub}, Bytes: 32e9, Largest: 32e9}
	found := judgedWith(onceNetwork(), map[seat]float64{hub: 50e9}, nil, twice, alone)
	i := slices.IndexFunc(found, func(x apitypes.CountedOnceFinding) bool { return x.Interface.Id == "121" })
	if i < 0 || math.Abs(found[i].Share-0.5) > 0.002 || math.Abs(found[i].Bytes/25e9-1) > 0.004 {
		t.Errorf("%+v", found)
	}
}

// A list of sites takes away what the other ones send. So it has each site that counts nowhere else, however small, and the text names what has no room in it.
func TestAListOfSitesLosesNoneInSilence(t *testing.T) {
	network := func(small int) (*model.Settings, []onceGroup) {
		s := onceNetwork()
		groups := []onceGroup{{Site: oDC2, Counted: []seat{onceAt(11, 1), onceAt(12, 1)}, Same: true, Exact: true, Judged: true, Bytes: 40}, {Site: oDC1, Counted: []seat{onceAt(11, 1)}, Bytes: 40}}
		for i := range small {
			id := uint32(200 + i)
			s.Sites = append(s.Sites, model.Site{ID: id, Kind: model.FieldSite})
			groups = append(groups, onceGroup{Site: id, Counted: []seat{onceAt(11, 1)}, Bytes: 20 / float64(small)})
		}
		return s, groups
	}
	atHub := func(found []apitypes.CountedOnceFinding) apitypes.CountedOnceFinding {
		t.Helper()
		i := slices.IndexFunc(found, func(x apitypes.CountedOnceFinding) bool { return x.Interface.Id == "111" })
		if i < 0 {
			t.Fatalf("no finding at the hub of DC1: %+v", found)
		}
		return found[i]
	}
	s, groups := network(40)
	if x := atHub(judged(s, groups...)); x.Mend.Field != "only_sites" || len(x.Mend.Sites) != 41 || strings.Contains(x.Next, "counts nowhere") {
		t.Errorf("40 small sites: %d in the list, %s", len(x.Mend.Sites), x.Next)
	}
	s, groups = network(80)
	if x := atHub(judged(s, groups...)); len(x.Mend.Sites) != mostOnly || !strings.HasSuffix(x.Next, " But then 7.8% of what counts here counts nowhere. It comes from 31 sites that the list lacks.") {
		t.Errorf("80 small sites: %d in the list, %s", len(x.Mend.Sites), x.Next)
	}

	// Most of what S01 sends has counted before, and some has not. The list leaves it out, or nothing changes, and the text says so.
	s, groups = network(0)
	groups = append(groups, onceGroup{Site: oS01, Counted: []seat{onceAt(11, 1), onceAt(14, 1)}, Same: true, Exact: true, Judged: true, Bytes: 15}, onceGroup{Site: oS01, Counted: []seat{onceAt(11, 1)}, Bytes: 5})
	if x := atHub(judged(s, groups...)); slices.Contains(sitesOf(t, x), oS01) || !strings.HasSuffix(x.Next, "But then 5.0% of what counts here counts nowhere. It comes from 1 site that the list lacks.") {
		t.Errorf("a site with both: %+v", x)
	}
	groups[len(groups)-1].Bytes = 0.5 // what the other router lost
	if x := atHub(judged(s, groups...)); slices.Contains(sitesOf(t, x), oS01) || strings.Contains(x.Next, "But then") {
		t.Errorf("a site that counts twice there, but for a rest: %+v", x)
	}
	groups[len(groups)-1].Bytes = 5
	s.Interfaces[0].Only = []uint32{oDC1, oDC2, oS01} // and where people named it
	if x := atHub(judged(s, groups...)); !slices.Equal(sitesOf(t, x), []uint32{oDC1, oDC2}) || !strings.HasSuffix(x.Next, "It comes from 1 site that the list lacks.") {
		t.Errorf("a named site with both: %+v", x)
	}
}

// The outer packets of a tunnel are no traffic of a site: the inner ones count. And what a router sends itself enters nowhere. So neither is lost.
func TestWhatARouterSendsItselfIsNotLost(t *testing.T) {
	w := &world{bench: newBench(t)}
	hour := w.clock.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour)
	s := onceNetwork()
	s.Routers = append(s.Routers, model.Router{ID: 14, Site: oS01, Address: ip("192.0.2.14")})
	s.Interfaces = append(s.Interfaces, model.Interface{ID: 141, Router: 14, Role: model.RoleHosts, Indexes: []model.IndexPeriod{{Index: 1}}, Addresses: []netip.Addr{ip("198.18.4.1"), ip("2001:db8:4::1")}})
	batch := &spool.Batch{Number: 1, Collector: 1}
	send := func(src, dst string, protocol uint8, from, to uint16) {
		at := hour.Add(20 * time.Minute).UnixMilli()
		batch.Flows = append(batch.Flows, model.Flow{Record: model.Record{Router: 11, InIf: 2, Start: at, End: at + 1000, Exported: at + 1000, Received: at + 1000, Src: ip(src), Dst: ip(dst), SrcPort: from, DstPort: to, Protocol: protocol, Packets: 100, Bytes: 100_000},
			SrcFacts: model.Facts{Site: oS01, Scope: model.ScopeRegisteredRaw}, DstFacts: model.Facts{Site: oDC1, Scope: model.ScopePrivate}, InRole: model.RoleWAN, Mark: model.Kept})
	}
	for _, protocol := range []uint8{4, 41, 47, 50} {
		send("198.18.4.200", "192.0.2.1", protocol, 0, 0)
	}
	for _, port := range []uint16{500, 4500, 4501} {
		send("198.18.4.200", "192.0.2.1", 17, port, 30_000)
		send("198.18.4.200", "192.0.2.1", 17, 30_000, port)
	}
	for _, own := range []string{"192.0.2.14", "198.18.4.1", "2001:db8:4::1"} { // SNMP, syslog, flows
		send(own, "198.18.1.9", 17, 161, 40_000)
	}
	right := len(batch.Flows)
	send("198.18.4.9", "198.18.1.9", 17, 161, 40_000)
	send("198.18.4.9", "198.18.1.9", 6, 40_001, 4500)
	w.put(batch)
	lost := int64(0)
	for _, g := range w.groupsBy(s, hour, 1) {
		if len(g.Kept) > 0 {
			lost += g.Number
		}
	}
	if lost != 2 || right != 13 {
		t.Errorf("%d conversations are lost, want the 2 of a host", lost)
	}
}

// S01 has routers that count all that it sends, and a VPN to the firewall of DC2 as a second way in. What comes by the VPN counts nowhere. The site must not lie behind that
// firewall: then its own routers would count nothing.
func TestASecondWayInByAFirewall(t *testing.T) {
	s := onceNetwork()
	s.Routers = append(s.Routers, model.Router{ID: 14, Site: oS01})
	s.Interfaces = append(s.Interfaces, model.Interface{ID: 141, Router: 14, Role: model.RoleHosts, Indexes: []model.IndexPeriod{{Index: 1}}})
	lost := onceGroup{Site: oS01, Far: oDC2, Kept: []seat{onceAt(22, 3)}, Bytes: 50}
	advice := func(x apitypes.CountedOnceFinding) bool {
		return x.Kind == "nowhere" && x.Interface.Id == "223" && x.Mend.Field == "" && strings.Contains(x.Next, "site-104 counts elsewhere too. Give what comes in there a site of its own.")
	}
	if found := judgedWith(s, nil, []uint32{oS01}, lost); len(found) != 1 || !advice(found[0]) {
		t.Errorf("nothing else of the site is in the sample: %+v", found)
	}
	if found := judgedWith(s, nil, []uint32{oS01}, lost, onceGroup{Site: oS01, Counted: []seat{onceAt(14, 1)}, Bytes: 50}); len(found) != 1 || !advice(found[0]) {
		t.Errorf("half of it counts at home: %+v", found)
	}
	if found := judgedWith(s, nil, nil, lost); len(found) != 0 {
		t.Errorf("its own routers did not report all: %+v", found)
	}
	lost.Back = true
	if found := judgedWith(s, nil, []uint32{oS01}, lost); len(found) != 0 {
		t.Errorf("the firewall turned it back, so it came in elsewhere: %+v", found)
	}
	lost.Back = false
	lost.Far, lost.Kept = oDC3, []seat{onceAt(12, 2), onceAt(23, 3)}
	if found := judgedWith(s, nil, []uint32{oS01}, lost); len(found) != 1 || found[0].Interface.Id != "122" || !strings.Contains(found[0].Next, "The routers of site-104 did not say where it entered.") {
		t.Errorf("it came over the WAN first: %+v", found)
	}
}

// Two hubs share a server network, and both name its sites. Without the addresses of the second hub the first one cannot know that the second one counts the packet: that
// can be mended.
func TestAHubWithoutAddressesCanBeMended(t *testing.T) {
	s := onceNetwork()
	for i := range s.Interfaces {
		if x := &s.Interfaces[i]; x.Role == model.RoleHosts {
			x.Only = []uint32{oDC1, oDC2}
			x.Addresses = []netip.Addr{netip.AddrFrom4([4]byte{198, 19, byte(x.Router), 1})}
		}
	}
	twice := onceGroup{Site: oDC1, Counted: []seat{onceAt(11, 1), onceAt(12, 1)}, Same: true, Exact: true, Judged: true, Bytes: 100}
	if found := judged(s, twice); len(found) != 1 || !strings.Contains(found[0].Next, "No setting mends that") {
		t.Errorf("all addresses are there: %+v", found)
	}
	s.Interfaces[3].Addresses = nil
	if found := judged(s, twice); len(found) != 1 || found[0].Interface.Id != "121" || !strings.Contains(found[0].Next, "Give each interface toward hosts all its addresses") || strings.Contains(found[0].Next, "of this site") {
		t.Errorf("the second hub has no address: %+v", found)
	}
	r := model.Record{Router: 11, InIf: 1, OutIf: 1, NextHop: ip("198.19.12.1"), Exported: onceHour.UnixMilli(), Received: onceHour.UnixMilli(), Packets: 1, Bytes: 100}
	for _, given := range []bool{false, true} { // and the advice is right
		if given {
			s.Interfaces[3].Addresses = []netip.Addr{r.NextHop}
		}
		c := counting.New(s)
		in, role := c.Input(&r)
		if got := c.Mark(&r, in, role, model.Facts{Site: oDC1, Scope: model.ScopePrivate}, model.Facts{Site: oS01, Scope: model.ScopePrivate}); (got == model.Kept) != given {
			t.Errorf("addresses %t: the first hub gives the mark %d", given, got)
		}
	}
}
