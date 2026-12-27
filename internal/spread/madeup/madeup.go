// Package madeup gives the tests of the store flows with every field set: all marks, IPv4 and IPv6, providers, wrong
// clocks, and records that are longer than an hour. The same seed gives the same flows.
package madeup

import (
	"math/rand/v2"
	"net/netip"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Providers are the range numbers of the provider lists that the flows name.
func Providers(number uint32) bool { return number >= 1301 && number <= 1310 }

const (
	sites  = 250
	hosts  = 120
	ranges = 8 // for each site
)

// Flows makes n flows that arrive within a few seconds from at on.
func Flows(seed uint64, n int, at time.Time) []model.Flow {
	r := rand.New(rand.NewPCG(seed, 7))
	out := make([]model.Flow, n)
	for i := range out {
		out[i] = flow(r, at.UnixMilli()+r.Int64N(3_000))
	}
	return out
}

func flow(r *rand.Rand, received int64) model.Flow {
	packets := uint64(1 + r.IntN(1+r.IntN(5_000)))
	end := received - r.Int64N(2_000)
	f := model.Flow{
		Record: model.Record{
			Router: uint32(100 + r.IntN(500)), Domain: uint32(r.IntN(3)), Start: end - length(r), End: end, Exported: received - r.Int64N(50), Received: received,
			SrcPort: uint16(49_152 + r.IntN(16_000)), DstPort: 443, Protocol: 6, TCPFlags: uint16(r.IntN(256)), DSCP: uint8(r.IntN(3) * 10), VRF: uint32(r.IntN(2)),
			Bytes: packets * uint64(60+r.IntN(1_400)), Packets: packets, InIf: uint32(r.IntN(5)), OutIf: uint32(r.IntN(5)), SrcAS: 64_500, DstAS: 64_501,
		},
		InRole: model.RoleHosts, Mark: model.Mark(1 + r.IntN(4)), Category: uint16(100 + r.IntN(15)), Rule: 101, Initiator: model.Initiator(1 + r.IntN(3)), Settings: 57,
	}
	if r.IntN(50) == 0 { // a clock that is 10 minutes behind
		f.ClockShift, f.Clock, f.Start, f.End = 600_000, 600_000, f.Start-600_000, f.End-600_000
	}
	if r.IntN(4) == 0 {
		f.App, f.Tags = "ms-teams", []uint32{100, uint32(101 + r.IntN(5))}
	}
	v6 := r.IntN(4) == 0
	f.Src, f.SrcFacts = inside(r, v6)
	f.Dst, f.DstFacts = inside(r, v6)
	if r.IntN(2) == 0 {
		f.Dst, f.DstFacts = outside(r, v6)
	}
	switch r.IntN(50) {
	case 0:
		f.Src, f.SrcFacts = outside(r, v6)
	case 1:
		f.SrcFacts.Scope = model.ScopeFirewallNAT
	}
	if r.IntN(2) == 0 {
		f.Src, f.Dst, f.SrcFacts, f.DstFacts = f.Dst, f.Src, f.DstFacts, f.SrcFacts
	}
	if r.IntN(3) > 0 {
		f.NextHop = f.Dst
	}
	f.Leaving = f.Mark == model.Extra
	return f
}

func length(r *rand.Rand) int64 {
	if r.IntN(2_000) == 0 {
		return 4_000_000 // longer than one hour
	}
	return []int64{0, r.Int64N(1_000), r.Int64N(15_000), 60_000, 60_000}[r.IntN(5)]
}

func inside(r *rand.Rand, v6 bool) (netip.Addr, model.Facts) {
	site, host := r.IntN(sites), r.IntN(hosts)
	facts := model.Facts{Range: uint32(2_000 + site*ranges + host*ranges/hosts), Site: uint32(100 + site), Scope: model.ScopePrivate, Class: model.ClassInternal}
	if r.IntN(20) == 0 {
		facts.Class |= model.ClassWatched
	}
	if v6 {
		return netip.AddrFrom16([16]byte{0x20, 0x01, 0x0d, 0xb8, 0, byte(site), 15: byte(host)}), facts
	}
	return netip.AddrFrom4([4]byte{198, 18, byte(site), byte(host)}), facts
}

func outside(r *rand.Rand, v6 bool) (netip.Addr, model.Facts) {
	list, host := r.IntN(30), byte(r.IntN(250))
	facts := model.Facts{Range: model.RangeInternet, Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet, AS: uint32(64_500 + r.IntN(1_000))}
	switch {
	case list < 10:
		facts.Range = uint32(1301 + list)
	case list == 10: // a partner: a range of its own, on no provider's list
		facts.Range, facts.Class = 1999, model.ClassExtranet
	}
	if v6 {
		return netip.AddrFrom16([16]byte{0x20, 0x01, 0x0d, 0xb8, 0xff, byte(list), 15: host}), facts
	}
	return netip.AddrFrom4([4]byte{198, 19, byte(list), host}), facts
}
