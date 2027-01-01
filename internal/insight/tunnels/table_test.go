package tunnels

import (
	"net/netip"
	"sync"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/tunnels"
)

// TestOneTableForAllRequests: requests at once share the table of the tunnels, and other settings are another one.
func TestOneTableForAllRequests(t *testing.T) {
	p, now := new(Page), func(other string) *model.Settings {
		return &model.Settings{Connections: []model.Connection{{ID: 1, Tunnels: []model.Tunnel{{ID: 101, Outside: []netip.Addr{netip.MustParseAddr(other)}, Use: model.TunnelAny}}}}}
	}
	first := now("203.0.113.90")
	got := make([]*tunnels.Table, 20)
	var all sync.WaitGroup
	for i := range got {
		all.Go(func() { got[i], _ = p.tableOf(first) })
	}
	all.Wait()
	for _, x := range got {
		if x == nil || x != got[0] {
			t.Fatal("two requests have a table each")
		}
	}
	second, err := p.tableOf(now("203.0.113.91"))
	must(t, err)
	if second == got[0] || second.Mark() == got[0].Mark() {
		t.Error("other settings have the same table")
	}
}
