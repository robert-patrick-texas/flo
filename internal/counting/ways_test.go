package counting

import (
	"math/rand/v2"
	"net/netip"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/counting/madeup"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// The sites of the cases 28 to 38 in contract/flows.md.
const wS01, wS02, wS05, wDC1, wDC2, wDC3, wCloud, wPool = 201, 202, 205, 211, 212, 213, 220, 230

var ports = map[string]uint32{"hosts": 1, "wan": 2, "firewall": 3, "router": 4, "router2": 5, "cloud": 6}

// waysNetwork is that network. The server networks of the three data centers are one: each hub has an address of it.
func waysNetwork() *model.Settings {
	s := &model.Settings{Sites: []model.Site{{ID: wS01, Kind: model.FieldSite}, {ID: wS02, Kind: model.FieldSite}, {ID: wS05, Kind: model.FieldSite}, {ID: wDC1, Kind: model.Gateway}, {ID: wDC2, Kind: model.Gateway},
		{ID: wDC3, Kind: model.Gateway}, {ID: wCloud, Kind: model.DataCenter}, {ID: wPool, Kind: model.FieldSite, Gateways: []uint32{wDC1, wDC2}}}}
	router := func(id, site uint32, names string) {
		s.Routers = append(s.Routers, model.Router{ID: id, Site: site})
		for _, name := range strings.Fields(names) {
			x := model.Interface{ID: id*10 + ports[name], Router: id, Indexes: always(ports[name])}
			_ = x.Role.UnmarshalText([]byte(strings.TrimSuffix(name, "2")))
			x.Addresses = []netip.Addr{netip.AddrFrom4([4]byte{198, 19, byte(id), byte(ports[name])})}
			switch {
			case name == "hosts" && site >= wDC1:
				x.Only = []uint32{wDC1, wDC2, wDC3}
				x.Addresses = append(x.Addresses, netip.MustParseAddr("fe80::"+string('a'+rune(site-wDC1))))
			case name == "cloud":
				x.Only = []uint32{wCloud}
			}
			s.Interfaces = append(s.Interfaces, x)
		}
	}
	for id, site := range map[uint32]uint32{1: wS01, 2: wS02} {
		router(id, site, "hosts wan")
	}
	router(5, wS05, "hosts wan firewall")
	for i, site := range []uint32{wDC1, wDC2, wDC3} {
		router(11+uint32(i), site, "hosts wan router router2") // the hub
		router(21+uint32(i), site, "router firewall")          // the inside router
	}
	router(31, wCloud, "cloud router") // the cloud edge at DC1
	router(32, wCloud, "cloud router")
	return s
}

func private(site uint32) model.Facts { return model.Facts{Site: site, Scope: model.ScopePrivate} }

// public is a public address that the firewall of a site translates.
func public(site uint32) model.Facts { return model.Facts{Site: site, Scope: model.ScopeFirewallNAT} }

// pass is a packet at one router: the interface that it arrives on, and the router and its interface that it goes on to.
type pass struct {
	router uint32
	in     string
	next   string // "12 hosts": an interface of router 12. An address is itself
	dst    model.Facts
	want   model.Mark
}

// The numbers 28 to 38 of contract/flows.md.
func TestSeveralWaysIn(t *testing.T) {
	const c, k = model.Counted, model.Kept
	s01, s02, s05, pool, cloud, dc1 := private(wS01), private(wS02), private(wS05), private(wPool), private(wCloud), private(wDC1)
	for _, x := range []struct {
		name string
		src  model.Facts
		way  []pass
	}{
		{"28: a person of the pool comes in at DC2", pool, []pass{{22, "firewall", "12 router", private(wDC2), c}, {12, "router", "", private(wDC2), k}}},
		{"28: the same at DC1", pool, []pass{{21, "firewall", "11 router", dc1, c}, {11, "router", "", dc1, k}}},
		{"29: to a public address of DC1, in at DC2", pool, []pass{{22, "firewall", "12 router", public(wDC1), k}, {12, "router", "11 wan", public(wDC1), k}, {11, "wan", "21 router", public(wDC1), k},
			{21, "router", "", public(wDC1), k}, {21, "firewall", "11 router", dc1, c}, {11, "router", "", dc1, k}}},
		{"29: over the server network", pool, []pass{{22, "firewall", "12 router", public(wDC1), k}, {12, "router", "11 hosts", public(wDC1), k}, {11, "hosts", "21 router", public(wDC1), k},
			{21, "router", "", public(wDC1), k}, {21, "firewall", "11 router", dc1, c}, {11, "router", "", dc1, k}}},
		{"29: at DC1, whose firewall let it in without a new address", pool, []pass{{21, "firewall", "11 router", public(wDC1), c}, {11, "router", "", public(wDC1), k}}},
		{"30: to a public address of DC3, which is none of its gateways", pool, []pass{{22, "firewall", "12 router", public(wDC3), c}, {12, "router", "13 wan", public(wDC3), k}, {13, "wan", "23 router", public(wDC3), k},
			{23, "router", "", public(wDC3), k}, {23, "firewall", "13 router", private(wDC3), k}}},
		{"31: S01 to the cloud, out by DC1", s01, []pass{{1, "hosts", "11 wan", cloud, c}, {11, "wan", "31 router", cloud, k}, {31, "router", "", cloud, k}}},
		{"31: the answer comes in at DC2", cloud, []pass{{32, "cloud", "12 router2", s01, c}, {12, "router2", "1 wan", s01, k}, {1, "wan", "", s01, k}}},
		{"32: S01 to DC2 by DC1 and the cloud between the two", s01, []pass{{1, "hosts", "11 wan", private(wDC2), c}, {11, "wan", "31 router", private(wDC2), k}, {31, "router", "", private(wDC2), k},
			{32, "cloud", "12 router2", private(wDC2), k}, {12, "router2", "", private(wDC2), k}}},
		{"33: S01 to the cloud, by DC1 and the server network to DC2", s01, []pass{{1, "hosts", "11 wan", cloud, c}, {11, "wan", "12 hosts", cloud, k}, {12, "hosts", "32 router", cloud, k}, {32, "router", "", cloud, k}}},
		{"34: a server of DC1 whose way out is the hub of DC2", dc1, []pass{{12, "hosts", "1 wan", s01, c}, {1, "wan", "", s01, k}}},
		{"35: a server of DC1 by its hub, and then the hub of DC2", dc1, []pass{{11, "hosts", "12 hosts", s01, k}, {12, "hosts", "1 wan", s01, c}, {1, "wan", "", s01, k}}},
		{"35: in IPv6, by the link-local address", dc1, []pass{{11, "hosts", "fe80::b", s01, k}, {12, "hosts", "1 wan", s01, c}, {1, "wan", "", s01, k}}},
		{"36: S01 to the Internet, out by DC1", s01, []pass{{1, "hosts", "11 wan", outside, c}, {11, "wan", "21 router", outside, k}, {21, "router", "", outside, k}}},
		{"36: the answer comes in at DC2 and crosses to DC1", outside, []pass{{22, "firewall", "12 router", s01, c}, {12, "router", "11 hosts", s01, k}, {11, "hosts", "1 wan", s01, k}, {1, "wan", "", s01, k}}},
		{"37: S02 to the same address by DC2", s02, []pass{{2, "hosts", "12 wan", outside, c}, {12, "wan", "22 router", outside, k}, {22, "router", "", outside, k}}},
		{"37: S05 to it by its own line", s05, []pass{{5, "hosts", "", outside, c}}},
		{"37: the answer to S05", outside, []pass{{5, "firewall", "", s05, c}}},
		{"38: the other part of the load, over DC2", s01, []pass{{1, "hosts", "12 wan", outside, c}, {12, "wan", "22 router", outside, k}, {22, "router", "", outside, k}}},
	} {
		c := New(waysNetwork())
		for i, p := range x.way {
			r := &model.Record{Router: p.router, InIf: ports[p.in], OutIf: 9, Exported: at, Dst: netip.MustParseAddr("198.18.1.9")}
			if router, name, two := strings.Cut(p.next, " "); two {
				id := map[string]byte{"1": 1, "11": 11, "12": 12, "13": 13, "21": 21, "22": 22, "23": 23, "31": 31, "32": 32}[router]
				r.NextHop = netip.AddrFrom4([4]byte{198, 19, id, byte(ports[name])})
				if r.OutIf = 2; name == "hosts" {
					r.OutIf = 1 // the two are on one network
				}
			} else if p.next != "" {
				r.NextHop, r.OutIf = netip.MustParseAddr(p.next), 1
			}
			if in, role := c.Input(r); c.Mark(r, in, role, x.src, p.dst) != p.want {
				t.Errorf("%s: at %d, on %s, which is number %d: %s, want %s", x.name, p.router, p.in, i+1, c.Mark(r, in, role, x.src, p.dst), p.want)
			}
		}
	}
}

// The next router at another site counts it only when its interface names this source, and when it is on the way.
func TestTheNextRouterAtAnotherSite(t *testing.T) {
	for _, x := range []struct {
		name   string
		change func(*model.Settings)
		src    uint32
		next   string
		out    uint32
		want   model.Mark
	}{
		{"it names the source", nil, wDC1, "198.19.12.1", 1, model.Kept},
		{"in IPv6", nil, wDC1, "fe80::b", 1, model.Kept},
		{"a source that it does not name, and this one does not either", nil, wS01, "198.19.12.1", 1, model.Kept},
		{"a source that this one alone names", func(s *model.Settings) { port(s, 12).Only = []uint32{wDC2} }, wDC1, "198.19.12.1", 1, model.Counted},
		{"it names no site at all", func(s *model.Settings) { port(s, 12).Only = nil }, wDC1, "198.19.12.1", 1, model.Counted},
		{"it is retired", func(s *model.Settings) { routerOf(s, 12).Retired = true }, wDC1, "198.19.12.1", 1, model.Counted},
		{"it has another role", func(s *model.Settings) { port(s, 12).Role = model.RoleRouter }, wDC1, "198.19.12.1", 1, model.Counted},
		{"this one is retired, as its records of before are", func(s *model.Settings) { routerOf(s, 11).Retired = true }, wDC1, "198.19.12.1", 1, model.Kept},
		{"its own address", nil, wDC1, "198.19.11.1", 1, model.Counted},
		{"its interface to the WAN", nil, wDC1, "198.19.12.2", 2, model.Counted},
		{"the same link-local address on the WAN is that of a carrier", nil, wDC1, "fe80::b", 2, model.Counted},
		{"the same link-local address in the cloud is that of its provider", cloudAtTheHub, wDC1, "fe80::b", 6, model.Counted},
		{"its address on the server network, but the way there is the WAN", nil, wDC1, "198.19.12.1", 2, model.Counted},
		{"its address on the server network, but the way there is the cloud", cloudAtTheHub, wDC1, "198.19.12.1", 6, model.Counted},
		{"nobody knows the interface that it leaves by", nil, wDC1, "198.19.12.1", 9, model.Kept},
		{"a link-local address, and nobody has said yet what enters here", func(s *model.Settings) { port(s, 11).Only = nil }, wDC1, "fe80::b", 1, model.Kept},
		{"a link-local address, and that one does not name this site", func(s *model.Settings) { port(s, 12).Only = []uint32{wDC2, wDC3} }, wDC3, "fe80::b", 1, model.Kept},
		{"a link-local address of a network that this site is not on", func(s *model.Settings) { port(s, 12).Only, port(s, 11).Only = []uint32{wDC2, wDC3}, nil }, wDC3, "fe80::b", 1, model.Counted},
		{"a site of its own, on a network of both", func(s *model.Settings) { routerOf(s, 12).Site, port(s, 11).Only = wDC1, nil }, wDC1, "fe80::b", 1, model.Kept},
		{"an address that its own site has between two routers, and this goes there", twoKinds, wDC1, "198.19.12.1", 4, model.Counted},
		{"the same address, over the server network", twoKinds, wDC1, "198.19.12.1", 1, model.Kept},
		{"the source of now is a site behind a firewall", nil, wPool, "198.19.12.1", 1, model.Kept},
	} {
		s := waysNetwork()
		if x.change != nil {
			x.change(s)
		}
		c, r := New(s), &model.Record{Router: 11, InIf: 1, OutIf: x.out, Exported: at, NextHop: netip.MustParseAddr(x.next)}
		if in, role := c.Input(r); c.Mark(r, in, role, private(x.src), private(wS01)) != x.want {
			t.Errorf("%s: %s, want %s", x.name, c.Mark(r, in, role, private(x.src), private(wS01)), x.want)
		}
	}
}

// twoKinds gives the inside router of DC1 the address that the hub of DC2 has on the server network.
func twoKinds(s *model.Settings) {
	i := slices.IndexFunc(s.Interfaces, func(x model.Interface) bool { return x.ID == 21*10+ports["router"] })
	s.Interfaces[i].Addresses = append(s.Interfaces[i].Addresses, netip.MustParseAddr("198.19.12.1"))
}

// cloudAtTheHub gives the hub of DC1 an interface to the cloud.
func cloudAtTheHub(s *model.Settings) {
	s.Interfaces = append(s.Interfaces, model.Interface{ID: 11*10 + ports["cloud"], Router: 11, Role: model.RoleCloud, Indexes: always(ports["cloud"]), Only: []uint32{wCloud}})
}

// port gives the interface of a router with the role hosts.
func port(s *model.Settings, router uint32) *model.Interface {
	return &s.Interfaces[slices.IndexFunc(s.Interfaces, func(x model.Interface) bool { return x.ID == router*10+1 })]
}

func routerOf(s *model.Settings, id uint32) *model.Router {
	return &s.Routers[slices.IndexFunc(s.Routers, func(x model.Router) bool { return x.ID == id })]
}

// What a site sends is complete only when every router reports where it can enter: those of all its gateways, and each one with an interface that names it.
func TestTheCoverageOfSeveralWays(t *testing.T) {
	s := waysNetwork()
	c := New(s)
	for id, want := range map[uint32]model.RouterPart{
		11: {Site: wDC1, Out: true, In: true, Behind: []uint32{wDC2, wDC3}}, // each hub counts what the servers of all three send
		12: {Site: wDC2, Out: true, In: true, Behind: []uint32{wDC1, wDC3}},
		21: {Site: wDC1, Out: true, In: true, Behind: []uint32{wPool}},
		22: {Site: wDC2, Out: true, In: true, Behind: []uint32{wPool}},
		23: {Site: wDC3, Out: true, In: true},
		31: {Site: wCloud, Out: true, In: true},
		1:  {Site: wS01, Out: true},
	} {
		if got := c.Part(id, want.Site, at/minute); got.Site != want.Site || got.Out != want.Out || got.In != want.In || got.Line != want.Line || !slices.Equal(got.Behind, want.Behind) {
			t.Errorf("router %d: %+v, want %+v", id, got, want)
		}
	}
	all := Counters(s)
	for site, want := range map[uint32][]uint32{wPool: {21, 22}, wDC1: {11, 12, 13, 21}, wDC3: {11, 12, 13, 23}, wCloud: {31, 32}, wS05: {5}} {
		if !slices.Equal(all[site], want) {
			t.Errorf("site %d is counted by %d, want %d", site, all[site], want)
		}
	}

	port(s, 11).Only = []uint32{wCloud, wPool, 999} // it counts nothing of its own site, and of a site behind a firewall only the firewall does
	if got := New(s).Part(11, wDC1, at/minute); got.Out || !got.In || !slices.Equal(got.Behind, []uint32{wCloud}) {
		t.Errorf("a router that names a cloud only: %+v", got)
	}
	port(s, 11).Indexes[0].From = port(s, 11).Indexes[0].From.AddDate(100, 0, 0)
	if got := New(s).Part(11, wDC1, at/minute); got.Out || got.In || got.Behind != nil {
		t.Errorf("before it had the index: %+v", got)
	}
	port(s, 11).Indexes = nil
	if got := New(s).Part(11, wDC1, at/minute); !slices.Equal(got.Behind, []uint32{wCloud}) {
		t.Errorf("with an index that nobody knows, its records are missing: %+v", got)
	}
}

// TestEachPacketCountsOnceWithSeveralWays: in random networks with several ways in, each packet counts once, whatever way it takes: but for the
// one kind that contract/flows.md names. FLO_TEST_PACKETS makes it longer.
func TestEachPacketCountsOnceWithSeveralWays(t *testing.T) {
	packets, _ := strconv.Atoi(os.Getenv("FLO_TEST_PACKETS"))
	seen, total := map[int]int{}, 0
	for seed := uint64(0); seed < 400 || total < packets; seed++ {
		w := madeup.Several(rand.New(rand.NewPCG(seed, 86)))
		c := New(&w.Settings)
		for range 200 {
			x := w.Trip()
			if n := often(c, x); n != x.Often {
				t.Fatalf("network %d: a packet of %s counts %d times, want %d: %+v", seed, x.About, n, x.Often, x)
			}
			seen[x.Often]++
			total++
		}
	}
	t.Logf("of %d packets, by how often they count: %v", total, seen)
	if seen[0] > 0 || seen[1] < total*98/100 || seen[2] == 0 {
		t.Errorf("of %d packets, by how often they count: %v", total, seen)
	}
}

// TestNothingChangesWithoutTheNewSettings: a flo whose settings name one gateway for a site at most, and no sites at an interface, gives each record the
// mark that it gave before, and each site the coverage.
func TestNothingChangesWithoutTheNewSettings(t *testing.T) {
	marks := map[model.Mark]int{}
	for seed := range uint64(600) {
		r := rand.New(rand.NewPCG(seed, 87))
		w, packet := madeup.New(r), (*madeup.World).Packet
		if seed%2 == 1 {
			w, packet = madeup.Several(r), (*madeup.World).Trip
			w.Plain()
		}
		for range 3 {
			now, before := New(&w.Settings), newOlder(&w.Settings)
			for range 100 {
				x := packet(w)
				for _, r := range x.Records(0, at) {
					in, role := now.Input(&r)
					mark, want := now.Mark(&r, in, role, x.Src, x.To(&r)), before.Mark(&r, in, role, x.Src)
					if mark != want {
						t.Fatalf("network %d: a record of %s is %s, and was %s: %+v", seed, x.About, mark, want, r)
					}
					marks[mark]++
				}
			}
			for _, x := range w.Settings.Routers {
				for _, site := range w.Settings.Sites {
					if got, want := now.Part(x.ID, site.ID, at/minute), before.Part(x.ID, site.ID, at/minute); !reflect.DeepEqual(got, want) {
						t.Fatalf("network %d: router %d at %d counts %+v, and before %+v", seed, x.ID, site.ID, got, want)
					}
				}
			}
			if got, want := Counters(&w.Settings), olderCounters(&w.Settings); !reflect.DeepEqual(got, want) {
				t.Fatalf("network %d: the sites are counted by %v, and before by %v", seed, got, want)
			}
			w.Change()
			w.Remeasure()
		}
	}
	if len(marks) < 3 {
		t.Errorf("the networks lack a mark: %v", marks)
	}
}

// Two routers at one firewall share the list of the sites behind it, and each one has names of its own beside them.
func TestThePartsOfTwoRoutersStayApart(t *testing.T) {
	s := waysNetwork()
	for id := uint32(231); id <= 233; id++ { // so that the list has room for one more
		s.Sites = append(s.Sites, model.Site{ID: id, Kind: model.FieldSite, Gateways: []uint32{wDC1}})
	}
	s.Sites = s.Sites[:len(s.Sites)-1]
	s.Routers = append(s.Routers, model.Router{ID: 24, Site: wDC1})
	s.Interfaces = append(s.Interfaces, model.Interface{ID: 243, Router: 24, Role: model.RoleFirewall, Indexes: always(3)}, model.Interface{ID: 241, Router: 24, Role: model.RoleHosts, Indexes: always(1), Only: []uint32{wDC2}},
		model.Interface{ID: 211, Router: 21, Role: model.RoleHosts, Indexes: always(1), Only: []uint32{wDC3}})
	c := New(s)
	one, two := c.Part(21, wDC1, at/minute), c.Part(24, wDC1, at/minute)
	if !slices.Equal(one.Behind, []uint32{wPool, 231, 232, wDC3}) || !slices.Equal(two.Behind, []uint32{wPool, 231, 232, wDC2}) {
		t.Errorf("one counts %d, and the other %d", one.Behind, two.Behind)
	}
}

// A hub can have a hundred VLANs that name the same sites, each with some addresses. The question for the stored flows stays far below the 256 KB that the
// flow database takes.
func TestTheQuestionStaysShort(t *testing.T) {
	s := waysNetwork()
	var list []*model.Interface
	for _, router := range []uint32{11, 12, 13} {
		for i := range uint32(100) {
			a := byte(router)
			s.Interfaces = append(s.Interfaces, model.Interface{ID: router*1000 + i, Router: router, Role: model.RoleHosts, Indexes: always(100 + i), Only: []uint32{wDC1, wDC2, wDC3},
				Addresses: []netip.Addr{netip.AddrFrom4([4]byte{198, 18, a, byte(i)}), netip.AddrFrom16([16]byte{0x20, 1, 0xd, 0xb8, 14: a, 15: byte(i)}), netip.AddrFrom16([16]byte{0xfe, 0x80, 14: a, 15: byte(i)})}})
		}
	}
	for i := range s.Interfaces {
		if s.Interfaces[i].Router == 11 {
			list = append(list, &s.Interfaces[i])
		}
	}
	if n := len(New(s).Otherwise(list...)); n > 200_000 {
		t.Errorf("the question has %d bytes", n)
	}
}
