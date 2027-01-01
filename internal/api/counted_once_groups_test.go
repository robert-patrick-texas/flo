package api

import (
	"fmt"
	"maps"
	"net/netip"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// groupsOf does in Go what onceSQL does for all conversations.
func groupsOf(flows []model.Flow) []onceGroup {
	type target struct {
		src, dst netip.AddrPort
	}
	type amounts struct{ packets, bytes uint64 }
	all, order := map[target]map[seat]*amounts{}, []target{}
	counts, turned, back := map[netip.AddrPort]bool{}, map[netip.AddrPort]bool{}, map[netip.AddrPort]bool{} // the sources of which something counted, those with a packet that counted on its way to a firewall that turns it back, and those with any such packet
	kept, about := map[target]map[seat]uint64{}, map[target]*onceGroup{}
	for _, f := range flows {
		k, at := target{netip.AddrPortFrom(f.Src, f.SrcPort), netip.AddrPortFrom(f.Dst, f.DstPort)}, seat(uint64(f.Router)<<32|uint64(f.InIf))
		if f.Mark != model.Counted && f.Mark != model.Kept {
			continue
		}
		if all[k] == nil {
			all[k], order = map[seat]*amounts{}, append(order, k)
			about[k], kept[k] = &onceGroup{Site: f.SrcFacts.Site, Far: f.DstFacts.Site, Number: 1}, map[seat]uint64{}
		}
		g := about[k]
		g.Public = g.Public || f.DstFacts.Scope == model.ScopeFirewallNAT
		back[k.src] = back[k.src] || g.Public
		if f.Mark == model.Kept {
			kept[k][at] += f.Bytes
			continue
		}
		counts[k.src], turned[k.src] = true, turned[k.src] || g.Public
		if all[k][at] == nil {
			all[k][at] = &amounts{}
		}
		all[k][at].packets += f.Packets
		all[k][at].bytes += f.Bytes
	}
	var out []onceGroup
	var from []netip.AddrPort
	for _, k := range order {
		g := about[k]
		lo, hi := amounts{1 << 60, 1 << 60}, amounts{}
		for at, a := range all[k] {
			g.Counted = append(g.Counted, at)
			lo, hi = amounts{min(lo.packets, a.packets), min(lo.bytes, a.bytes)}, amounts{max(hi.packets, a.packets), max(hi.bytes, a.bytes)}
		}
		slices.Sort(g.Counted)
		if g.Bytes = float64(hi.bytes); len(g.Counted) == 0 {
			g.Bytes = float64(slices.Max(slices.Collect(maps.Values(kept[k]))))
		}
		if len(g.Counted) > 1 {
			g.Same = hi.packets-lo.packets <= hi.packets/20 && hi.bytes-lo.bytes <= hi.bytes/20
			g.Exact, g.Judged = hi == lo, lo.packets >= onceEnough
		}
		if lost := len(g.Counted) == 0 && !(g.Public && counts[k.src] || turned[k.src]) && (g.Site >= model.FirstNumber || g.Site == model.SiteOutside); lost {
			g.Kept, g.Back = slices.Sorted(maps.Keys(kept[k])), back[k.src]
		} else {
			g.Far, g.Public = 0, false
		}
		out, from = append(out, *g), append(from, k.src)
	}
	return withLargest(out, from)
}

// withLargest adds to each conversation what its source sent in all that counted at the same interfaces.
func withLargest(groups []onceGroup, from []netip.AddrPort) []onceGroup {
	sources := map[string]float64{}
	key := func(i int) string { return fmt.Sprint(from[i], groups[i].Counted) }
	for i := range groups {
		sources[key(i)] += groups[i].Bytes
	}
	for i := range groups {
		groups[i].Largest = sources[key(i)]
	}
	return groups
}
