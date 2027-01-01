package api

import (
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestPathRoutes follows a conversation over the API, as a read-only account. A followed host stands in the log of searches, as one
// that was searched for does.
func TestPathRoutes(t *testing.T) {
	w := newWorld(t)
	const pc, server = "198.18.1.10", "198.18.3.10"
	w.carry(flow{pc, server, "S01 hosts", 443, 6000}, flow{pc, server, "DC1 wan", 443, 6000}, flow{server, pc, "DC1 hosts", 50000, 900}, flow{server, pc, "S02 wan", 50000, 900}, flow{server, pc, "S01 wan", 50000, 900})
	when := model.TimeRange{Last: "2h"}
	a := made[apitypes.PathAnswer](w.bench, w.reader, "POST", "/path", apitypes.PathQuery{Near: pc, Far: "site/" + text(w.site["DC1"]), Time: when})
	if len(a.Out.Hops) != 2 || a.Out.Hops[0].Router.Name != "S01-r01" || a.Out.Hops[0].InInterface.Name != "Gi1" || a.Out.Hops[1].Bytes != 6000 || len(a.In.Hops) != 3 || a.Differ == nil || !*a.Differ {
		t.Errorf("%+v", a)
	}
	if n := w.count("SELECT count(*) FROM search_log WHERE text LIKE '%" + pc + "%'"); n != 1 {
		t.Errorf("%d lines in the log of searches", n)
	}
	d := made[apitypes.PathDifferences](w.bench, w.reader, "POST", "/path/differences", model.Focus{Time: when})
	if len(d.Items) != 1 || d.Items[0].Near.Name != "S01" || len(d.Items[0].Out) != 2 || len(d.Items[0].In) != 3 || d.Items[0].Bytes != 6900 || d.Info.To.After(w.clock.Now().Add(-time.Minute)) {
		t.Errorf("%+v", d)
	}
	for _, path := range []string{"/path", "/path/gateways"} {
		w.wants(w.reader, "POST", path, apitypes.PathQuery{Near: "site/999999", Far: pc, Time: when}, 422, "unknown_name")
		w.wants(w.reader, "POST", path, apitypes.PathQuery{Near: pc, Far: pc, Time: when}, 422, "not_possible")
		w.wants(w.reader, "POST", path, map[string]any{"near": "", "far": pc, "time": when}, 400, "invalid")
	}
}

// TestPathGatewaysRoute asks both questions about a path over the API, as a page does, and pins the second one. What left by DC1 and by S02 is a way for each.
// Nothing came back, so the way in is empty in both answers. Both questions of one person are one line in the log of searches.
func TestPathGatewaysRoute(t *testing.T) {
	w := newWorld(t)
	made[apitypes.Effect](w.bench, w.admin, "POST", "/interfaces/roles", apitypes.RoleChange{Interfaces: []int64{w.ports["DC1 hosts"], w.ports["S02 hosts"]}, Role: "firewall"})
	const pc, other, server = "198.18.1.10", "198.18.1.11", "203.0.113.9"
	w.carry(flow{pc, server, "S01 hosts", 443, 6000}, flow{pc, server, "DC1 wan", 443, 6000}, flow{pc, server, "S01 hosts", 80, 3000}, flow{pc, server, "S02 wan", 80, 3000}, flow{other, server, "S01 hosts", 443, 500}, flow{other, server, "DC1 wan", 443, 500})
	lines := func(host string) int {
		return w.count("SELECT count(*) FROM search_log WHERE text LIKE '%" + host + "%'")
	}
	a := made[apitypes.PathAnswer](w.bench, w.reader, "POST", "/path", apitypes.PathQuery{Near: pc, Far: "site/1", Time: model.TimeRange{Last: "2h"}})
	fixed := model.TimeRange{From: a.Info.From, To: a.Info.To}
	g := made[apitypes.PathGateways](w.bench, w.reader, "POST", "/path/gateways", apitypes.PathQuery{Near: pc, Far: "site/1", Time: fixed})
	if !a.ByGateway || a.Out.Hops[0].Bytes != 9000 || len(g.Out) != 2 || g.Out[0].Gateway.Name != "DC1" || g.Out[0].Bytes != 6000 || g.Out[1].Gateway.Name != "S02" || g.Out[1].Bytes != 3000 || len(g.Out[1].Hops) != 2 || len(a.In.Hops)+len(g.In) != 0 || !g.Info.To.Equal(a.Info.To) || lines(pc) != 1 {
		t.Errorf("%+v\n%+v\n%d lines in the log of searches", a, g, lines(pc))
	}
	r := w.send(w.reader, "POST", "/path/gateways", apitypes.PathQuery{Near: other, Far: "site/1", Time: fixed})
	if body := string(r.body); r.status != 200 || !strings.Contains(body, `"out":[]`) || !strings.Contains(body, `"in":[]`) || lines(other) != 1 {
		t.Errorf("by one gateway alone: %d %s\n%d lines in the log of searches", r.status, body, lines(other))
	}
	x := made[apitypes.Investigation](w.bench, w.operator, "POST", pinPath(w.investigation("Case")), pinOf("getPathGateways", object{"near": pc, "far": "site/1", "time": fixed}))
	if kept := rawOf(x.Pins[0].Answer["out"]); !strings.Contains(kept, `"name":"DC1"`) || !strings.Contains(kept, `"name":"S02"`) {
		t.Errorf("the pin has %s", kept)
	}
}
