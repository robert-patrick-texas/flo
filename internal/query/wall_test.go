package query

import (
	"maps"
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
	want := map[uint32]int64{s01: 1, s02: 1, s05: 1, dc1: 2} // dc1-inet-r01 is outside the firewall
	if got := querier(nil, s).RoutersThatCount(); !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
