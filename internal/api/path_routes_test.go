package api

import (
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
	w.wants(w.reader, "POST", "/path", apitypes.PathQuery{Near: "site/999999", Far: pc, Time: when}, 422, "unknown_name")
	w.wants(w.reader, "POST", "/path", apitypes.PathQuery{Near: pc, Far: pc, Time: when}, 422, "not_possible")
	w.wants(w.reader, "POST", "/path", map[string]any{"near": "", "far": pc, "time": when}, 400, "invalid")
}
