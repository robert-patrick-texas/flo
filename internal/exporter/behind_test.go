package exporter

import (
	"testing"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// S99 has no router. While flod runs, a person says that it lies behind the firewall of DC1. From then on the router of DC1 measures what
// S99 sends, and the minutes before keep what they had: nothing counted it then. When that router is silent, what S99 sends is missing.
func TestTheCoverageOfASiteBehindAFirewall(t *testing.T) {
	r := newRig(t)
	r.at(30)
	r.normal(hub, s99) // an address that nothing counts
	r.at(70)
	s := network()
	s.Version = 2
	for i := range s.Sites {
		if s.Sites[i].ID == s99 {
			s.Sites[i].Gateways = []uint32{dc1}
		}
	}
	for i := range s.Interfaces {
		if f := &s.Interfaces[i]; f.Router == hub && f.Role == model.RoleWAN {
			f.Role = model.RoleFirewall
		}
	}
	r.group.Use(s)
	r.at(125)
	r.normal(hub, s99)
	r.at(190)
	r.wantShare(s99, model.Out, 0, 0, 0, 0)
	r.wantShare(s99, model.Out, 2, 1, 1, 1)
	r.wantShare(s99, model.In, 2, 1, 1, 1)
	r.wantShare(s01, model.Out, 2, 1, 0, 0)
	r.at(600)
	r.wantShare(s99, model.Out, 7, 1, 0, 0)
	r.wantShare(s99, model.Out, 0, 0, 0, 0)
}
