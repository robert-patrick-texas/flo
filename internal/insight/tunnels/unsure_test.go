package tunnels

import (
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestASilentRouterInside: the hub of DC1 did not send, so what its servers sent to the people on the VPN is in no total. That is missing data, and no
// gateway that carries too much.
func TestASilentRouterInside(t *testing.T) {
	w := newWorld(t, nil, flogen.Fault{Kind: "silent", Router: "dc1-hub-r01"})
	_, by := w.compare(t.Context())
	for _, name := range []string{"VPN East", "Cloud access", "Example supplier"} {
		if x := by[name]; x.Fit != "not-measured" || !strings.Contains(x.Text, "dc1-hub-r01") || x.Outside.In != nil || len(x.Tunnels) == 0 || x.Tunnels[0].Last == nil {
			t.Errorf("%s: %s, %s", name, x.Fit, x.Text)
		}
	}
}

// TestATunnelThatNobodySees: no router outside the firewall of DC2 sends. A connection with a tunnel there and one at DC1 lacks nothing: its outside is not known.
func TestATunnelThatNobodySees(t *testing.T) {
	w := newWorld(t, func(s *model.Settings) {
		for i := range s.Interfaces {
			x := &s.Interfaces[i]
			for _, r := range s.Routers {
				if r.ID == x.Router && strings.HasPrefix(r.Name, "dc2-inet") && x.Role == model.RoleOutside {
					x.Role = model.RoleRouter
				}
			}
		}
	})
	_, by := w.compare(t.Context())
	for name, want := range map[string]string{"VPN East": "fits", "VPN West": "not-measured", "Cloud access": "not-measured"} {
		if x := by[name]; string(x.Fit) != want || want == "not-measured" && !strings.Contains(x.Text, "No router outside the firewall at DC2 sends") {
			t.Errorf("%s: %s, %s", name, x.Fit, x.Text)
		}
	}
}

// TestAGatewayThatTranslatesTooMuch: a VPN lacks one of its two gateways, and the other one also translates far more traffic of people inside. The port of the
// gateway tells the two apart, so flo names the part that is missing.
func TestAGatewayThatTranslatesTooMuch(t *testing.T) {
	w := newWorld(t, nil)
	west := w.connection("VPN West")
	west.Tunnels[0].Outside = slices.DeleteFunc(slices.Clone(west.Tunnels[0].Outside), netip.Addr.Is6) // people inside leave by the other one
	w.count()
	gateway := "toIPv6('" + west.Tunnels[0].Outside[0].String() + "')"
	w.run("INSERT INTO flow SELECT * REPLACE (bytes * 1000 AS bytes) FROM flow WHERE mark = 3 AND (src_addr = " + gateway + " AND src_port != 443 OR dst_addr = " + gateway + " AND dst_port != 443)")
	_, by := w.compare(t.Context())
	if x := by["VPN West"]; x.Fit != "less" || !strings.Contains(x.Next, "second gateway address, or another port") {
		t.Errorf("VPN West %s: %s %s", x.Fit, x.Text, x.Next)
	}
}
