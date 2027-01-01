// Package tunnels says which tunnel of a VPN or a partner a flow record outside the firewall belongs to (docs/DECISIONS.md, D-81). The rule stands here
// once: flo-worker counts by it, and the pages ask by it.
//
// Each record belongs to one tunnel at most. One of its two ends is an outside address of the tunnel, and the other one is the other end. A
// tunnel that names the other end wins over one that takes anybody, and among those that name it the smaller range wins.
package tunnels

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"net/netip"
	"slices"

	"github.com/gaissmai/bart"
)

// The protocols that a tunnel can use.
const (
	tcp = 6
	udp = 17
	esp = 50
)

// Tunnel is one way by which encrypted traffic goes, as an admin typed it.
type Tunnel struct {
	Number  uint32         // from model.FirstNumber on
	Outside []netip.Addr   // the addresses of the gateway or the connector here, as the Internet sees them
	Anybody bool           // the other end can be at any address, as for people on a VPN. Else Other and Listed say where it is
	Other   []netip.Prefix // the other end, as typed: masked, and IPv4 as IPv4
	Listed  []netip.Prefix // the other end by a provider list, which changes by itself. None now: nothing fits. What is typed wins over it
	Ports   []Port         // of the gateway, beside those that flo knows. They matter with Anybody alone
}

// Table answers for all tunnels. Nobody changes one: other tunnels are another table. The zero value has none.
type Table struct {
	gateways map[netip.Addr]*gateway
	mark     uint64
}

// gateway is what one outside address has.
type gateway struct {
	anybody *Tunnel // nil: none takes anybody
	named   bart.Table[claim]
}

// claim is a range at the other end, and the tunnel that has it.
type claim struct {
	tunnel uint32
	bits   int
	listed bool
}

// Conflict is the error for two tunnels that would take the same records. Whoever saves tunnels refuses the second one, and names the first.
type Conflict struct {
	First, Second uint32
	Outside       netip.Addr   // the address that both have
	Other         netip.Prefix // the range that both name. The zero value: both take anybody
}

func (c *Conflict) Error() string {
	if !c.Other.IsValid() {
		return fmt.Sprintf("the tunnels %d and %d both take anybody at %s", c.First, c.Second, c.Outside)
	}
	return fmt.Sprintf("the tunnels %d and %d both take what goes between %s and %s", c.First, c.Second, c.Outside, c.Other)
}

// New makes a table. A tunnel that is none, or that takes the same records as another one, is an error (Conflict). Two provider lists can come to
// hold the same range at any time, so that is none: the lower number has it.
func New(list []Tunnel) (*Table, error) {
	list = slices.Clone(list)
	slices.SortFunc(list, func(a, b Tunnel) int { return int(a.Number) - int(b.Number) })
	t := &Table{gateways: map[netip.Addr]*gateway{}}
	for i := range list {
		if err := list[i].check(); err != nil {
			return nil, fmt.Errorf("the tunnel %d %w", list[i].Number, err)
		}
		for _, at := range list[i].Outside {
			if err := t.add(at, &list[i]); err != nil {
				return nil, err
			}
		}
	}
	t.mark = markOf(list)
	return t, nil
}

func (x *Tunnel) check() error {
	normal := func(p netip.Prefix) bool { return p.IsValid() && p == p.Masked() && !p.Addr().Is4In6() }
	switch {
	case x.Number == 0:
		return fmt.Errorf("has no number")
	case len(x.Outside) == 0:
		return fmt.Errorf("has no outside address")
	case slices.ContainsFunc(x.Outside, func(a netip.Addr) bool { return !a.IsValid() || a.Is4In6() || a.Zone() != "" }):
		return fmt.Errorf("has an outside address that is not in its normal form")
	case x.Anybody && len(x.Other)+len(x.Listed) > 0:
		return fmt.Errorf("takes anybody, and names the other end")
	case !slices.ContainsFunc(x.Other, func(p netip.Prefix) bool { return !normal(p) }) && !slices.ContainsFunc(x.Listed, func(p netip.Prefix) bool { return !normal(p) }):
		return nil
	}
	return fmt.Errorf("has a range at the other end that is not in its normal form")
}

func (t *Table) add(at netip.Addr, x *Tunnel) error {
	g := t.gateways[at]
	if g == nil {
		g = new(gateway)
		t.gateways[at] = g
	}
	if x.Anybody {
		if g.anybody != nil && g.anybody.Number != x.Number {
			return &Conflict{First: g.anybody.Number, Second: x.Number, Outside: at}
		}
		g.anybody = x
	}
	for _, p := range x.Other {
		if there, ok := g.named.Get(p); ok && there.tunnel != x.Number && !there.listed {
			return &Conflict{First: there.tunnel, Second: x.Number, Outside: at, Other: p}
		}
		// The same line, typed from its other end: both would take each of its records.
		if from := t.gateways[p.Addr()]; from != nil && p.IsSingleIP() {
			if there, ok := from.named.Get(netip.PrefixFrom(at, at.BitLen())); ok && there.tunnel != x.Number && !there.listed {
				return &Conflict{First: there.tunnel, Second: x.Number, Outside: at, Other: p}
			}
		}
		g.named.Insert(p, claim{x.Number, p.Bits(), false})
	}
	for _, p := range x.Listed {
		if _, ok := g.named.Get(p); !ok {
			g.named.Insert(p, claim{x.Number, p.Bits(), true})
		}
	}
	return nil
}

// Find gives the tunnel that a record outside the firewall belongs to. in is true for what the gateway here received, and wrap says how it is wrapped.
// 0: none.
func (t *Table) Find(src, dst netip.Addr, protocol uint8, srcPort, dstPort uint16) (tunnel uint32, in bool, wrap Wrap) {
	src, dst = src.Unmap(), dst.Unmap()
	got, gotBits := t.at(dst, src, protocol, dstPort)
	sent, sentBits := t.at(src, dst, protocol, srcPort)
	// Both ends can be a gateway of ours. Then the closer condition wins, and for the same one the lower number: so both directions have one tunnel.
	// Two addresses of one tunnel: the lower one is the gateway.
	switch {
	case got == 0 || sent == 0:
		in = got != 0
	case gotBits != sentBits:
		in = gotBits > sentBits
	case got != sent:
		in = got < sent
	default:
		in = dst.Less(src)
	}
	switch {
	case in:
		return got, true, wrapOf(protocol, dstPort, srcPort)
	case sent != 0:
		return sent, false, wrapOf(protocol, srcPort, dstPort)
	}
	return 0, false, 0
}

// at gives the tunnel of a gateway for one other end, and how many bits of that end it names: -1 for anybody.
func (t *Table) at(gateway, other netip.Addr, protocol uint8, port uint16) (tunnel uint32, bits int) {
	g := t.gateways[gateway]
	if g == nil || protocol != esp && protocol != udp && protocol != tcp {
		return 0, -1
	}
	if c, ok := g.named.Lookup(other); ok {
		return c.tunnel, c.bits
	}
	if g.anybody == nil || !g.anybody.answers(protocol, port) {
		return 0, -1
	}
	return g.anybody.Number, -1
}

// answers says whether a tunnel for anybody has a port of the gateway. That address can do NAT for people inside too, and their traffic is none of
// the tunnel's.
func (x *Tunnel) answers(protocol uint8, port uint16) bool {
	switch {
	case protocol == esp, port == 443:
		return true
	case protocol == udp && (port == portIKE || port == portNAT || port == portGlobalProtect):
		return true
	}
	return slices.Contains(x.Ports, Port{protocol, port})
}

// Gateways gives every outside address, in order. A record with none of them belongs to no tunnel, so nobody needs to read it.
func (t *Table) Gateways() []netip.Addr {
	out := make([]netip.Addr, 0, len(t.gateways))
	for a := range t.gateways {
		out = append(out, a)
	}
	slices.SortFunc(out, netip.Addr.Compare)
	return out
}

// Mark stands for the rule of a table: the same one in every program, and after a restart. Two tables with one mark give each record to the same
// tunnel. 0: there is no tunnel.
func (t *Table) Mark() uint64 { return t.mark }

func markOf(list []Tunnel) uint64 {
	if len(list) == 0 {
		return 0
	}
	h := sha256.New()
	for _, x := range list {
		listed := slices.SortedFunc(slices.Values(x.Listed), netip.Prefix.Compare) // a copy: all who use the settings share the list
		fmt.Fprintln(h, x.Number, x.Outside, x.Anybody, x.Other, listed, x.Ports)
	}
	return max(1, binary.LittleEndian.Uint64(h.Sum(nil)))
}
