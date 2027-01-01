// Package madeup gives the tests of the counting and of the rebuild networks of random size, with sites behind firewalls and with routers that
// measure both directions on their LANs only, the way of packets through them, and what people change later. The way of a packet is known without any role: so a test can hold the marks against what the
// packet did. The same seed gives the same network.
package madeup

import (
	"fmt"
	"math/rand/v2"
	"net/netip"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// World is a network. Nothing in it moves by itself: Change changes the settings, and the routers stand where they stood.
type World struct {
	Settings model.Settings

	r       *rand.Rand
	centers []*place
	fields  []*place
	behind  []*place
	inside  map[*place]uint32 // the router at the firewall
	joined  []*place          // the centers whose server networks are one: Several
	cloud   *place            // which the centers reach by an edge router of its own, at some of them
	edges   map[*place]uint32
	meters  map[uint32]*meter // by the ID of the interface
	turn    int64             // ms: when the routers gave the indexes of their interfaces to others. 0: never
	later   map[uint32]uint32 // the index since then, by the ID of the interface
}

// meter says which records a router makes at an interface.
type meter struct{ arriving, leaving bool }

type place struct {
	id       uint32
	routers  []uint32 // the first is the hub, the edge or the own router. A field site can have a second one on the user LAN
	line     bool     // a field site with a line of its own
	lans     bool     // its router measures both directions on its LANs, and nothing on its other interfaces (D-66)
	gateway  *place   // whose firewall it lies behind
	gateways []*place // the others, for one with several
	told     bool     // and its site says so
	beside   bool     // the gateway has an interface to it that does not cross the firewall
}

const (
	firstSite = 101
	roles     = 16 // more than there are: the ID of an interface is that of its router, times this, and its first role
	secondLAN = 15 // stands for that role of a second interface with hosts
)

// New makes a network.
func New(r *rand.Rand) *World {
	w := &World{r: r, inside: map[*place]uint32{}, meters: map[uint32]*meter{}}
	w.Settings.Format, w.Settings.Version = model.SettingsFormat, 1
	for range 1 + r.IntN(3) {
		p := w.place(model.Gateway, 0)
		p.routers = []uint32{w.router(p.id, model.RoleHosts, model.RoleWAN, model.RoleRouter)}
		w.inside[p] = w.router(p.id, model.RoleRouter, model.RoleFirewall)
		w.centers = append(w.centers, p)
	}
	for range 1 + r.IntN(4) {
		p := w.place(model.FieldSite, 0)
		p.line, p.lans = r.IntN(3) == 0, r.IntN(2) == 0
		p.routers = []uint32{w.router(p.id, model.RoleHosts, secondLAN, model.RoleWAN, model.RoleFirewall)}
		if r.IntN(3) == 0 {
			p.routers = append(p.routers, w.router(p.id, model.RoleHosts, model.RoleWAN))
		}
		for _, id := range p.routers {
			if p.lans {
				w.onLANs(id)
			}
		}
		w.fields = append(w.fields, p)
	}
	for range r.IntN(5) {
		gateway := w.centers[r.IntN(len(w.centers))]
		if f := w.fields[r.IntN(len(w.fields))]; f.line && r.IntN(3) == 0 {
			gateway = f
		}
		told, number := r.IntN(4) > 0, uint32(0)
		if told {
			number = gateway.id
		}
		p := w.place([]model.SiteKind{model.FieldSite, model.DataCenter}[r.IntN(2)], number)
		p.gateway, p.told = gateway, told
		if r.IntN(3) == 0 { // a router of its own, which flo may have at the site of the gateway: it stands in that building
			p.routers = []uint32{w.router([]uint32{p.id, gateway.id}[r.IntN(2)], model.RoleHosts, model.RoleRouter)}
		}
		p.beside = r.IntN(4) == 0
		w.behind = append(w.behind, p)
	}
	return w
}

func (w *World) place(kind model.SiteKind, behind uint32) *place {
	p := &place{id: firstSite + uint32(len(w.Settings.Sites))}
	x := model.Site{ID: p.id, Code: fmt.Sprintf("S%d", p.id), Kind: kind}
	if behind != 0 {
		x.Gateways = []uint32{behind}
	}
	w.Settings.Sites = append(w.Settings.Sites, x)
	w.Settings.Ranges = append(w.Settings.Ranges, model.Range{Number: 1000 + p.id, Prefix: netip.PrefixFrom(host(p.id), 24).Masked(), Parent: model.RangeUnassigned, Site: p.id, Scope: model.ScopePrivate, Class: model.ClassInternal})
	return p
}

func host(site uint32) netip.Addr { return netip.AddrFrom4([4]byte{198, 18, byte(site), 9}) }

func (w *World) router(site uint32, role ...model.Role) uint32 {
	id := uint32(len(w.Settings.Routers)) + 1
	w.Settings.Routers = append(w.Settings.Routers, model.Router{ID: id, Name: fmt.Sprintf("r%d", id), Address: address(id, 0), Site: site})
	for _, x := range role {
		is := x
		if x == secondLAN {
			is = model.RoleHosts
		}
		w.Settings.Interfaces = append(w.Settings.Interfaces, model.Interface{ID: id*roles + uint32(x), Router: id, Role: is, Addresses: []netip.Addr{address(id, x)}, Indexes: []model.IndexPeriod{{Index: uint32(x), From: time.UnixMilli(0)}}})
		w.meters[id*roles+uint32(x)] = &meter{arriving: true}
	}
	return id
}

// onLANs gives a router the other form: a monitor for both directions on each LAN, and none elsewhere. The settings say so.
func (w *World) onLANs(router uint32) {
	for i := range w.Settings.Interfaces {
		if x := &w.Settings.Interfaces[i]; x.Router == router {
			lan := x.Role == model.RoleHosts
			if *w.meters[x.ID] = (meter{lan, lan}); !lan {
				x.Measured = model.MeasuredLeaving
			}
		}
	}
}

// Say changes one thing only: what the settings say of one interface at a field site that measures on its LANs, when there is one.
func (w *World) Say() {
	for _, i := range w.r.Perm(len(w.fields)) {
		if p := w.fields[i]; p.lans {
			router := p.routers[w.r.IntN(len(p.routers))]
			var own []*model.Interface
			for j := range w.Settings.Interfaces {
				if x := &w.Settings.Interfaces[j]; x.Router == router {
					own = append(own, x)
				}
			}
			x := own[w.r.IntN(len(own))]
			x.Measured = map[bool]string{false: model.MeasuredLeaving}[x.Leaving()]
			return
		}
	}
}

// Renumber has some routers give the indexes of their interfaces to others at a time, as a restart can.
func (w *World) Renumber(at time.Time) {
	w.turn, w.later = at.UnixMilli(), map[uint32]uint32{}
	for _, r := range w.Settings.Routers {
		if w.r.IntN(2) == 0 {
			continue
		}
		var own []*model.Interface
		for i := range w.Settings.Interfaces {
			if x := &w.Settings.Interfaces[i]; x.Router == r.ID {
				own = append(own, x)
			}
		}
		for i, j := range w.r.Perm(len(own)) {
			w.later[own[i].ID] = own[j].Indexes[0].Index
		}
		for _, x := range own {
			x.Indexes = []model.IndexPeriod{{Index: x.Indexes[0].Index, From: x.Indexes[0].From, To: &at}, {Index: w.later[x.ID], From: at}}
		}
	}
}

// index is the one that an interface has at a time in ms.
func (w *World) index(router uint32, side model.Role, at int64) uint32 {
	if i, moved := w.later[router*roles+uint32(side)]; moved && at >= w.turn {
		return i
	}
	return uint32(side)
}

// Remeasure changes what a router at a field site measures, or what the settings say of it: rarely both at once. So people see the way of
// before with the settings of now, a monitor that is there twice, and one that is missing.
func (w *World) Remeasure() {
	r := w.r
	for range 1 + r.IntN(4) {
		p := w.fields[r.IntN(len(w.fields))]
		router := p.routers[r.IntN(len(p.routers))]
		var own []*model.Interface
		for i := range w.Settings.Interfaces {
			if x := &w.Settings.Interfaces[i]; x.Router == router {
				own = append(own, x)
			}
		}
		switch x := own[r.IntN(len(own))]; r.IntN(6) {
		case 0:
			w.onLANs(router)
		case 1, 2:
			x.Measured = []string{"", model.MeasuredLeaving}[r.IntN(2)]
		case 3:
			w.meters[x.ID].arriving = !w.meters[x.ID].arriving
		case 4:
			w.meters[x.ID].leaving = !w.meters[x.ID].leaving
		case 5:
			for _, x := range own { // as every router should
				x.Measured, *w.meters[x.ID] = "", meter{arriving: true}
			}
		}
	}
}

func address(router uint32, x model.Role) netip.Addr {
	return netip.AddrFrom4([4]byte{198, 19, byte(router), byte(x)})
}

// Change does to the settings what people do later: the router of a DMZ goes, moves, or gets another role. A site gets a gateway, another
// one, or none, and its addresses another site. The interface at a firewall gets its role late.
func (w *World) Change() {
	r := w.r
	for range 1 + r.IntN(4) {
		if len(w.behind) == 0 {
			return
		}
		p := w.behind[r.IntN(len(w.behind))]
		switch i := p.id - firstSite; r.IntN(6) {
		case 0:
			w.Settings.Sites[i].Gateways = nil
		case 1:
			w.Settings.Sites[i].Gateways = []uint32{w.centers[r.IntN(len(w.centers))].id}
		case 2, 3:
			if len(p.routers) > 0 {
				own := &w.Settings.Routers[p.routers[0]-1]
				own.Retired, own.Site = r.IntN(2) == 0, w.Settings.Sites[r.IntN(len(w.Settings.Sites))].ID
				w.role(model.RoleHosts, own.ID, model.RoleHosts, model.RoleCloud, model.RoleRouter, model.RoleNotSet)
			}
		case 4:
			if router := w.inside[p.gateway]; router != 0 {
				w.role(model.RoleFirewall, router, model.RoleFirewall, model.RoleRouter, model.RoleNotSet)
			}
		case 5:
			w.Settings.Ranges[i].Site = []uint32{p.id, p.id, p.gateway.id}[r.IntN(3)]
		}
	}
}

// role gives the interface that had a role first one of some others.
func (w *World) role(first model.Role, router uint32, one ...model.Role) {
	i := slices.IndexFunc(w.Settings.Interfaces, func(x model.Interface) bool { return x.ID == router*roles+uint32(first) })
	w.Settings.Interfaces[i].Role = one[w.r.IntN(len(one))]
}
