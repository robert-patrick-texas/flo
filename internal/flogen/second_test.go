package flogen

import (
	"fmt"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/truth"
)

// second works the totals out again, from the packets and the settings alone, by the rules of docs/design/counting.md:
// the role of the interface decides. It shares no code with the truth but the names of its fields.
type second struct {
	s      *model.Settings
	got    model.Truth
	facts  map[netip.Addr]*found
	ports  map[uint32][]*model.Interface // by router
	minute map[int64]*model.Amount
	peers  map[netip.Addr]*model.Interface // the one for hosts or a cloud that has the address
	marks  map[string]int                  // "router mark"
	names  map[uint32]string
}

type found struct {
	number, site, org uint32
	scope             model.Scope
	class             model.Class
	label             uint32
	provider          string
}

func newSecond(s *model.Settings) *second {
	c := &second{s: s, facts: map[netip.Addr]*found{}, ports: map[uint32][]*model.Interface{}, minute: map[int64]*model.Amount{}, peers: map[netip.Addr]*model.Interface{}, marks: map[string]int{}, names: map[uint32]string{1: "outside", 2: "unknown", 3: "none"}}
	c.got = model.Truth{Sites: map[string]model.InOut{}, SitePairs: map[string]model.Amount{}, Applications: map[string]model.Amount{}, Interfaces: map[string]model.InOut{},
		Organizations: map[string]model.InOut{}, Groups: map[string]model.InOut{}, Providers: map[string]model.InOut{}, Hosts: map[string]model.InOut{}}
	for i := range s.Interfaces {
		f := &s.Interfaces[i]
		c.ports[f.Router] = append(c.ports[f.Router], f)
		if f.Role == model.RoleHosts || f.Role == model.RoleCloud {
			for _, a := range f.Addresses {
				c.peers[a] = f
			}
		}
	}
	for _, x := range s.Sites {
		c.names[x.ID] = x.Code
	}
	return c
}

func (c *second) port(router, index uint32, at int64) *model.Interface {
	for _, f := range c.ports[router] {
		for _, p := range f.Indexes {
			if p.Index == index && p.From.UnixMilli() <= at && (p.To == nil || at < p.To.UnixMilli()) {
				return f
			}
		}
	}
	return nil
}

func (c *second) find(a netip.Addr) *found {
	if f := c.facts[a]; f != nil {
		return f
	}
	f := &found{number: model.RangeInternet, site: model.SiteOutside, scope: model.ScopeInternet, class: model.ClassInternet}
	best := -1
	for _, p := range c.s.Providers {
		for _, x := range p.Prefixes {
			if x.Contains(a) {
				f.number, f.provider = p.Number, p.Name
			}
		}
	}
	switch {
	case a.IsMulticast():
		*f = found{number: model.RangeNone, site: model.SiteNone, scope: model.ScopeNone}
	case a.IsPrivate():
		*f = found{number: model.RangeUnassigned, site: model.SiteUnknown, scope: model.ScopePrivate, class: model.ClassInternal}
	}
	for _, r := range c.s.Ranges {
		if r.Prefix.Contains(a) && r.Prefix.Bits() > best {
			best = r.Prefix.Bits()
			*f = found{number: r.Number, site: r.Site, org: r.Organization, scope: r.Scope, class: r.Class, label: r.Label}
		}
	}
	c.facts[a] = f
	return f
}

func num(b []byte) (n uint64) {
	for _, x := range b {
		n = n<<8 | uint64(x)
	}
	return n
}

func addIn(m map[string]model.InOut, k string, a model.Amount)  { x := m[k]; x.In.Add(a); m[k] = x }
func addOut(m map[string]model.InOut, k string, a model.Amount) { x := m[k]; x.Out.Add(a); m[k] = x }

func (c *second) flow(r *model.Router, at int64, rec map[uint16][]byte) {
	v := func(four, six uint16) netip.Addr {
		b := rec[four]
		if b == nil {
			b = rec[six]
		}
		a, _ := netip.AddrFromSlice(b)
		return a
	}
	src, dst, next := v(8, 27), v(12, 28), v(15, 62)
	a := model.Amount{Bytes: num(rec[1]), Packets: num(rec[2]), Flows: 1}
	in, out := c.port(r.ID, uint32(num(rec[10])), at), c.port(r.ID, uint32(num(rec[14])), at)
	if in == nil {
		c.marks[r.Name+" unknown interface"]++
		return
	}
	if left := rec[61][0] == 1; left != (in.Measured == "leaving") || left && dst.IsMulticast() {
		c.marks[r.Name+" extra"]++ // measured at the end of the router that does not count
		return
	}
	addIn(c.got.Interfaces, r.Name+":"+in.Name, a)
	if out != nil {
		addOut(c.got.Interfaces, r.Name+":"+out.Name, a)
	}
	s, d := c.find(src), c.find(dst)
	mark := model.Kept
	switch in.Role {
	case model.RoleHosts, model.RoleCloud:
		counts := func(x *model.Interface) bool { return len(x.Only) == 0 || slices.Contains(x.Only, s.site) }
		if mark = model.Counted; !counts(in) {
			mark = model.Kept // it has counted where it entered
		} else if peer := c.peers[next]; peer != nil && peer.Router != r.ID && counts(peer) && (len(peer.Only) > 0 || slices.ContainsFunc(c.s.Routers, func(x model.Router) bool { return x.ID == peer.Router && x.Site == r.Site })) {
			mark = model.Kept // the next router counts it
		}
	case model.RoleFirewall:
		behind := slices.ContainsFunc(c.s.Sites, func(x model.Site) bool { // but for what the firewall of another gateway turns back
			return x.ID == s.site && slices.Contains(x.Gateways, r.Site) && !(d.scope == model.ScopeFirewallNAT && d.site != r.Site && slices.Contains(x.Gateways, d.site))
		}) // no site of these networks has a router behind a firewall
		if s.scope == model.ScopeInternet || behind {
			mark = model.Counted
		}
	case model.RoleOutside:
		mark = model.Outside
	}
	c.marks[r.Name+" "+mark.String()]++
	switch mark {
	case model.Outside:
		c.got.Outside.Add(a)
	case model.Counted:
		c.count(src, dst, s, d, rec, a)
	}
}

func (c *second) count(src, dst netip.Addr, s, d *found, rec map[uint16][]byte, a model.Amount) {
	g := &c.got
	g.Total.Add(a)
	pair := c.names[s.site] + ">" + c.names[d.site]
	x := g.SitePairs[pair]
	x.Add(a)
	g.SitePairs[pair] = x
	app := c.category(s, d, rec)
	x = g.Applications[app]
	x.Add(a)
	g.Applications[app] = x
	if s.site >= model.FirstNumber {
		addOut(g.Sites, c.names[s.site], a)
	}
	if d.site >= model.FirstNumber && d.site != s.site {
		addIn(g.Sites, c.names[d.site], a)
	}
	for _, o := range append(c.s.Organizations, model.Organization{}) {
		if from, to := c.within(s.org, o.ID), c.within(d.org, o.ID); from {
			addOut(g.Organizations, o.Code, a)
		} else if to {
			addIn(g.Organizations, o.Code, a)
		}
	}
	far, add := d, addOut
	if c.rank(d) > c.rank(s) {
		far, add = s, addIn
	}
	for i := range c.s.Groups {
		if c.holds(&c.s.Groups[i], far) {
			add(g.Groups, c.s.Groups[i].Slug, a)
		}
	}
	if far.provider != "" {
		add(g.Providers, far.provider, a)
	}
	if s.scope.Enterprise() {
		addOut(g.Hosts, src.String(), a)
	}
	if d.scope.Enterprise() && src != dst {
		addIn(g.Hosts, dst.String(), a)
	}
	c.spread(int64(num(rec[152])), int64(num(rec[153])), a)
}

func (c *second) within(org, parent uint32) bool {
	for org != parent && org != 0 {
		i := slices.IndexFunc(c.s.Organizations, func(o model.Organization) bool { return o.ID == org })
		org = c.s.Organizations[i].Parent
		if org == 0 {
			return false
		}
	}
	return org == parent
}

func (c *second) rank(f *found) int {
	for _, x := range c.s.Sites {
		if x.ID == f.site {
			return 6 - min(2, int(x.Kind))
		}
	}
	return 4 - int([]uint32{0, 2, 1, 3}[f.site])
}

func (c *second) holds(g *model.Group, f *found) bool {
	in := func(m model.Members) bool {
		return m.Enterprise && f.scope != model.ScopeInternet || m.Classes&f.class != 0 || slices.Contains(m.Labels, f.label) ||
			slices.ContainsFunc(m.Groups, func(id uint32) bool {
				i := slices.IndexFunc(c.s.Groups, func(x model.Group) bool { return x.ID == id })
				return c.holds(&c.s.Groups[i], f)
			})
	}
	return (g.Rest || in(g.Includes)) && !in(g.Excludes)
}

func (c *second) category(s, d *found, rec map[uint16][]byte) string {
	protocol, dscp := rec[4][0], rec[5][0]>>2
	end := func(r *model.Rule, port uint16, f *found) bool {
		if len(r.Ports) > 0 && !slices.ContainsFunc(r.Ports, func(p model.PortRange) bool { return port >= p.From && port <= p.To }) {
			return false
		}
		return len(r.Providers) == 0 || slices.Contains(r.Providers, f.number)
	}
	for _, x := range c.s.Categories {
		for i := range x.Rules {
			r := &x.Rules[i]
			if len(r.DSCP) > 0 && !slices.Contains(r.DSCP, dscp) || len(r.Protocols) > 0 && !slices.Contains(r.Protocols, protocol) {
				continue
			}
			if end(r, uint16(num(rec[7])), s) || end(r, uint16(num(rec[11])), d) {
				return x.Name
			}
		}
	}
	return "Unclassified"
}

func (c *second) spread(start, end int64, a model.Amount) {
	before := model.Amount{}
	for m := start / 60000; ; m++ {
		upTo := a
		if stop := (m + 1) * 60000; stop < end {
			upTo = model.Amount{Bytes: a.Bytes * uint64(stop-start) / uint64(end-start), Packets: a.Packets * uint64(stop-start) / uint64(end-start)}
		}
		if c.minute[m] == nil {
			c.minute[m] = &model.Amount{}
		}
		c.minute[m].Bytes += upTo.Bytes - before.Bytes
		c.minute[m].Packets += upTo.Packets - before.Packets
		if m == start/60000 {
			c.minute[m].Flows++
		}
		if before = upTo; (m+1)*60000 >= end {
			return
		}
	}
}

// truth gives what the packets say. Of the hosts it keeps those that the truth names.
func (c *second) truth(like *model.Truth) *model.Truth {
	for k := range c.got.Hosts {
		if _, ok := like.Hosts[k]; !ok {
			delete(c.got.Hosts, k)
		}
	}
	for m, a := range c.minute {
		c.got.Minutes = append(c.got.Minutes, model.MinuteAmount{Time: time.Unix(m*60, 0).UTC(), Amount: *a})
	}
	return &c.got
}

// played runs a scenario as it stands, and gives the truth.
func played(t *testing.T, r *Run) *model.Truth {
	t.Helper()
	if err := r.Prepare(); err != nil {
		t.Fatal(err)
	}
	want, err := r.Play(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return want
}

// play runs a scenario and works its totals out twice.
func play(t *testing.T, s *Scenario) (*Run, *model.Truth, *second, *reader) {
	t.Helper()
	r := &Run{Scenario: s}
	if err := r.Prepare(); err != nil {
		t.Fatal(err)
	}
	c := newSecond(r.Network.Settings)
	rd := newReader(t, r.Network.Settings, c.flow)
	r.OnPacket = rd.packet
	want, err := r.Play(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rd.again()
	return r, want, c, rd
}

// agree holds the two calculations against each other.
func agree(t *testing.T, want *model.Truth, c *second) {
	t.Helper()
	d := truth.Differences(want, c.truth(want), want.Total.Flows*2+10)
	for i, line := range d {
		if i == 25 {
			t.Fatalf("and %d more", len(d)-i)
		}
		t.Error(line)
	}
	if len(d) > 0 {
		t.Log(fmt.Sprint(c.marks))
	}
}
