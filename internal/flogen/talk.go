package flogen

import (
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/truth"
)

// Talk is one conversation: what the client sends, and what the server answers.
type Talk struct {
	Client, Server     *End
	ClientPort, Port   uint16
	Protocol, DSCP     uint8
	App                string
	Start, Length      int64 // ms
	Up, Down           volume
	There, Back        Via
	Split              bool // the packets of the client take both routers of its site in turn
	upFlags, downFlags uint16
}

type volume struct{ Bytes, Packets uint64 }

// Leg is one direction of a conversation on one path.
type Leg struct {
	Src, Dst         *End // as at the client or the server
	SrcPort, DstPort uint16
	Protocol, DSCP   uint8
	Flags            uint16
	App              string
	Start, End       int64
	volume
	Hops     []Hop
	category kind
	answer   bool // it goes from the server to the client
}

const (
	icmp4 = 1
	icmp6 = 58
	esp   = 50
	tcp   = 6
)

// legs gives the directions of a conversation. last is the end of the scenario in ms: no flow goes past it.
func (n *Network) legs(t *Talk, last int64) []*Leg {
	up := &Leg{Src: t.Client, Dst: t.Server, SrcPort: t.ClientPort, DstPort: t.Port, Protocol: t.Protocol, DSCP: t.DSCP, App: t.App,
		Start: t.Start, End: min(t.Start+t.Length, last), volume: t.Up, Flags: t.upFlags, category: n.kindOf(t.App)}
	if t.There.Public != nil && (t.Client.at != nil || t.There.Direct) { // what the first router sees is the public address
		up.Dst = t.There.Public
	}
	var legs []*Leg
	if t.Up.Packets > 0 {
		legs = append(legs, up)
		up.Hops = n.path(up.Src, up.Dst, t.There)
	}
	if t.Split {
		half := *up
		half.volume = volume{up.Bytes / 2, up.Packets / 2}
		up.Bytes, up.Packets = up.Bytes-half.Bytes, up.Packets-half.Packets
		via := t.There
		via.Second = !via.Second
		half.Hops = n.path(half.Src, half.Dst, via)
		legs = append(legs, &half)
	}
	if t.Down.Packets == 0 {
		return legs
	}
	down := &Leg{Src: t.Server, Dst: t.Client, SrcPort: t.Port, DstPort: t.ClientPort, Protocol: t.Protocol, DSCP: t.DSCP, App: t.App,
		Start: min(t.Start+15, last), volume: t.Down, Flags: t.downFlags, category: up.category, answer: true}
	down.End = max(down.Start, min(t.Start+t.Length+10, last))
	switch t.Protocol {
	case icmp4:
		up.SrcPort, up.DstPort, down.SrcPort, down.DstPort = 0, 8<<8, 0, 0
	case icmp6:
		up.SrcPort, up.DstPort, down.SrcPort, down.DstPort = 0, 128<<8, 0, 129<<8
	}
	down.Hops = n.path(down.Src, down.Dst, t.Back)
	return append(legs, down)
}

// flow is the leg as the truth takes it. The ends are those that the counting router sees.
func (l *Leg) flow() *truth.Flow {
	f := &truth.Flow{Src: &l.Src.End, Dst: &l.Dst.End, Application: l.App, Start: l.Start, End: l.End, Bytes: l.Bytes, Packets: l.Packets, Seen: make([]truth.Sighting, len(l.Hops))}
	for i := range l.Hops {
		h := &l.Hops[i]
		s := truth.Sighting{In: h.In.name, Counts: h.Mark == model.Counted, SeenOutside: h.Mark == model.Outside, Clock: h.clock(i)}
		if h.Out != nil {
			s.Out = h.Out.name
		}
		if h.Outer {
			s.Extra = tunnelBytes
		}
		if s.Counts {
			f.Src, f.Dst = &h.Src.End, &h.Dst.End
		}
		f.Seen[i] = s
	}
	return f
}

// records is how many records all routers send for the leg.
func (l *Leg) records() (n int) {
	for i := range l.Hops {
		n += l.Hops[i].clock(i).Count(l.Start, l.End)
	}
	return n
}

// ports gives the ports as one router sees them: the firewall gives a flow behind its address another one.
func (l *Leg) ports(h *Hop) (src, dst uint16) {
	src, dst = l.SrcPort, l.DstPort
	if h.Outer {
		return 0, 0
	}
	if l.Protocol == icmp4 || l.Protocol == icmp6 {
		return src, dst
	}
	if h.Src.name == "nat" {
		src = firstClientPort + (src*7+13)%clientPorts
	}
	if h.Dst.name == "nat" {
		dst = firstClientPort + (dst*7+13)%clientPorts
	}
	return src, dst
}

// A client's port is in the range for that, where no rule of a category looks.
const (
	firstClientPort = 49152
	clientPorts     = 16384
)

const publishedServers = 8

// published gives a server of a gateway that the Internet can reach, and its public address.
func (n *Network) published(g *Site, family, i int) (public, server *End) {
	public = n.end(g.zones["published"][family], i%publishedServers)
	home := n.sites[public.Site]
	return public, n.end(home.zones["servers"][family], i%publishedServers)
}
