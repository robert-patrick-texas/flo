package flogen

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/tunnels"
)

// TestTunnelsChangeNoTotal: what an Internet router sees encrypted is outside. With it, each total of the enterprise is the same as without it, to the byte and to
// the minute.
func TestTunnelsChangeNoTotal(t *testing.T) {
	for name, more := range map[string]bool{"flow-21": true, "flow-22": false, "flow-23": true, "case-behind": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			with := load(t, name)
			with.Network.Tunnels = tunnelsRight
			_, had, _, _ := play(t, load(t, name))
			_, got, c, _ := play(t, with)
			agree(t, got, c)
			if (got.Outside.Bytes > had.Outside.Bytes) != more {
				t.Errorf("outside there are %d bytes with the tunnels, and %d without", got.Outside.Bytes, had.Outside.Bytes)
			}
			a, b := *had, *got
			for _, x := range []*model.Truth{&a, &b} { // the Internet routers alone see more
				x.Outside, x.Sent, x.Expect = model.Amount{}, nil, nil
				x.Interfaces = maps.Clone(x.Interfaces)
				maps.DeleteFunc(x.Interfaces, func(name string, _ model.InOut) bool { return len(name) > 8 && name[4:8] == "inet" })
			}
			if !reflect.DeepEqual(a, b) {
				t.Errorf("the tunnels change a total:\n%+v\n%+v", a, b)
			}
		})
	}
}

// TestAPartnerHasOneName: its connection is called as the organization of its addresses. With two names, a person looks for its traffic under the wrong one.
func TestAPartnerHasOneName(t *testing.T) {
	s := load(t, "flow-21")
	s.Network.Tunnels = tunnelsRight
	r := &Run{Scenario: s}
	if err := r.Prepare(); err != nil {
		t.Fatal(err)
	}
	now := r.Network.Settings
	owners := 0
	for _, c := range now.Connections {
		for _, own := range c.Ranges {
			for _, x := range now.Ranges {
				i := slices.IndexFunc(now.Organizations, func(o model.Organization) bool { return o.ID == x.Organization })
				if i < 0 || !x.Prefix.Contains(own.Addr()) {
					continue
				}
				if owners++; now.Organizations[i].Name != c.Name {
					t.Errorf("the connection %s has addresses of %s", c.Name, now.Organizations[i].Name)
				}
			}
		}
	}
	if owners == 0 {
		t.Error("no connection has addresses of an organization")
	}
}

// TestEachTunnelIsFound: each encrypted record outside belongs to its tunnel by the settings of the network, with the way in which it is wrapped, and nothing else
// that the Internet routers see belongs to any. So it holds for the address that also does NAT.
func TestEachTunnelIsFound(t *testing.T) {
	s := load(t, "case-vpn")
	r := &Run{Scenario: s}
	if err := r.Prepare(); err != nil {
		t.Fatal(err)
	}
	table, err := r.Network.Settings.Tunnels()
	if err != nil {
		t.Fatal(err)
	}
	names := map[uint32]string{}
	for _, c := range r.Network.Settings.Connections {
		for _, x := range c.Tunnels {
			names[x.ID] = c.Name + " " + r.Network.codes[x.EndsAt]
		}
	}
	got, other, nat := map[string]int{}, 0, 0
	r.OnFlow = func(f *model.Flow) error {
		tunnel, _, wrap := table.Find(f.Src, f.Dst, f.Protocol, f.SrcPort, f.DstPort)
		if f.Mark != model.Outside {
			if tunnel != 0 {
				t.Errorf("a record inside belongs to a tunnel: %+v", f.Record)
			}
			return nil
		}
		version := " by IPv4"
		if f.Src.Is6() {
			version = " by IPv6"
		}
		if tunnel != 0 {
			got[names[tunnel]+" "+wrap.String()+version]++
			return nil
		}
		other++
		for _, a := range table.Gateways() {
			if f.Src == a || f.Dst == a {
				nat++
			}
		}
		return nil
	}
	if _, err := r.Play(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := []string{"VPN East DC1 esp-udp by IPv4", "VPN West DC2 udp by IPv4", "VPN West DC2 udp by IPv6", "VPN West DC2 tls by IPv4", "VPN West DC2 tls by IPv6", "Cloud access DC1 udp by IPv4", "Cloud access DC2 udp by IPv4", "Example supplier DC1 esp by IPv4"}
	for _, name := range want {
		if got[name] == 0 {
			t.Errorf("there is no record of %s", name)
		}
	}
	if len(got) != len(want) || other == 0 || nat == 0 {
		t.Errorf("got %v, %d other records outside, and %d of them at a gateway", got, other, nat)
	}
}

// TestThePartnerTakesTheBackup when its main tunnel is down.
func TestThePartnerTakesTheBackup(t *testing.T) {
	s := load(t, "case-vpn")
	r := &Run{Scenario: s}
	if err := r.Prepare(); err != nil {
		t.Fatal(err)
	}
	from := s.From.UnixMilli() + 16_000
	r.Network.FailPartner(func(ms int64) bool { return ms >= from })
	table, _ := r.Network.Settings.Tunnels()
	seen := map[uint32]int{}
	r.OnFlow = func(f *model.Flow) error {
		if tunnel, _, wrap := table.Find(f.Src, f.Dst, f.Protocol, f.SrcPort, f.DstPort); wrap == tunnels.ESP {
			seen[tunnel]++
		}
		return nil
	}
	if _, err := r.Play(t.Context()); err != nil {
		t.Fatal(err)
	}
	partner := r.Network.Settings.Connections[3].Tunnels
	if seen[partner[0].ID] == 0 || seen[partner[1].ID] == 0 || len(seen) != 2 {
		t.Errorf("the records of ESP by tunnel are %v", seen)
	}
}
