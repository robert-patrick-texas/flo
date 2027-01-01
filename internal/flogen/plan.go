package flogen

import (
	"fmt"
	"net/netip"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/truth"
)

// Network is the made-up enterprise and the Internet around it.
type Network struct {
	Settings *model.Settings
	Routers  []*Router
	Fields   []*Site // S01 and up
	Centers  []*Site // DC1 and up. The gateways are first
	Clouds   []*Site // CLOUD1 and up, one behind each gateway

	outside, providers []*Zone // the Internet, by address family: [2 * n + family]
	partner            [2]*Zone
	threat, watched    [2]*Zone
	unknown            [2]*Zone
	multicast          [2]*Zone
	links              [2]*Zone
	lines              *lines // the encrypted tunnels of VPNs and partners. nil: there are none

	gateways int
	extras   bool
	ways     bool
	sites    map[string]*Site
	routers  map[string]*Router
	ends     map[netip.Addr]*End
	kinds    map[uint32]model.SiteKind
	codes    map[uint32]string
	orgs     map[uint32][]string
	next     struct{ site, router, iface, circuit, zone, link uint32 }
}

// Site is a place with routers. What it has not is nil.
type Site struct {
	model.Site
	number int
	home   *Site // the gateway that its Internet traffic uses

	edge, second, core        *Router             // of a field site
	hub, inside, inet1, inet2 *Router             // of a center: the last three only at a gateway
	cloudEdge                 *Router             // of a cloud
	edges                     map[*Site]cloudEdge // of a cloud with several: by data center

	zones  map[string]*[2]*Zone // by name, then IPv4 and IPv6
	tunnel bool
}

// Router is one exporter.
type Router struct {
	model.Router
	ifs    map[string]*Interface // by what it faces: "wan", "hosts"
	list   []*Interface
	format uint16 // 9 or 10
	clock  truth.Clock
	idle   int64 // inactive timeout in ms
	exp    *exporter
}

// Interface is one port of a router.
type Interface struct {
	model.Interface
	name string // "s01-wan-r01:Te0/0/0"
	r    *Router
	// The router makes a record of what arrives here, as a rule, and of what leaves here.
	meters struct{ arriving, leaving bool }
	index  uint32
	addr   [2]netip.Addr
	local  netip.Addr // its link-local address
}

// The parts of a field site, by the last digit of its number.
type shape struct{ second, tunnel, line, core, bare, lans bool }

func shapeOf(n int) shape {
	return shape{second: n%10 == 1, tunnel: n%10 == 2, line: n%10 == 5, core: n%10 == 0, bare: n%100 == 99}
}

// published is when the settings of every scenario came into force: long before any traffic, also of a long history.
var published = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

// NewNetwork builds the network of a plan. The same plan gives the same network.
func NewNetwork(p Plan) *Network {
	n := &Network{gateways: p.Gateways, extras: p.Extras, ways: p.Ways, sites: map[string]*Site{}, routers: map[string]*Router{}, ends: map[netip.Addr]*End{},
		kinds: map[uint32]model.SiteKind{}, codes: map[uint32]string{model.SiteOutside: truth.Outside, model.SiteUnknown: truth.Unknown, model.SiteNone: truth.None}}
	n.next.site, n.next.router, n.next.iface, n.next.circuit, n.next.zone = 100, 300, 1000, 5000, 10000
	n.Settings = definitions(p.Extras)
	n.orgs = organizationCodes(n.Settings.Organizations)
	for i := 1; i <= p.Centers; i++ {
		n.addCenter(i, i <= p.Gateways)
	}
	list := p.SiteList
	for i := 1; i <= p.Sites && len(p.SiteList) == 0; i++ {
		list = append(list, i)
	}
	for _, i := range list {
		has := shapeOf(i)
		if slices.Contains(p.LANs, i) {
			has = shape{line: true, lans: true}
		}
		n.addField(i, has)
	}
	for _, g := range n.Centers[:n.gateways] {
		if p.Behind {
			n.addBehind(g, "DMZ", "DMZ", model.DataCenter)
			n.addBehind(g, "VPN", "People on the VPN", model.FieldSite)
		}
	}
	if p.Ways {
		n.addWays()
	}
	n.addOutside(p.Extras)
	n.addTunnels(p.Tunnels)
	n.finishRanges()
	return n
}

func (n *Network) addSite(code, name string, number int, kind model.SiteKind) *Site {
	n.next.site++
	s := &Site{Site: model.Site{ID: n.next.site, Code: code, Name: name, Region: n.Settings.Regions[number%len(n.Settings.Regions)].ID, Kind: kind},
		number: number, zones: map[string]*[2]*Zone{}}
	n.Settings.Sites = append(n.Settings.Sites, s.Site)
	n.sites[code], n.kinds[s.ID], n.codes[s.ID] = s, kind, code
	return s
}

// addRouter gives a router its interfaces. Each one is "what it faces", its name and its role.
func (n *Network) addRouter(s *Site, name, position string, ports ...port) *Router {
	n.next.router++
	k := int(n.next.router - 300)
	r := &Router{ifs: map[string]*Interface{}, format: 9, clock: truth.Clock{Active: nominalActive}, idle: 15_000,
		Router: model.Router{ID: n.next.router, Name: name, Site: s.ID, Position: position, Address: v4(198, 19, 96+k/256, k%256)}}
	if position == "inside" || position == "internet-edge" || position == "cloud-edge" || k%3 == 0 {
		r.format = 10
	}
	for i, p := range ports {
		n.next.iface++
		n.next.link++
		l := int(n.next.link)
		f := &Interface{r: r, index: uint32(i + 1), name: name + ":" + p.name, local: v6(0xfe80, 0, 0, 0, 0, 0, uint16(k), uint16(i+1)),
			addr:      [2]netip.Addr{v4(198, 19, 128+l/256, l%256), v6(0x2001, 0xdb8, 0xc000, 0, 0, 0, uint16(l>>16), uint16(l))},
			Interface: model.Interface{ID: n.next.iface, Router: r.ID, Name: p.name, Description: p.about, Speed: p.speed, Role: p.role}}
		f.meters.arriving = true
		r.ifs[p.faces] = f
		r.list = append(r.list, f)
	}
	n.Routers = append(n.Routers, r)
	n.routers[name] = r
	return r
}

const nominalActive = 60_000 // ms: the active timeout of a router, when the scenario gives no other

type port struct {
	faces, name, about string
	role               model.Role
	speed              uint64
}

const gigabit = 1_000_000_000

var (
	wanPort    = port{"wan", "Te0/0/0", "To the WAN", model.RoleWAN, 10 * gigabit}
	hostsPort  = port{"hosts", "Te0/0/1", "Users and servers", model.RoleHosts, 10 * gigabit}
	linePort   = port{"line", "Te0/0/2", "To the Internet", model.RoleFirewall, gigabit}
	tunnelPort = port{"tunnel", "Tunnel1", "Encrypted tunnel over the WAN", model.RoleTunnel, 0}
	backupPort = port{"backup", "Tunnel2", "Backup tunnel over the Internet", model.RoleTunnel, 0}
)

func (n *Network) addField(i int, has shape) {
	code := fmt.Sprintf("S%02d", i)
	s := n.addSite(code, fmt.Sprintf("Field site %d", i), i, model.FieldSite)
	s.home, s.tunnel = n.Centers[i%n.gateways], has.tunnel
	n.Fields = append(n.Fields, s)
	n.fieldZones(s, has)
	if has.bare {
		return
	}
	name := fmt.Sprintf("s%02d", i)
	switch {
	case has.core:
		s.core = n.addRouter(s, name+"-core-r01", "site-core", port{"up", "Te1/0/1", "To the site edge", model.RoleRouter, 10 * gigabit}, port{"hosts", "Te1/0/2", "Users and servers", model.RoleHosts, 10 * gigabit})
		s.edge = n.addRouter(s, name+"-wan-r01", "site-edge", wanPort, port{"down", "Te0/0/1", "To the site core", model.RoleRouter, 10 * gigabit})
	case has.tunnel:
		s.edge = n.addRouter(s, name+"-wan-r01", "site-edge", wanPort, hostsPort, linePort, tunnelPort, backupPort)
	case has.lans:
		s.edge = n.addRouter(s, name+"-wan-r01", "site-edge", port{"wan", "Tunnel1", "Tunnel to the data centers", model.RoleTunnel, 0}, port{"hosts", "Te0/0/0", "Users", model.RoleHosts, 10 * gigabit},
			port{"room", "Te0/0/1", "Servers", model.RoleHosts, 10 * gigabit}, linePort)
		s.edge.onLANs()
	case has.line:
		s.edge = n.addRouter(s, name+"-wan-r01", "site-edge", wanPort, hostsPort, linePort)
	default:
		s.edge = n.addRouter(s, name+"-wan-r01", "site-edge", wanPort, hostsPort)
	}
	if has.second {
		s.second = n.addRouter(s, name+"-wan-r02", "site-edge", wanPort, hostsPort)
		n.addCircuit(code+" backup", s.second.ifs["wan"], gigabit/2, true, false)
	}
	n.addCircuit(code+" main", s.edge.ifs["wan"], gigabit, false, false)
	if has.line || has.tunnel {
		n.addCircuit(code+" Internet", s.edge.ifs["line"], gigabit/2, has.tunnel, true)
	}
	for f := range 2 { // the routers are the first hosts of the user network
		for j, r := range []*Router{s.edge, s.second} {
			if r != nil && r.ifs["hosts"] != nil {
				r.ifs["hosts"].addr[f] = Host(s.zones["users"][f].prefix, j-9)
			}
		}
	}
}

// onLANs has a router measure both directions where hosts are, and nothing elsewhere. The settings say so.
func (r *Router) onLANs() {
	for _, f := range r.list {
		lan := f.Role == model.RoleHosts
		if f.meters.arriving, f.meters.leaving = lan, lan; !lan {
			f.Measured = model.MeasuredLeaving
		}
	}
}

// lan is the interface that an end of a field site is behind.
func (r *Router) lan(e *End) *Interface {
	if room := r.ifs["room"]; room != nil && e.name == "servers" {
		return room
	}
	return r.ifs["hosts"]
}

func (n *Network) addCenter(i int, gateway bool) {
	code, kind := fmt.Sprintf("DC%d", i), model.DataCenter
	if gateway {
		kind = model.Gateway
	}
	s := n.addSite(code, fmt.Sprintf("Data center %d", i), i, kind)
	s.home = s
	n.Centers = append(n.Centers, s)
	n.centerZones(s, gateway)
	name := fmt.Sprintf("dc%d", i)
	if !gateway {
		s.home = n.Centers[i%n.gateways]
		s.hub = n.addRouter(s, name+"-hub-r01", "hub", wanPort, hostsPort)
		n.addCircuit(code+" main", s.hub.ifs["wan"], 10*gigabit, false, false)
		return
	}
	link := func(faces, name, about string, role model.Role) port {
		return port{faces, name, about, role, 100 * gigabit}
	}
	hub := []port{wanPort, hostsPort, link("inside", "Te0/0/2", "To the inside router", model.RoleRouter), link("cloud", "Te0/0/3", "To the cloud edge router", model.RoleRouter), tunnelPort, backupPort}
	if n.ways && i == 2 {
		hub = append(hub, link("cloud1", "Te0/0/4", "To the edge router of CLOUD1", model.RoleRouter))
	}
	s.hub = n.addRouter(s, name+"-hub-r01", "hub", hub...)
	s.inside = n.addRouter(s, name+"-inside-r01", "inside", link("hub", "Te0/0/0", "To the hub", model.RoleRouter), link("firewall", "Te0/0/1", "To the Internet firewall", model.RoleFirewall))
	for j, r := range []**Router{&s.inet1, &s.inet2} {
		*r = n.addRouter(s, fmt.Sprintf("%s-inet-r%02d", name, j+1), "internet-edge", link("firewall", "Te0/0/0", "To the Internet firewall", model.RoleOutside),
			link("internet", "Te0/0/1", "To the Internet", model.RoleOutside), link("peer", "Te0/0/2", "To the other Internet edge router", model.RoleRouter))
		n.addCircuit(fmt.Sprintf("%s Internet %d", code, j+1), (*r).ifs["internet"], 10*gigabit, j == 1, true)
	}
	n.addCircuit(code+" main", s.hub.ifs["wan"], 10*gigabit, false, false)
	// The cloud edge router stands in the data center. It belongs to the site of the cloud, whose traffic it counts: else
	// the coverage of the cloud would say that no router counts it.
	c := n.addSite(fmt.Sprintf("CLOUD%d", i), fmt.Sprintf("Cloud network %d", i), i, model.DataCenter)
	c.home = s
	c.cloudEdge = n.addRouter(c, name+"-cloud-r01", "cloud-edge", link("hub", "Te0/0/0", "To the hub", model.RoleRouter), link("cloud", "Te0/0/1", "To the cloud", model.RoleCloud))
	n.Clouds = append(n.Clouds, c)
	n.cloudZones(c)
}

// addBehind adds a site that lies behind the firewall of a gateway. It has no router.
func (n *Network) addBehind(g *Site, code, name string, kind model.SiteKind) {
	s := n.addSite(fmt.Sprintf("%s%d", code, g.number), fmt.Sprintf("%s of data center %d", name, g.number), g.number, kind)
	s.home, s.Gateways = g, []uint32{g.ID}
	n.Settings.Sites[len(n.Settings.Sites)-1].Gateways = s.Gateways
	n.behindZones(s)
}

// walled says that a site lies behind the firewall of its gateway. nil is the Internet.
func (s *Site) walled() bool { return s != nil && s.Walled() }

func (n *Network) addCircuit(name string, f *Interface, rate uint64, backup, internet bool) {
	n.next.circuit++
	carrier := "Example Carrier"
	if internet {
		carrier = "Example Internet"
	}
	n.Settings.Circuits = append(n.Settings.Circuits, model.Circuit{ID: n.next.circuit, Name: name, Carrier: carrier, Interface: f.ID, RateIn: rate, RateOut: rate, Backup: backup, Internet: internet})
}
