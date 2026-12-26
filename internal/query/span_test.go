package query

import (
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestIPv6AndWrongClocks sends IPv6 from a router whose clock is 5 minutes behind, and one record of 3 hours, which
// covers its last hour. The summaries and the records give the same amounts, by address, prefix, range and host.
func TestIPv6AndWrongClocks(t *testing.T) {
	p, s := database(t), settings()
	s.Ranges = append(s.Ranges, model.Range{Number: 1600, Prefix: prefix("2001:db8:1::/48"), Parent: model.RangeInternet, Since: begin.AddDate(-1, 0, 0), Site: s01, Scope: model.ScopeRegisteredRaw, Class: model.ClassInternal, Organization: field})
	x := talk{src: hostOf(s, ip("2001:db8:1:7::25")), dst: hostOf(s, ip("2001:db8:ffff::1")), sport: 40000, dport: 443, proto: 6, app: web, bytes: 6_000_001, packets: 61, from: at(12, 0).UnixMilli() + 30_000, to: at(12, 2).UnixMilli() + 30_000, started: model.BySource}
	long := x
	long.bytes, long.sport, long.from, long.to = 3_600_000, 40001, at(9, 30).UnixMilli(), at(12, 30).UnixMilli()
	flows := counted([]talk{x, long})
	for i := range flows {
		f := &flows[i]
		f.ClockShift = 5 * minute
		f.Start, f.End, f.Exported = f.Start-f.ClockShift, f.End-f.ClockShift, f.Exported-f.ClockShift
	}
	store(t, p, flows)
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	long.from = long.to - hour // what it counts for
	when := model.TimeRange{From: at(12, 1), To: at(12, 20)}
	want := choice{}.truth([]talk{x, long}, when.From.UnixMilli(), when.To.UnixMilli()).Out.Bytes
	for name, terms := range map[string][]model.Term{"nothing": nil, "the host": {is("host", "2001:db8:1:7::25")}, "a prefix": {is("address", "2001:db8:1:7::/64")}, "the range": {is("address", "2001:db8:1::/48")}, "the other end": {is("far.host", "2001:db8:ffff::1")}, "records": {is("port", "443")}} {
		a := ask(t, q, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near.host"}, Selection: terms, Time: when})
		if both(a.Total) != [2]uint64{0, want} || len(a.Rows) != 1 || a.Rows[0].Key[0].Id != "2001:db8:1:7::25" {
			t.Errorf("%s: %v from %s, want %d, rows %+v", name, both(a.Total), a.Info.Resolution, want, a.Rows)
		}
	}
	for _, other := range []model.Term{is("address", "2001:db8:2::/48"), is("host", "2001:db8:1:7::26")} {
		if a := ask(t, q, model.Query{View: "counted", Kind: "total", Selection: []model.Term{other}, Time: when}); number(a.Total.Out) != 0 {
			t.Errorf("%+v has %v", other, both(a.Total))
		}
	}
	page, err := q.Conversations(t.Context(), operator, model.ConversationQuery{Search: "2001:db8:1:7::25 <-> 2001:db8:ffff::1", Time: when})
	if err != nil || len(page.Items) != 2 || page.Items[0].Near.Address != "2001:db8:1:7::25" || page.Items[0].Initiator != apitypes.ConversationInitiatorNear || len(page.Items[0].SeenBy) < 3 {
		t.Errorf("%+v %v", page, err)
	}
}
