package counting

import (
	"math/rand/v2"
	"net/netip"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/counting/madeup"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// onLANs is a field site whose router measures both directions on its two LANs, and nothing on the tunnel and on the line. A VPN lies behind
// the firewall of the line.
func onLANs() *model.Settings {
	port := func(index uint32, role model.Role, measured string) model.Interface {
		return model.Interface{ID: 500 + index, Router: 301, Role: role, Measured: measured, Indexes: always(index)}
	}
	return &model.Settings{
		Sites:   []model.Site{{ID: s01, Kind: model.FieldSite}, {ID: vpn, Kind: model.FieldSite, Gateways: []uint32{s01}}},
		Routers: []model.Router{{ID: 301, Site: s01}, {ID: 302, Site: s01}},
		Interfaces: []model.Interface{port(1, model.RoleHosts, ""), port(2, model.RoleHosts, ""), port(3, model.RoleTunnel, "leaving"), port(4, model.RoleFirewall, "leaving"), port(5, model.RoleOutside, "leaving"),
			port(6, model.RoleNotSet, "leaving"), port(7, model.RoleFirewall, ""), {ID: 521, Router: 302, Role: model.RoleHosts, Indexes: always(1), Addresses: addresses("198.18.1.2")}},
	}
}

// A record that the router makes as traffic leaves gets the mark that one of its arrival would get, where the interface that it came in by says
// so. Every other one is extra, and so is one of the arrival at such an interface.
func TestWhatIsMeasuredWhereItLeaves(t *testing.T) {
	c := New(onLANs())
	private := model.Facts{Site: s01, Scope: model.ScopePrivate}
	for _, x := range []struct {
		what    string
		in      uint32
		leaving bool
		src     model.Facts
		change  func(*model.Record)
		want    model.Mark
	}{
		{"the Internet answers by the line, and it leaves by a LAN", 4, true, outside, nil, model.Counted},
		{"the same as it arrives on the line", 4, false, outside, nil, model.Extra},
		{"the data center answers through the tunnel", 3, true, private, nil, model.Kept},
		{"the same as it arrives from the tunnel", 3, false, private, nil, model.Extra},
		{"the firewall of the line turns back what the site sent", 4, true, private, nil, model.Kept},
		{"a person on the VPN behind it sends", 4, true, model.Facts{Site: vpn, Scope: model.ScopePrivate}, nil, model.Counted},
		{"one LAN to the other, as it arrives", 1, false, private, nil, model.Counted},
		{"the same as it leaves", 1, true, private, nil, model.Extra},
		{"the Internet to the Internet", 5, true, outside, nil, model.Outside},
		{"an interface without a role", 6, true, outside, nil, model.Kept},
		{"a second line, which says nothing", 7, true, outside, nil, model.Extra},
		{"the router itself", 0, true, private, nil, model.Extra},
		{"an interface that nobody knows", 77, true, outside, nil, model.Extra},
		{"multicast, which can leave by several interfaces", 4, true, outside, func(r *model.Record) { r.Dst = netip.MustParseAddr("239.1.1.1") }, model.Extra},
		{"the same in IPv6", 4, true, outside, func(r *model.Record) { r.Dst = netip.MustParseAddr("ff3e::8000:1") }, model.Extra},
		{"an amount that cannot be", 4, true, outside, func(r *model.Record) { r.Bytes, r.Packets = 1<<63, 3 }, model.Extra},
		{"over the LAN to a second router, which counts it", 4, true, outside, func(r *model.Record) { r.NextHop = netip.MustParseAddr("198.18.1.2") }, model.Kept},
	} {
		r := &model.Record{Router: 301, InIf: x.in, OutIf: 2, Leaving: x.leaving, Exported: at, Dst: netip.MustParseAddr("198.18.1.9")}
		if x.change != nil {
			x.change(r)
		}
		if in, role := c.Input(r); c.Mark(r, in, role, x.src, model.Facts{}) != x.want {
			t.Errorf("%s: %s, want %s", x.what, c.Mark(r, in, role, x.src, model.Facts{}), x.want)
		}
	}
	if p := c.Part(301, s01, at/minute); !p.Out || !p.Line {
		t.Errorf("the router counts what the site sends, and what it gets by its line: %+v", p)
	}
}

// TestOneRecordOfTwoCounts: whatever each router measures, and whatever the settings say of it, a packet counts once where the router made the
// record that they ask for, and else not at all.
func TestOneRecordOfTwoCounts(t *testing.T) {
	seen := map[[2]int]int{}
	for seed := range uint64(400) {
		w := madeup.New(rand.New(rand.NewPCG(seed, 67)))
		if seed%2 == 1 {
			w.Renumber(time.UnixMilli(at + int64(seed%4)*500)) // before the packets, or after them
		}
		var all []madeup.Packet
		for range 6 {
			for range 30 {
				all = append(all, w.Packet())
			}
			w.Remeasure() // a packet of before has the records of then
			c := New(&w.Settings)
			for _, x := range all {
				want := 0
				if x.Told {
					want, _ = x.Arrived(&w.Settings, x.Src.Site)
				} else if x.Seen && x.Measured(&w.Settings) {
					want = 1
				}
				n := often(c, x)
				if n != want || n > 1 {
					t.Fatalf("network %d: a packet of %s counts %d times, want %d: %+v", seed, x.About, n, want, x)
				}
				seen[[2]int{len(x.Records(0, at)), n}]++
			}
		}
	}
	if len(seen) < 10 {
		t.Errorf("the networks lack a case. By records and how often it counts: %v", seen)
	}
}
