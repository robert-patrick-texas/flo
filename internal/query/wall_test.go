package query

import (
	"maps"
	"slices"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestRoutersThatCount: a router without an interface that counts is not among them, and neither is one that is gone.
func TestRoutersThatCount(t *testing.T) {
	s := settings()
	s.Routers = append(s.Routers,
		model.Router{ID: 390, Name: "s01-core-r01", Site: s01},
		model.Router{ID: 391, Name: "s02-wan-r02", Site: s02, Retired: true})
	s.Interfaces = append(s.Interfaces, line(3901, 390, "Te0/0/0", model.RoleRouter), line(3911, 391, "Te0/0/0", model.RoleHosts))
	const dmz, vpn = 210, 211 // behind the firewall of DC1. A router in the DMZ counts nothing of it
	s.Sites = append(s.Sites, model.Site{ID: dmz, Code: "DMZ-EAST", Kind: model.DataCenter, Gateways: []uint32{dc1}}, model.Site{ID: vpn, Code: "VPN-EAST", Kind: model.FieldSite, Gateways: []uint32{dc1}})
	s.Routers = append(s.Routers, model.Router{ID: 392, Name: "dmz-r01", Site: dmz})
	s.Interfaces = append(s.Interfaces, line(3921, 392, "Te0/0/0", model.RoleHosts))
	want := map[uint32][]uint32{s01: {r01}, s02: {r02}, s05: {r05}, dc1: {hub, inside}, dmz: {inside}, vpn: {inside}} // dc1-inet-r01 is outside the firewall
	if got := querier(nil, s).RoutersThatCount(); !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("got %v, want %v", got, want)
	}
}
