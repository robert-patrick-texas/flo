package model

import (
	"encoding/json"
	"errors"
	"net/netip"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/tunnels"
)

// The release before knows one gateway of a site, in the field behind. After an update flod starts on the file that it wrote, and after a way
// back it reads the file of this release: then the first gateway is the one that it takes.
func TestTheGatewaysInTheFileOfTheReleaseBefore(t *testing.T) {
	type older struct {
		Sites []struct {
			ID     uint32 `json:"id"`
			Behind uint32 `json:"behind,omitempty"`
		} `json:"sites"`
		Interfaces []struct {
			Role Role `json:"role"`
		} `json:"interfaces"`
	}
	path := filepath.Join(t.TempDir(), SettingsFile)
	s := &Settings{Sites: []Site{{ID: 101, Kind: Gateway}, {ID: 102, Kind: Gateway}, {ID: 103, Kind: FieldSite, Gateways: []uint32{102, 101}}, {ID: 104, Kind: FieldSite, Gateways: []uint32{101}, Deleted: true}},
		Interfaces: []Interface{{ID: 501, Role: RoleHosts, Only: []uint32{101, 102}}}}
	if err := WriteSettings(path, s); err != nil {
		t.Fatal(err)
	}
	back, err := ReadSettings(path)
	if err != nil || !reflect.DeepEqual(back.Sites, s.Sites) || !slices.Equal(back.Interfaces[0].Only, s.Interfaces[0].Only) {
		t.Errorf("written and read: %+v, %v", back, err)
	}
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var before older
	if err := json.Unmarshal(data, &before); err != nil || len(before.Sites) != 4 || before.Sites[0].Behind != 0 || before.Sites[2].Behind != 102 || before.Sites[3].Behind != 101 || before.Interfaces[0].Role != RoleHosts {
		t.Errorf("the release before reads %+v, %v", before, err)
	}
	var site Site
	if err := json.Unmarshal([]byte(`{"id": 103, "kind": "field", "behind": 101}`), &site); err != nil || !slices.Equal(site.Gateways, []uint32{101}) || site.Kind != FieldSite {
		t.Errorf("its file gives %+v, %v", site, err)
	}
}

func TestTheTunnelsOfTheSettings(t *testing.T) {
	gateway, other := netip.MustParseAddr("203.0.113.90"), netip.MustParseAddr("198.51.100.44")
	s := &Settings{Providers: []Provider{{Number: 1301, Prefixes: []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}}},
		Connections: []Connection{{ID: 100, Kind: ConnectionVPN, Tunnels: []Tunnel{{ID: 101, Outside: []netip.Addr{gateway}, Use: TunnelAny}}},
			{ID: 101, Kind: ConnectionZeroTrust, Tunnels: []Tunnel{{ID: 102, Outside: []netip.Addr{gateway}, Provider: 1301, Use: TunnelAny}}}}}
	table, err := s.Tunnels()
	if err != nil {
		t.Fatal(err)
	}
	for from, want := range map[netip.Addr]uint32{other: 102, netip.MustParseAddr("192.0.2.77"): 101} {
		if got, _, _ := table.Find(from, gateway, 50, 0, 0); got != want {
			t.Errorf("from %s: the tunnel %d, want %d", from, got, want)
		}
	}
	s.Connections[1].Tunnels[0].Provider = 1302 // a list that is gone names nobody, and that is not anybody
	if table, err = s.Tunnels(); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := table.Find(other, gateway, 50, 0, 0); got != 101 {
		t.Errorf("without its list: the tunnel %d", got)
	}
	s.Connections[1].Tunnels[0].Provider = 0
	if _, err := s.Tunnels(); err == nil {
		t.Error("two tunnels take anybody at one address")
	} else if c, ok := errors.AsType[*tunnels.Conflict](err); !ok || c.First != 101 || c.Second != 102 {
		t.Errorf("%v", err)
	}
}
