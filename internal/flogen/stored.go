package flogen

import (
	"net/netip"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// stored is a record as flo must store it, by the plan of the network. It takes a second for the way to the collector.
func (l *Leg) stored(h *Hop, a model.Amount, start, end, exported int64) *model.Flow {
	srcPort, dstPort := l.ports(h)
	f := &model.Flow{
		Record: model.Record{Router: h.In.Router, Start: start, End: end, Exported: exported, Received: exported + 1000,
			Src: h.Src.Address, Dst: h.Dst.Address, SrcPort: srcPort, DstPort: dstPort, Protocol: l.Protocol, TCPFlags: l.Flags, DSCP: l.DSCP,
			NextHop: h.Next, Bytes: a.Bytes, Packets: a.Packets, InIf: h.In.index, SrcAS: h.Src.AS, DstAS: h.Dst.AS},
		SrcFacts: h.Src.Facts, DstFacts: h.Dst.Facts, InRole: h.In.Role, Mark: h.Mark, Category: model.Unclassified, Rule: model.RuleNone, Initiator: model.BySource, Settings: 1,
	}
	if h.Outer {
		f.Protocol, f.TCPFlags = h.header.protocol, 0
	}
	if h.Out != nil {
		f.OutIf = h.Out.index
	}
	if l.answer {
		f.Initiator = model.ByDestination
	}
	if h.Next == netip.IPv4Unspecified() || h.Next == netip.IPv6Unspecified() {
		f.NextHop = netip.Addr{}
	}
	if !h.Outer || l.App == "Voice and video" { // a tunnel keeps the marking of a call, and nothing else of the flow
		f.Category, f.Rule = l.category.ID, l.category.rule
	}
	return f
}

// inside gives the record of the packet that a tunnel wraps, as the first router saw it without the tunnel. Any other record is its own.
func (l *Leg) inside(h *Hop, f *model.Flow) *model.Flow {
	if !h.Outer {
		return f
	}
	for i := range l.Hops {
		if first := &l.Hops[i]; !first.Outer {
			return l.stored(first, model.Amount{Bytes: f.Bytes - h.header.adds*f.Packets, Packets: f.Packets}, f.Start, f.End, f.Exported)
		}
	}
	return f
}

// kind is a category with the rule that finds it.
type kind struct {
	ID   uint16
	rule uint32
}

// kindOf finds the number of an application's category in the settings. Its first rule stands for all.
func (n *Network) kindOf(name string) kind {
	for _, c := range n.Settings.Categories {
		if c.Name == name && len(c.Rules) > 0 {
			return kind{c.ID, c.Rules[0].Number}
		}
	}
	return kind{model.Unclassified, model.RuleNone}
}
