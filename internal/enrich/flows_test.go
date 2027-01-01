package enrich

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// seen is one record of a flow: the router, the interfaces, and the next hop as "router:interface".
type seen struct {
	router   string
	in, out  uint32
	next     string // the router, on its interface via
	via      uint32
	src, dst string // where they differ from those of the flow
	left     bool   // the router made the record as the packet left
	want     model.Mark
}

const (
	counted, kept, outsideOnly, extra = model.Counted, model.Kept, model.Outside, model.Extra
)

// flow is one row of the table in contract/flows.md. row is what site_pair gets, or "" when nothing counts.
type flow struct {
	name     string
	src, dst string
	row      string
	by       []seen
}

var flows = []flow{
	{"1 a PC in S01 to a server in DC1", "s01", "dc", "S01 > DC1", []seen{{router: "s01-r01", in: 1, out: 2, next: "hub", via: 2, want: counted}, {router: "hub", in: 2, out: 1, want: kept}}},
	{"2 the server's answer", "dc", "s01", "DC1 > S01", []seen{{router: "hub", in: 1, out: 2, next: "s01-r01", via: 2, want: counted}, {router: "s01-r01", in: 2, out: 1, want: kept}}},
	{"3 a PC in S01 to the Internet", "s01", "net", "S01 > outside", []seen{{router: "s01-r01", in: 1, out: 2, want: counted}, {router: "hub", in: 2, out: 3, next: "inside", via: 1, want: kept},
		{router: "inside", in: 1, out: 2, want: kept}, {router: "edge1", in: 1, out: 2, src: "nat", want: outsideOnly}}},
	{"4 the Internet's answer", "net", "s01", "outside > S01", []seen{{router: "edge1", in: 2, out: 1, dst: "nat", want: outsideOnly}, {router: "inside", in: 2, out: 1, next: "hub", via: 3, want: counted},
		{router: "hub", in: 3, out: 2, want: kept}, {router: "s01-r01", in: 2, out: 1, want: kept}}},
	{"5 S01 to S02", "s01", "s02", "S01 > S02", []seen{{router: "s01-r01", in: 1, out: 2, want: counted}, {router: "s02-r01", in: 2, out: 1, want: kept}}},
	{"6 between two subnets of S01", "s01", "s01b", "S01 > S01", []seen{{router: "s01-r01", in: 1, out: 1, want: counted}}},
	{"7 by r02 over the LAN to r01", "s01", "dc", "S01 > DC1", []seen{{router: "s01-r02", in: 1, out: 1, next: "s01-r01", via: 1, want: kept}, {router: "s01-r01", in: 1, out: 2, next: "hub", via: 2, want: counted},
		{router: "hub", in: 2, out: 1, want: kept}}},
	{"8 a PC in S10 to DC1", "s10", "dc", "S10 > DC1", []seen{{router: "s10-core", in: 1, out: 2, next: "s10-edge", via: 1, want: counted}, {router: "s10-edge", in: 1, out: 2, want: kept}, {router: "hub", in: 2, out: 1, want: kept}}},
	{"9 a cloud server to S01", "cloud", "s01", "CLOUD > S01", []seen{{router: "cloud-edge", in: 1, out: 2, next: "hub", via: 4, want: counted}, {router: "hub", in: 4, out: 2, want: kept}, {router: "s01-r01", in: 2, out: 1, want: kept}}},
	{"10 the Internet to a published server", "net", "dc", "outside > DC1", []seen{{router: "edge1", in: 2, out: 1, dst: "published", want: outsideOnly}, {router: "inside", in: 2, out: 1, want: counted}, {router: "hub", in: 3, out: 1, want: kept}}},
	{"11 S01 to the public address of that server", "s01", "published", "S01 > DC1", []seen{{router: "s01-r01", in: 1, out: 2, want: counted}, {router: "hub", in: 2, out: 3, want: kept}, {router: "inside", in: 1, out: 2, want: kept},
		{router: "inside", in: 2, out: 1, dst: "dc", want: kept}, {router: "hub", in: 3, out: 1, dst: "dc", want: kept}}},
	{"12 S02 through a tunnel over the WAN", "s02", "dc", "S02 > DC1", []seen{{router: "s02-r01", in: 1, out: 2, want: counted}, {router: "hub", in: 2, src: "s02tunnel", dst: "dctunnel", want: kept}, {router: "hub", in: 5, out: 1, want: kept}}},
	{"13 multicast from a camera in S01", "s01", "group", "S01 > none", []seen{{router: "s01-r01", in: 1, out: 2, want: counted}, {router: "hub", in: 2, out: 1, want: kept}}},
	{"14 a partner behind a VPN to the firewall", "partner", "dc", "outside > DC1", []seen{{router: "inside", in: 2, out: 1, want: counted}, {router: "hub", in: 3, out: 1, want: kept}}},
	{"15 a private address that no range covers", "stray", "dc", "unknown > DC1", []seen{{router: "s01-r01", in: 1, out: 2, want: counted}, {router: "hub", in: 2, out: 1, want: kept}}},
	{"16 a server in DC1 to the Internet", "dc", "net", "DC1 > outside", []seen{{router: "hub", in: 1, out: 3, next: "inside", via: 1, want: counted}, {router: "inside", in: 1, out: 2, want: kept}, {router: "edge1", in: 1, out: 2, src: "nat", want: outsideOnly}}},
	{"17 the Internet to S05 by its own line", "net", "s05pub", "outside > S05", []seen{{router: "s05-r01", in: 3, out: 1, want: counted}}},
	{"18 S02 through a tunnel over the Internet", "s02", "dc", "S02 > DC1", []seen{{router: "s02-r01", in: 1, out: 2, want: counted}, {router: "edge1", in: 2, out: 1, src: "s02pub", dst: "published", want: outsideOnly},
		{router: "inside", in: 2, out: 1, src: "s02pub", dst: "dctunnel", want: kept}, {router: "hub", in: 3, src: "s02pub", dst: "dctunnel", want: kept}, {router: "hub", in: 5, out: 1, want: kept}}},
	{"19 in by one Internet edge, out by the other", "net", "dc", "outside > DC1", []seen{{router: "edge1", in: 2, out: 3, next: "edge2", via: 3, dst: "published", want: outsideOnly}, {router: "edge2", in: 3, out: 1, dst: "published", want: kept},
		{router: "inside", in: 2, out: 1, want: counted}, {router: "hub", in: 3, out: 1, want: kept}}},
	{"20 a site without a router", "s99", "dc", "", []seen{{router: "hub", in: 2, out: 1, want: kept}}},
	{"21 a person on the VPN to a server in DC1", "vpn", "dc", "VPN1 > DC1", []seen{{router: "inside", in: 2, out: 1, next: "hub", via: 3, want: counted}, {router: "hub", in: 3, out: 1, want: kept}}},
	{"22 the answer of a server in the DMZ to S01", "dmz", "s01", "DMZ1 > S01", []seen{{router: "inside", in: 2, out: 1, next: "hub", via: 3, want: counted}, {router: "hub", in: 3, out: 2, want: kept}, {router: "s01-r01", in: 2, out: 1, want: kept}}},
	{"23 a person on the VPN to the Internet", "vpn", "net", "VPN1 > outside", []seen{{router: "inside", in: 2, out: 2, want: counted}, {router: "edge1", in: 1, out: 2, src: "nat", want: outsideOnly}}},
	{"24 the Internet to a person at S06, measured where it leaves", "net", "s06", "outside > S06", []seen{{router: "s06-r01", in: 4, out: 1, left: true, want: counted}}},
	{"24 the same, and the record has the address of the line", "net", "s06pub", "outside > S06", []seen{{router: "s06-r01", in: 4, out: 1, left: true, want: counted}}},
	{"25 the data center to the same person", "dc", "s06", "DC1 > S06", []seen{{router: "hub", in: 1, out: 2, want: counted}, {router: "s06-r01", in: 3, out: 1, left: true, want: kept}}},
	{"26 one LAN of S06 to the other one", "s06", "s06b", "S06 > S06", []seen{{router: "s06-r01", in: 1, out: 2, want: counted}, {router: "s06-r01", in: 1, out: 2, left: true, want: extra}}},
	{"27 as 24, and the router measures what arrives on the line too", "net", "s06", "outside > S06", []seen{{router: "s06-r01", in: 4, out: 1, dst: "s06pub", want: extra}, {router: "s06-r01", in: 4, out: 1, left: true, want: counted}}},
}

func pick(name, otherwise string, six bool) netip.Addr {
	if name == "" {
		name = otherwise
	}
	if six {
		return netip.MustParseAddr(hosts[name][1])
	}
	return netip.MustParseAddr(hosts[name][0])
}

// records gives what the routers send for flow number n: 1,000 bytes, and n more, so that each flow has its own size.
func (f *flow) records(n int, six bool) (out []model.Record) {
	for _, s := range f.by {
		r := model.Record{Router: routerID(s.router), InIf: s.in, OutIf: s.out, Leaving: s.left, Start: at, End: at + 60_000, Exported: at + 61_000, Protocol: 6, SrcPort: uint16(50000 + n), DstPort: 443,
			Src: pick(s.src, f.src, six), Dst: pick(s.dst, f.dst, six), Bytes: uint64(1000 + n), Packets: 1}
		if s.next != "" {
			r.NextHop = addressOf(s.next, s.via, six)
		}
		out = append(out, r)
	}
	return out
}

// The table of contract/flows.md, row by row, and with it the traffic table of counting.md.
func TestFlows(t *testing.T) {
	s := network(t)
	s.Tags = []model.Tag{{ID: 102, Rules: []model.Rule{{Number: 502, Protocols: []uint8{6}}}}, {ID: 103, Rules: []model.Rule{{Number: 503, Protocols: []uint8{17}}}}}
	e := enricher(t, s)
	for n, f := range flows {
		for _, six := range []bool{false, true} {
			row := ""
			for i, r := range f.records(n, six) {
				var got model.Flow
				e.Enrich(&r, &got)
				if got.Mark != f.by[i].want {
					t.Errorf("%s, IPv6 %t: %s %s from an interface with the role %s, want %s", f.name, six, f.by[i].router, got.Mark, got.InRole, f.by[i].want)
				}
				if got.Mark == counted {
					row += siteCode(got.SrcFacts.Site) + " > " + siteCode(got.DstFacts.Site)
				}
				if got.Record != r || got.Settings != 57 || got.Category != 101 || got.Rule != 501 || !slices.Equal(got.Tags, []uint32{102}) || got.Initiator != model.BySource {
					t.Errorf("%s: %+v", f.name, got)
				}
			}
			if row != f.row {
				t.Errorf("%s, IPv6 %t: the row is %q, want %q", f.name, six, row, f.row)
			}
		}
	}
}

// total adds up all the flows, by a rule that says what a record adds.
func total(e *Enricher, adds func(*model.Flow) bool) (sum uint64) {
	for n, f := range flows {
		for _, six := range []bool{false, true} {
			for _, r := range f.records(n, six) {
				var got model.Flow
				if e.Enrich(&r, &got); adds(&got) {
					sum += got.Bytes
				}
			}
		}
	}
	return sum
}

func countedOnly(f *model.Flow) bool { return f.Mark == counted }

// truth comes from the flows themselves. No record is looked at.
func truth() (sum uint64) {
	for n, f := range flows {
		if f.row != "" {
			sum += 2 * uint64(1000+n)
		}
	}
	return sum
}

// The shortcuts of counting.md. Each one gives another total, so the test above does look at what makes the total right.
func TestShortcutsAreWrong(t *testing.T) {
	want := truth()
	if got := total(enricher(t, network(t)), countedOnly); got != want {
		t.Fatalf("the total is %d, want %d", got, want)
	}
	if got := total(enricher(t, network(t)), func(*model.Flow) bool { return true }); got <= want {
		t.Errorf("adding up every router gives %d, and the truth is %d", got, want)
	}
	type ends struct {
		src, dst netip.Addr
		port     uint16
	}
	met := map[ends]bool{}
	if got := total(enricher(t, network(t)), func(f *model.Flow) bool {
		k := ends{f.Src, f.Dst, f.SrcPort}
		defer func() { met[k] = true }()
		return !met[k]
	}); got <= want {
		t.Errorf("matching by address and port gives %d, and the truth is %d", got, want)
	}
}

// The mistakes in roles and ranges that counting.md warns of change the total too.
func TestMistakesInRolesAndRanges(t *testing.T) {
	want := truth()
	role := func(router string, index uint32, role model.Role) func(*model.Settings) {
		return func(s *model.Settings) {
			for i := range s.Interfaces {
				x := &s.Interfaces[i]
				x.Addresses = nil // with them, the peer router rule repairs most of these
				if x.ID == routerID(router)*10+index {
					x.Role = role
				}
			}
		}
	}
	scope := func(address string, scope model.Scope) func(*model.Settings) {
		return func(s *model.Settings) {
			for i := range s.Ranges {
				if s.Ranges[i].Prefix.Contains(netip.MustParseAddr(address)) {
					s.Ranges[i].Scope = scope
				}
			}
		}
	}
	for name, change := range map[string]func(*model.Settings){
		"the edge interface toward the core is an entry": role("s10-edge", 1, fromHosts),
		"the hub's interface toward the cloud edge is":   role("hub", 4, fromCloud),
		"the Internet edge has the role firewall":        role("edge1", 2, firewall),
		"the tunnel is an entry":                         role("hub", 5, fromHosts),
		"no addresses of interfaces":                     role("hub", 5, tunnel),
		"the far end of a tunnel has no range":           scope("192.0.2.2", model.ScopeInternet),
		"the partner behind a VPN is private":            scope("198.18.240.9", model.ScopePrivate),
		"nobody says that S06 is measured where traffic leaves": func(s *model.Settings) {
			for i := range s.Interfaces {
				s.Interfaces[i].Measured = ""
			}
		},
		"nobody says where the DMZ and the VPN lie": func(s *model.Settings) {
			for i := range s.Sites {
				s.Sites[i].Gateways = nil
			}
		},
	} {
		s := network(t)
		change(s)
		if got := total(enricher(t, s), countedOnly); got == want {
			t.Errorf("%s: the total is still %d", name, got)
		}
	}
	// A link between two Internet edge routers with the role outside changes the outside total only.
	outsideTotal := func(e *Enricher) uint64 {
		return total(e, func(f *model.Flow) bool { return f.Mark == outsideOnly })
	}
	s := network(t)
	role("edge2", 3, outer)(s)
	if outsideTotal(enricher(t, s)) == outsideTotal(enricher(t, network(t))) {
		t.Error("the link between the Internet edge routers does not matter")
	}
}

// What the sources say of an address decides whether its inbound traffic is in the totals: at the firewall, only an outside
// source counts. A value that lost, or that says nothing of the enterprise, must not take a partner out.
func TestSourcesAndTheFirewall(t *testing.T) {
	type said struct {
		source, prefix, site, overrule, organization string
		scope                                        model.Scope
		class                                        model.Class
	}
	for _, c := range []struct {
		name, from string
		said       []said
		want       model.Mark
	}{
		{"an outdated site inside a partner's network", "203.0.113.70", []said{{source: "CSV", prefix: "203.0.113.0/24", class: model.ClassExtranet, overrule: "all"}, {source: "Infoblox", prefix: "203.0.113.64/26", site: "S01"}}, counted},
		{"an outdated site inside a partner's VPN", "198.18.241.9", []said{{source: "CSV", prefix: "198.18.240.0/20", scope: model.ScopeInternet, overrule: "fields"}, {source: "Infoblox", prefix: "198.18.241.0/24", site: "S01"}}, counted},
		{"only the name of the partner", "203.0.113.70", []said{{source: "CSV", prefix: "203.0.113.0/24", organization: "partner-a"}}, counted},
		{"a site that flo does not have", "192.0.2.77", []said{{source: "Infoblox", prefix: "192.0.2.0/24", site: "S77"}}, kept},
	} {
		var rows []model.SourceRange
		for i, x := range c.said {
			r := model.SourceRange{Source: x.source, Rank: i, Prefix: netip.MustParsePrefix(x.prefix), Overrule: x.overrule}
			if x.site != "" {
				r.Site = &x.site
			}
			if x.organization != "" {
				r.Organization = &x.organization
			}
			if x.scope != 0 {
				r.Scope = &x.scope
			}
			if x.class != 0 {
				r.Class = &x.class
			}
			rows = append(rows, r)
		}
		s := network(t)
		s.Organizations = []model.Organization{{ID: 111, Code: "partner-a"}}
		s.Ranges = publish(t, rows, s)
		r, f := toInternet(), model.Flow{}
		r.Router, r.InIf, r.OutIf, r.Src = routerID("inside"), 2, 1, netip.MustParseAddr(c.from)
		if enricher(t, s).Enrich(&r, &f); f.Mark != c.want {
			t.Errorf("%s: %s from %+v, want %s", c.name, f.Mark, f.SrcFacts, c.want)
		}
	}
}
