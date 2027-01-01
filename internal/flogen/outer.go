package flogen

import (
	"fmt"
	"net/netip"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// The VPNs and partners of the made-up network (docs/DECISIONS.md, D-81). What comes out of each tunnel is a flow of its own in path.go: people behind the
// firewall of a gateway, and a partner. This file adds the encrypted packets around them, as the Internet routers see them. They are outside only, so no total
// of the enterprise knows of them.
//
//	192.0.2.96/29, 192.0.2.104/29    2001:db8:d50C::/48   the VPN gateways and connectors of DC1 and DC2
//	100.64.0.0/20                    2001:db8:d400::/48   the pool of the zero trust service
//
// The words of Plan.Tunnels: "right" has everything typed as it is. "wrong" has the mistakes of a real network, which the page must find: VPN West misses
// its IPv6 gateway, and the site of the zero trust pool lies behind the firewall of DC1 alone, while its people come in at DC2 too.

const (
	tunnelsRight = "right"
	tunnelsWrong = "wrong"
)

// wrapping is how a gateway wraps a packet.
type wrapping struct {
	protocol  uint8
	here, far uint16 // the ports of the gateway and of the other end. 0 at the other end: each one has its own
	adds      uint64 // bytes over IPv4. IPv6 has a header that is 20 longer
}

const (
	udp       = 17
	moreForV6 = 20 // the header of IPv6 beside that of IPv4
)

// What stands around a packet. ESP with AES-GCM: 20 of IPv4, 8 of ESP, 8 for the start value, 2 for the length and the kind, 16 for the check, and 2 of padding
// as a mean. In UDP 8 more. DTLS has 20 and 8, a record of 13, 8 for the start value, 16 for the check and 1 for the kind. TLS has 20 and 32 with the time in TCP, a
// record of 5, 8, 16, and 8 of the VPN itself. A connector has WireGuard: 20, 8, 16, 16.
var (
	byESP       = wrapping{protocol: esp, adds: tunnelBytes}
	byESPInUDP  = wrapping{protocol: udp, here: 4500, adds: tunnelBytes + 8}
	byDTLS      = wrapping{protocol: udp, here: 443, adds: 66}
	byTLS       = wrapping{protocol: tcp, here: 443, adds: 89}
	byConnector = wrapping{protocol: udp, here: 51820, far: 2408, adds: 60}
)

// line is one tunnel: where it ends here, who is at the other end of it, and how it is wrapped.
type line struct {
	at    *Site // the gateway whose Internet routers see it
	here  [2]*End
	split bool                                  // every other person comes by IPv6
	far   func(person *End, i, family int) *End // i is the number of the person
	wrap  func(i int) wrapping
}

// lines has the tunnels of each connection by the site inside. Those of the partner have the key 0: the main one, and then the backup.
type lines struct {
	of   map[uint32][]*line
	down func(ms int64) bool // the main tunnel of the partner is down
}

// FailPartner says when the main tunnel of the partner is down, in ms. Then its traffic takes the backup.
func (n *Network) FailPartner(down func(ms int64) bool) { n.lines.down = down }

// addTunnels makes the three kinds of connections, with their settings.
func (n *Network) addTunnels(how string) {
	if how == "" {
		return
	}
	n.lines = &lines{of: map[uint32][]*line{}, down: func(int64) bool { return false }}
	east, west := n.Centers[0], n.Centers[min(1, n.gateways-1)]
	for _, g := range []*Site{east, west} {
		n.gatewayZone(g)
		if code := fmt.Sprintf("VPN%d", g.number); n.sites[code] == nil {
			n.addBehind(g, "VPN", "People on the VPN", model.FieldSite)
		}
	}
	atHome := func(_ *End, i, family int) *End { return n.end(n.outside[2*(i%(len(n.outside)/2))+family], i) }
	n.peopleEast(east, atHome)
	n.peopleWest(west, atHome, how)
	n.zeroTrust(east, west, how)
	n.partnerTunnels(east, west)
}

func (n *Network) gatewayZone(g *Site) {
	if g.zones["gateway"] == nil {
		n.pair(g, Zone{name: "gateway", Facts: model.Facts{Scope: model.ScopeFirewallNAT}, function: "VPN gateways", hosts: 5},
			netip.PrefixFrom(v4(192, 0, 2, 88+8*g.number), 29), netip.PrefixFrom(v6(0x2001, 0xdb8, 0xd500+uint16(g.number)), 48))
	}
}

// connection adds one to the settings. Its tunnels get their numbers here.
func (n *Network) connection(c model.Connection) {
	c.ID = model.FirstNumber + uint32(len(n.Settings.Connections))
	number := uint32(model.FirstNumber)
	for _, o := range n.Settings.Connections {
		number += uint32(len(o.Tunnels))
	}
	for i := range c.Tunnels {
		c.Tunnels[i].ID = number + uint32(i)
	}
	n.Settings.Connections = append(n.Settings.Connections, c)
}

func (n *Network) peopleEast(g *Site, atHome func(*End, int, int) *End) {
	site := n.sites[fmt.Sprintf("VPN%d", g.number)]
	l := &line{at: g, here: [2]*End{n.end(g.zones["gateway"][0], 0)}, far: atHome, wrap: func(int) wrapping { return byESPInUDP }}
	n.lines.of[site.ID] = []*line{l}
	n.connection(model.Connection{Name: "VPN East", Kind: model.ConnectionVPN, Site: site.ID, Tunnels: []model.Tunnel{{Outside: []netip.Addr{l.here[0].Address}, EndsAt: g.ID, Use: model.TunnelAny}}})
}

// peopleWest come by DTLS, and one of five by TLS. Every other one comes by IPv6. The IPv4 address of their gateway also does NAT for people inside.
func (n *Network) peopleWest(g *Site, atHome func(*End, int, int) *End, how string) {
	site := n.sites[fmt.Sprintf("VPN%d", g.number)]
	if site == n.sites["VPN1"] {
		return // one gateway has one VPN
	}
	l := &line{at: g, here: [2]*End{n.end(g.zones["nat"][0], 0), n.end(g.zones["gateway"][1], 0)}, split: true, far: atHome, wrap: func(i int) wrapping {
		if i%5 == 4 {
			return byTLS
		}
		return byDTLS
	}}
	n.lines.of[site.ID] = []*line{l}
	outside := []netip.Addr{l.here[0].Address, l.here[1].Address}
	if how == tunnelsWrong {
		outside = outside[:1]
	}
	n.connection(model.Connection{Name: "VPN West", Kind: model.ConnectionVPN, Site: site.ID, Tunnels: []model.Tunnel{{Outside: outside, EndsAt: g.ID, Use: model.TunnelAny}}})
}

// zeroTrust has a pool whose people come in at the nearer one of two gateways: the lower half of it at the first, and the upper half at the second. A connector at
// each gateway dials out to the service.
func (n *Network) zeroTrust(east, west *Site, how string) {
	s := n.addSite("ACCESS", "Cloud access", east.number, model.FieldSite)
	s.home, s.Gateways = east, []uint32{east.ID, west.ID}
	if how == tunnelsWrong || east == west {
		s.Gateways = s.Gateways[:1]
	}
	n.Settings.Sites[len(n.Settings.Sites)-1].Gateways = s.Gateways
	four, six := netip.PrefixFrom(v4(100, 64, 0, 0), 20), netip.PrefixFrom(v6(0x2001, 0xdb8, 0xd400), 48)
	pool := n.pair(s, Zone{name: "users", Facts: model.Facts{Scope: model.ScopePrivate}, org: orgField, function: "users", hosts: 110}, four, six)
	far := *s // the same site, and the way of its people by the other gateway
	far.home, far.zones = west, map[string]*[2]*Zone{}
	upper := &[2]*Zone{n.part(pool[0], netip.PrefixFrom(v4(100, 64, 8, 0), 21), 110), n.part(pool[1], netip.PrefixFrom(v6(0x2001, 0xdb8, 0xd400, 0x8000), 49), 110)}
	upper[0].at, upper[1].at = &far, &far
	far.zones["users"], n.sites["ACCESS-WEST"] = upper, &far
	c := model.Connection{Name: "Cloud access", Kind: model.ConnectionZeroTrust, Site: s.ID}
	service := n.providers[len(n.providers)-2:] // the last one is Cloudflare
	for _, g := range []*Site{east, west}[:1+b2i(east != west)] {
		l := &line{at: g, here: [2]*End{n.end(g.zones["gateway"][0], 1)}, far: func(_ *End, i, family int) *End { return n.end(service[family], i%4) }, wrap: func(int) wrapping { return byConnector }}
		n.lines.of[s.ID] = append(n.lines.of[s.ID], l)
		t := model.Tunnel{Outside: []netip.Addr{l.here[0].Address}, EndsAt: g.ID, Use: model.TunnelAny}
		if n.extras { // else flo has no such list
			t.Provider = service[0].Range
		} else {
			t.Other = []netip.Prefix{service[0].prefix, service[1].prefix}
		}
		c.Tunnels = append(c.Tunnels, t)
	}
	n.connection(c)
}

// partnerTunnels has a main tunnel and a backup. The gateway of the partner hides its people behind one address.
func (n *Network) partnerTunnels(east, west *Site) {
	n.partner[0].hosts, n.partner[1].hosts = 1, 1
	other := n.end(n.outside[2], 9) // the gateway of the partner
	c := model.Connection{Name: "Example supplier", Kind: model.ConnectionPartner, Hides: true}
	for _, z := range n.partner {
		a := n.end(z, 0).Address
		c.Ranges = append(c.Ranges, netip.PrefixFrom(a, a.BitLen()))
	}
	uses := []string{model.TunnelMain, model.TunnelBackup}
	for i, g := range []*Site{east, west}[:1+b2i(east != west)] {
		l := &line{at: g, here: [2]*End{n.end(g.zones["gateway"][0], 2)}, far: func(*End, int, int) *End { return other }, wrap: func(int) wrapping { return byESP }}
		n.lines.of[0] = append(n.lines.of[0], l)
		c.Tunnels = append(c.Tunnels, model.Tunnel{Outside: []netip.Addr{l.here[0].Address}, Other: []netip.Prefix{netip.PrefixFrom(other.Address, 32)}, EndsAt: g.ID, Use: uses[i]})
	}
	n.connection(c)
}

// crossed gives the routers that a flow crosses, and behind them those that see it encrypted on its way to a person on a VPN or a partner, or from there. The
// encrypted packets come last, so the routers inside see the flow at the same moment as without them.
func (n *Network) crossed(src, dst *End, via Via, start int64) []Hop {
	hops := n.path(src, dst, via)
	if n.lines == nil {
		return hops
	}
	if l := n.lineOf(src, start); l != nil {
		hops = append(hops, l.hop(src, via, true))
	}
	if l := n.lineOf(dst, start); l != nil {
		hops = append(hops, l.hop(dst, via, false))
	}
	return hops
}

// lineOf finds the tunnel of one end. nil: it comes by none.
func (n *Network) lineOf(e *End, start int64) *line {
	if e.at == nil {
		if e.name != "partner" {
			return nil
		}
		all := n.lines.of[0]
		return all[b2i(n.lines.down(start) && len(all) > 1)]
	}
	for _, l := range n.lines.of[e.at.ID] {
		if l.at == e.at.home {
			return l
		}
	}
	return nil
}

// hop is what the Internet router sees of a flow in a tunnel.
func (l *line) hop(person *End, via Via, in bool) Hop {
	i := int(person.Address.As16()[15])
	family := b2i(l.split && i%2 == 1)
	here, w := l.here[family], l.wrap(i)
	far := l.far(person, i, family)
	r := l.at.inet1
	if via.Inet2 {
		r = l.at.inet2
	}
	if w.far == 0 && w.protocol != esp {
		w.far = firstClientPort + uint16(i)*7
	}
	h := Hop{In: r.ifs["firewall"], Out: r.ifs["internet"], Src: here, Dst: far, Mark: model.Outside, Outer: true, Next: unspecified[family],
		header: outerHeader{protocol: w.protocol, src: w.here, dst: w.far, adds: w.adds + moreForV6*uint64(family)}}
	if in {
		h.In, h.Out, h.Src, h.Dst = h.Out, h.In, far, here
		h.header.src, h.header.dst = w.far, w.here
	}
	return h
}

// outerHeader is what stands in the outer packet of a tunnel.
type outerHeader struct {
	protocol uint8
	src, dst uint16
	adds     uint64 // bytes for each packet
}

// wanHeader is that of the encrypted tunnels between the routers of the enterprise.
var wanHeader = outerHeader{protocol: esp, adds: tunnelBytes}
