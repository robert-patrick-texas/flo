package flogen

import (
	"cmp"
	"encoding/binary"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/truth"
)

// The address plan. All of it is documentation space (192.0.2.0/24, 198.51.100.0/24, 203.0.113.0/24, 2001:db8::/32) and
// the space for tests of networks (198.18.0.0/15), but for the two unknown networks, which must be private.
//
//	198.18.S.0/24        2001:db8:S::/48      field site S
//	198.19.4C.0/22       2001:db8:d00C::/48   data center C
//	198.19.(64+4C).0/24  2001:db8:d10C::/48   the cloud behind gateway C
//	198.19.(32+C).0/24   2001:db8:d20C::/48   the DMZ behind the firewall of gateway C
//	198.19.(40+C).0/24   2001:db8:d30C::/48   the people on the VPN of gateway C
//	198.19.49.0/24       2001:db8:d401::/48   the people of a service who come in at DC1 or DC2
//	198.19.100.0/24      2001:db8:e000::/48   a partner behind a VPN to the firewall
//	198.19.96.0/22                            the addresses that routers send from
//	198.19.128.0/17      2001:db8:c000::/48   links between routers
//	192.0.2.0/24         2001:db8:a00C::/48   what the enterprise has on the Internet
//	198.51.100.0/24, 203.0.113.0/24, 2001:db8:f000::/36   everybody else

// Zone is a prefix with the facts that flo must find for its addresses.
type Zone struct {
	model.Facts
	name     string
	prefix   netip.Prefix
	org      uint32
	label    string
	function string
	at       *Site // where its hosts stand. nil: outside
	hosts    int   // how many it has
}

// End is one address of the made-up network.
type End struct {
	truth.End
	*Zone
}

func v4(a, b, c, d int) netip.Addr {
	return netip.AddrFrom4([4]byte{byte(a), byte(b), byte(c), byte(d)})
}

func v6(parts ...uint16) netip.Addr {
	var b [16]byte
	for i, p := range parts {
		binary.BigEndian.PutUint16(b[2*i:], p)
	}
	return netip.AddrFrom16(b)
}

// Host gives one address of a network. In one of 32 or more addresses, host 0 is number 10: the ones before it are routers.
func Host(p netip.Prefix, i int) netip.Addr {
	b := p.Addr().As16()
	if p.Bits() <= p.Addr().BitLen()-5 {
		i += 10
	} else if !p.IsSingleIP() {
		i++
	}
	n := binary.BigEndian.Uint32(b[12:]) + uint32(i)
	binary.BigEndian.PutUint32(b[12:], n)
	a := netip.AddrFrom16(b)
	if p.Addr().Is4() {
		return a.Unmap()
	}
	return a
}

func (n *Network) end(z *Zone, i int) *End {
	a := Host(z.prefix, i%max(1, z.hosts))
	if e := n.ends[a]; e != nil {
		return e
	}
	e := &End{Zone: z, End: truth.End{Address: a, Site: n.codes[z.Site], Kind: n.kinds[z.Site], Enterprise: z.Scope.Enterprise(), Organizations: n.orgs[z.org]}}
	for _, p := range n.Settings.Providers {
		if p.Number == z.Range {
			e.Provider = p.Name
		}
	}
	e.Groups = n.groupsOf(z)
	n.ends[a] = e
	return e
}

// groupsOf says which groups of definitions.go hold the zone.
func (n *Network) groupsOf(z *Zone) (g []string) {
	business := z.Class&model.ClassExtranet != 0
	if z.Scope != model.ScopeInternet {
		g = append(g, "enterprise")
	} else {
		g = append(g, "internet")
		if !business {
			g = append(g, "internet-other")
		}
	}
	if business {
		g = append(g, "internet-business")
	}
	if n.extras && (z.label == "Contractors" || z.label == "Cloud servers") {
		g = append(g, "contractors-and-cloud")
	}
	return g
}

func (n *Network) zone(at *Site, z Zone, prefix netip.Prefix) *Zone {
	n.next.zone++
	z.prefix, z.at = prefix, at
	z.Range = n.next.zone
	if z.Site == 0 {
		z.Site = at.ID
	}
	if z.Class == 0 {
		z.Class = model.ClassInternal
	}
	p := &z
	n.Settings.Ranges = append(n.Settings.Ranges, model.Range{Number: z.Range, Prefix: prefix, Since: published, Site: z.Site, Scope: z.Scope, Class: z.Class,
		Organization: z.org, Label: labelID(n.Settings, z.label), Function: z.function, WatchOnly: z.Class.Restricted()})
	return p
}

// pair makes the same zone in IPv4 and IPv6. An IPv6 address of the enterprise is registered, and the firewall
// translates it too unless the scope says otherwise.
func (n *Network) pair(s *Site, z Zone, four, six netip.Prefix) *[2]*Zone {
	a := n.zone(s, z, four)
	if z.Scope == model.ScopePrivate {
		z.Scope = model.ScopeRegistered
	}
	p := &[2]*Zone{a, n.zone(s, z, six)}
	s.zones[z.name] = p
	return p
}

const (
	orgOps, orgField, orgPartner, orgSupplier = 101, 102, 103, 104
)

func (n *Network) fieldZones(s *Site, has shape) {
	i := s.number
	four := func(host, bits int) netip.Prefix { return netip.PrefixFrom(v4(198, 18, i, host), bits) }
	six := func(net uint16, bits int) netip.Prefix {
		return netip.PrefixFrom(v6(0x2001, 0xdb8, uint16(i), net), bits)
	}
	inside := model.Facts{Scope: model.ScopePrivate}
	n.pair(s, Zone{name: "site", Facts: inside, org: orgOps, function: "site"}, four(0, 24), six(0, 48))
	general := &[2]*Zone{n.part(s.zones["site"][0], four(160, 27), 20), n.part(s.zones["site"][1], six(3, 64), 20)}
	n.pair(s, Zone{name: "users", Facts: inside, org: orgField, function: "users", hosts: 110}, four(0, 25), six(1, 64))
	n.pair(s, Zone{name: "voice", Facts: inside, org: orgField, label: "Voice", function: "voice", hosts: 20}, four(128, 27), six(2, 64))
	n.pair(s, Zone{name: "servers", Facts: inside, function: "servers", hosts: 20}, four(192, 27), six(4, 64))
	n.pair(s, Zone{name: "contractors", Facts: model.Facts{Scope: model.ScopePrivate, Class: model.ClassInternal | model.ClassExtranet}, org: orgPartner, label: "Contractors", function: "users", hosts: 20}, four(224, 27), six(5, 64))
	s.zones["site"] = general
	line := Zone{Facts: model.Facts{Scope: model.ScopeRegisteredRaw}, org: orgOps, hosts: 1}
	if has.line {
		line.name, line.function = "public", "Internet line"
		n.pair(s, line, netip.PrefixFrom(v4(192, 0, 2, 176+i/10), 32), netip.PrefixFrom(v6(0x2001, 0xdb8, 0xb000, uint16(i)), 64))
	}
	if has.tunnel {
		line.name, line.function = "tunnel", "far end of the backup tunnel"
		n.pair(s, line, netip.PrefixFrom(v4(192, 0, 2, 208+i/10), 32), netip.PrefixFrom(v6(0x2001, 0xdb8, 0xb001, uint16(i)), 64))
	}
}

// part gives hosts in a part of a zone that is no range of its own: their smallest range is the zone.
func (n *Network) part(z *Zone, prefix netip.Prefix, hosts int) *Zone {
	p := *z
	p.prefix, p.hosts = prefix, hosts
	return &p
}

func (n *Network) centerZones(s *Site, gateway bool) {
	i := s.number
	four := func(net, bits int) netip.Prefix { return netip.PrefixFrom(v4(198, 19, 4*i+net, 0), bits) }
	six := func(net uint16, bits int) netip.Prefix {
		return netip.PrefixFrom(v6(0x2001, 0xdb8, 0xd000+uint16(i), net), bits)
	}
	inside := model.Facts{Scope: model.ScopePrivate}
	n.pair(s, Zone{name: "site", Facts: inside, org: orgOps, function: "data center"}, four(0, 22), six(0, 48))
	n.pair(s, Zone{name: "servers", Facts: inside, org: orgOps, function: "servers", hosts: 200}, four(1, 24), six(1, 64))
	n.pair(s, Zone{name: "storage", Facts: inside, function: "storage", hosts: 40}, four(2, 24), six(2, 64))
	raw := model.Facts{Scope: model.ScopeRegisteredRaw}
	n.pair(s, Zone{name: "public", Facts: raw, org: orgOps, function: "servers with a public address", hosts: 6}, netip.PrefixFrom(v4(192, 0, 2, 120+8*i), 29), six(9, 64))
	if !gateway {
		return
	}
	nat := model.Facts{Scope: model.ScopeFirewallNAT}
	own := func(net uint16) netip.Prefix { return netip.PrefixFrom(v6(0x2001, 0xdb8, 0xa000+uint16(i), net), 64) }
	if i <= 2 { // the plan has IPv4 addresses for the firewalls of two gateways. The others share those of the first
		n.pair(s, Zone{name: "nat", Facts: nat, function: "outbound user pool", hosts: 20}, netip.PrefixFrom(v4(192, 0, 2, 32*(i-1)), 27), own(1))
		n.pair(s, Zone{name: "published", Facts: nat, function: "published servers", hosts: 8}, netip.PrefixFrom(v4(192, 0, 2, 48+16*i), 28), own(2))
	} else if n.ways { // the last free ones of the plan
		n.pair(s, Zone{name: "nat", Facts: nat, function: "outbound user pool", hosts: 12}, netip.PrefixFrom(v4(192, 0, 2, 112), 28), own(1))
		n.pair(s, Zone{name: "published", Facts: nat, function: "published servers", hosts: 8}, netip.PrefixFrom(v4(192, 0, 2, 96), 28), own(2))
	} else {
		s.zones["nat"], s.zones["published"] = n.Centers[0].zones["nat"], n.Centers[0].zones["published"]
	}
	n.pair(s, Zone{name: "tunnel", Facts: raw, org: orgOps, function: "end of the backup tunnels", hosts: 1}, netip.PrefixFrom(v4(192, 0, 2, 240+i), 32), netip.PrefixFrom(v6(0x2001, 0xdb8, 0xb002, uint16(i)), 64))
}

func (n *Network) cloudZones(s *Site) {
	n.pair(s, Zone{name: "servers", Facts: model.Facts{Scope: model.ScopePrivate}, label: "Cloud servers", function: "servers", hosts: 100},
		netip.PrefixFrom(v4(198, 19, 64+4*s.number, 0), 24), netip.PrefixFrom(v6(0x2001, 0xdb8, 0xd100+uint16(s.number)), 48))
}

func (n *Network) behindZones(s *Site) {
	z, four, six := Zone{name: "users", Facts: model.Facts{Scope: model.ScopePrivate}, org: orgField, function: "users", hosts: 110}, 40, 0xd300
	if s.Kind != model.FieldSite {
		z.name, z.function, z.org, four, six = "servers", "servers", orgOps, 32, 0xd200
	} else if strings.HasPrefix(s.Code, "POOL") {
		four, six = 48, 0xd400
	}
	n.pair(s, z, netip.PrefixFrom(v4(198, 19, four+s.number, 0), 24), netip.PrefixFrom(v6(0x2001, 0xdb8, uint16(six+s.number)), 48))
}

// finishRanges sorts the ranges by number and gives each one the range around it.
func (n *Network) finishRanges() {
	r := n.Settings.Ranges
	slices.SortFunc(r, func(a, b model.Range) int { return cmp.Compare(a.Number, b.Number) })
	for i := range r {
		best := -1
		for j := range r {
			if j != i && r[j].Prefix.Bits() < r[i].Prefix.Bits() && r[j].Prefix.Contains(r[i].Prefix.Addr()) && (best < 0 || r[j].Prefix.Bits() > r[best].Prefix.Bits()) {
				best = j
			}
		}
		switch {
		case best >= 0:
			r[i].Parent = r[best].Number
		case r[i].Prefix.Addr().IsPrivate():
			r[i].Parent = model.RangeUnassigned
		default:
			r[i].Parent = model.RangeInternet
		}
	}
}

func labelID(s *model.Settings, name string) uint32 {
	for _, l := range s.Labels {
		if l.Name == name {
			return l.ID
		}
	}
	return 0
}

func (n *Network) mustSite(code string) (*Site, error) {
	if s := n.sites[code]; s != nil {
		return s, nil
	}
	return nil, fmt.Errorf("the network has no site %q", code)
}
