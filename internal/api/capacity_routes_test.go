package api

import (
	"net/http"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
)

// TestCapacity asks the three routes about a circuit whose hour is known: 1,200 bytes left S01 in one minute, and the
// other minutes had none.
func TestCapacity(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	focus := apitypes.Focus{Time: apitypes.TimeRange{Last: "2h"}}
	list := made[apitypes.CircuitUses](w.bench, w.reader, "POST", "/capacity/circuits", focus)
	if len(list.Items) != 1 || list.Items[0].Circuit.Name != "S01 main" || list.Items[0].Site.Name != "S01" || list.Items[0].FromCounters || list.Items[0].Circuit.Router.Name != "S01-r01" {
		t.Fatalf("%+v", list)
	}
	u := list.Items[0]
	q := made[apitypes.Answer](w.bench, w.reader, "POST", "/query", apitypes.Query{View: "interface", Kind: "total", Measure: "bits_per_second", Time: focus.Time, Selection: []apitypes.Term{{Field: "circuit", Values: []string{text(u.Circuit.Id)}}}})
	if q.Total.Out == nil || *q.Total.Out == 0 {
		t.Fatalf("the query layer finds nothing on the circuit: %+v", q.Total)
	}
	is(t, "the mean out", u.Out.Average, *q.Total.Out)
	is(t, "the mean in", u.In.Average, *q.Total.In)
	is(t, "the 95th percentile of 8 quarters is the highest", u.Out.P95, *q.Total.Out*8)
	if u.FullOn != nil || u.Grows != nil || len(u.Assumptions) == 0 || u.Coverage.Status != "complete" {
		t.Errorf("after a day: %+v", u)
	}

	f := made[apitypes.CircuitForecast](w.bench, w.reader, "POST", "/capacity/circuits/"+text(u.Circuit.Id), focus)
	if f.Use.Circuit.Id != u.Circuit.Id || len(f.In) < 8 || len(f.In) > 9 || !f.Start.Equal(f.Info.From.Truncate(15*time.Minute)) || len(f.Beside) != 0 || len(f.Days) != len(f.InDays.Busy) {
		t.Errorf("%+v", f)
	}
	w.wants(w.reader, "POST", "/capacity/circuits/999999", focus, http.StatusNotFound, "not_found")

	usually := made[apitypes.Usual](w.bench, w.reader, "POST", "/capacity/usual", apitypes.UsualQuery{Measure: "bits_per_second", Time: focus.Time})
	if usually.Weeks != 0 || usually.Usual[0] != nil || usually.Value[1] == nil {
		t.Errorf("after a day: %+v", usually)
	}
	// D-26: what a read-only account asks about a threat range is refused, and tells nothing.
	w.wants(w.reader, "POST", "/capacity/usual", apitypes.UsualQuery{Measure: "bits_per_second", Time: focus.Time, Search: "threat"}, http.StatusForbidden, "refused")

	must(t, chdb.Exec(t.Context(), w.flows, "INSERT INTO interface_counter (time, router, interface, seconds, in_bytes, out_bytes, source) SELECT toDateTime("+text(w.end.Unix()-7200)+" + 300 * number, 'UTC'), "+text(w.router["S01"])+", 2, 300, 34875000, NULL, 'snmp' FROM numbers(24)"))
	again := made[apitypes.CircuitUses](w.bench, w.reader, "POST", "/capacity/circuits", focus)
	if again.Items[0].FromCounters { // the counters know one way only
		t.Errorf("%+v", again.Items[0])
	}
	must(t, chdb.Exec(t.Context(), w.flows, "INSERT INTO interface_counter (time, router, interface, seconds, in_bytes, out_bytes, source) SELECT toDateTime("+text(w.end.Unix()-7200)+" + 300 * number, 'UTC'), "+text(w.router["S01"])+", 2, 300, 34875000, 300, 'snmp' FROM numbers(24)"))
	again = made[apitypes.CircuitUses](w.bench, w.reader, "POST", "/capacity/circuits", focus)
	if u = again.Items[0]; !u.FromCounters || *u.In.MinutesOver80 != 120 {
		t.Errorf("over 80%% for 2 hours: %+v", u)
	}
	is(t, "93% of 1 Mbps", u.In.P95, 930_000)
}
