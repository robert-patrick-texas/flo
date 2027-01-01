package api

import (
	"fmt"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestUnlikeInALargeNetwork: 5,000 routers with 50,000 interfaces, and each router has something to name. First week asks it of all of them at each look. Each
// router goes through its own interfaces alone: with those of all routers it took seconds, and now milliseconds.
func TestUnlikeInALargeNetwork(t *testing.T) {
	const routers, each = 5000, 10
	s := &model.Settings{}
	for r := range uint32(routers) {
		s.Routers = append(s.Routers, model.Router{ID: r})
		for i := range uint32(each) {
			x := model.Interface{ID: r*each + i, Router: r, Name: fmt.Sprintf("Gi%d", i), Role: model.RoleHosts}
			if i == 0 {
				x.Role, x.Measured = model.RoleWAN, model.MeasuredLeaving
			}
			s.Interfaces = append(s.Interfaces, x)
		}
	}
	begin, ports := time.Now(), portsOf(s)
	for _, r := range s.Routers {
		first := r.ID * each
		got := unlike(ports[r.ID], []uint32{first, first + 1}, []uint32{first, first + 1, first + 2}, begin)
		if len(got) != 2 || got[0].kind != "leaving-not-metered" || got[1].kind != "arrival-metered-too" {
			t.Fatalf("router %d: %+v", r.ID, got)
		}
	}
	if took := time.Since(begin); took > time.Second {
		t.Errorf("it took %s", took)
	}
}
