package query

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func eachDay(s *model.Settings, days int, what func(day time.Time) []talk) (out []talk) {
	for day := range days + 1 {
		out = append(out, what(at(13, 0).AddDate(0, 0, -day))...)
	}
	return out
}

func noted(info model.Info, text string) bool {
	return strings.Contains(strings.Join(info.Coverage.Notes, " "), text)
}

// TestAnswersCountWhateverIsSelected: another router counts the answer, and its ends are the other way round. The selection of a router or
// of a source leaves it out, and still the host is no scanner and its port is in use.
func TestAnswersCountWhateverIsSelected(t *testing.T) {
	p, s := database(t), settings()
	var flows []talk
	for i := range 20 {
		flows = append(flows, conversed(s, "198.18.1.10", "198.18.200."+itoa(int64(i+1)), 445, at(13, 0), 4000, 4000)...)
	}
	flows = append(flows, conversed(s, "198.18.1.10", "203.0.113.200", 4444, at(13, 0), 800, 1200)...)
	records := counted(flows)
	for _, f := range counted(conversed(s, "198.18.1.10", "198.18.200.99", 445, at(13, 0), 40, 40)) {
		if f.SrcPort == 445 {
			f.TCPFlags = 20 // a refusal is no answer
		}
		records = append(records, f)
	}
	store(t, p, records)
	healthy(t, p, at(0, 0).AddDate(0, 0, -5), at(15, 0), nil)
	q := querier(p, s)
	for name, terms := range map[string][]model.Term{"nothing": nil, "site S01": {is("site", "101")}, "its router": {is("router", itoa(r01))}, "source S01": {is("src.site", "101")}, "port 445": {is("service", "tcp/445")}} {
		got, err := q.FanOut(t.Context(), reader, apitypes.FanOutQuery{Time: lastHours(6), Selection: terms})
		if err != nil || len(got.Items) != 1 {
			t.Fatalf("%s: %+v %v", name, got, err)
		}
		hosts, share := int64(22), 21/22.0
		if name == "port 445" {
			hosts, share = 21, 20/21.0
		}
		if x := got.Items[0]; x.Hosts != hosts || x.Answered == nil || *x.Answered != share {
			t.Errorf("%s: %d hosts, and %v of them answered", name, x.Hosts, x.Answered)
		}
		rare, err := q.RarePorts(t.Context(), reader, focusOn(6, terms...))
		if want := map[string]int{"port 445": 1}[name]; err != nil || len(rare.Items) != max(want, 2-2*want) {
			t.Errorf("%s: %d rare ports %v", name, len(rare.Items), err)
		}
	}
	// The three lists have the direction of the chart beside them.
	for direction, want := range map[apitypes.FocusDirection]int{"out": 1, "in": 0} {
		in := focusOn(6)
		in.Direction = direction
		fans, err := q.FanOut(t.Context(), reader, apitypes.FanOutQuery{Time: in.Time, Direction: apitypes.FanOutQueryDirection(direction)})
		rare, err2 := q.RarePorts(t.Context(), reader, in)
		if err != nil || err2 != nil || len(fans.Items) != want || len(rare.Items) != 2*want {
			t.Errorf("direction %s: %d hosts, %d ports, %v %v", direction, len(fans.Items), len(rare.Items), err, err2)
		}
	}
	if _, err := q.RarePorts(t.Context(), reader, focusOn(6, model.Term{Field: "bytes", Op: "over", Values: []string{"5"}})); err == nil {
		t.Error("a selection by size is refused, and not left out in silence")
	}
}

// TestUnusualHours: a host with a large job each night, and 90 MB at an hour in which it never sends. A new host without a usual value is
// not behind 201 hosts that do as always. A period that begins inside an hour has the whole hour.
func TestUnusualHours(t *testing.T) {
	p, s := database(t), settings()
	flows := conversed(s, "198.18.2.200", "203.0.113.200", 443, at(13, 0), 90_000_000, 100)
	flows = append(flows, eachDay(s, 4, func(day time.Time) (out []talk) {
		out = conversed(s, "198.18.2.200", "198.18.200.5", 443, day.Add(-3*time.Hour), 100_000_000, 100)
		out = append(out, scan(s, "198.18.1.250", 40, day.Add(-4*time.Hour+10*time.Minute))...)
		for i := range 201 {
			out = append(out, conversed(s, fmt.Sprintf("198.18.%d.%d", 1+i/110, i%110+1), "198.18.200.5", 443, day, 1000, 0)...)
		}
		return out
	})...)
	flows = append(flows, scan(s, "198.18.1.250", 4, at(9, 40))...)
	flows = append(flows, conversed(s, "198.18.5.10", "203.0.113.200", 443, at(13, 0), 50_000_000_000, 0)...)
	store(t, p, counted(flows))
	healthy(t, p, at(0, 0).AddDate(0, 0, -5), at(15, 0), func(site uint32, _ model.Direction, when time.Time) float64 {
		if site == s05 && when.Before(at(0, 0)) {
			return 0
		}
		return 1
	})
	q := querier(p, s)
	got, err := q.FanOut(t.Context(), reader, apitypes.FanOutQuery{Time: lastHours(6), Order: "bytes"})
	if err != nil || len(got.Items) != mostFans || !noted(got.Info, "more than 200 hosts") {
		t.Fatalf("%d hosts, %q %v", len(got.Items), got.Info.Coverage.Notes, err)
	}
	if x := got.Items[0]; x.Host.Address != "198.18.5.10" || x.UsualBytes != nil {
		t.Errorf("the new host: %+v", x)
	}
	if x := got.Items[1]; x.Host.Address != "198.18.2.200" || !x.At.Equal(at(13, 0)) || x.Bytes != 90_000_000 || x.UsualBytes == nil || *x.UsualBytes != 0 {
		t.Errorf("the unusual hour: %+v", x)
	}
	part, err := q.FanOut(t.Context(), reader, apitypes.FanOutQuery{Time: model.TimeRange{From: at(9, 30), To: at(12, 0)}})
	if err != nil || part.Items[0].Hosts != 40 || *part.Items[0].Usual != 40 || !part.Info.From.Equal(at(9, 0)) {
		t.Errorf("from 09:30: %+v %v", part.Items, err)
	}
}

// TestTouchesOfRoutersThatDoNotCount: a second router outside keeps its records without the mark, and never makes a contact one from inside.
// Five records of a site without a router are five records.
func TestTouchesOfRoutersThatDoNotCount(t *testing.T) {
	p, s := database(t), settings()
	watched := []netip.Prefix{prefix("203.0.113.64/27")}
	var flows []model.Flow
	for i := range 5 {
		flows = append(flows, crossing(conversed(s, "198.18.99.5", "203.0.113.70", 443, at(12, i*2), 300, 0), ofRouter(edge))...)
	}
	flows = append(flows, crossing(conversed(s, "198.18.1.10", "203.0.113.71", 443, at(12, 0), 500, 0), never)...)
	scans := crossing([]talk{between(s, "203.0.113.72", "198.18.1.11", at(12, 20), 60)}, func(f model.Flow) bool { return f.Router != edge })
	second := scans[0]
	second.Router, second.Mark, second.Bytes = 314, model.Kept, 60
	flows = append(flows, scans[0], second)
	for i := range flows { // the hub gives more than the router that counts, as with another way to sample
		if flows[i].Router == hub && flows[i].Dst == ip("203.0.113.71") {
			flows[i].Bytes = 700
		}
	}
	s.Routers = append(s.Routers, model.Router{ID: 314, Name: "dc1-inet-r02", Site: dc1})
	s.Interfaces = append(s.Interfaces, line(3141, 314, "Te0/0/0", model.RoleOutside))
	store(t, p, flows)
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	got, err := q.Touches(t.Context(), operator, focusOn(6), watched, watched)
	if err != nil || len(got.List) != 3 {
		t.Fatalf("%+v %v", got, err)
	}
	for _, x := range got.List {
		switch x.Far.Address {
		case "203.0.113.70":
			if x.Out.Flows != 5 || x.Out.Bytes != 1500 {
				t.Errorf("nobody counts it: %+v", x.Out)
			}
		case "203.0.113.71":
			if x.Out.Flows != 1 || x.Out.Bytes != 500 {
				t.Errorf("the amount is that of the router that counts: %+v", x.Out)
			}
		case "203.0.113.72":
			if x.Inside || x.In.Bytes != 60 || x.In.Flows != 1 {
				t.Errorf("two routers outside: %+v", x)
			}
		}
	}
	seen, err := q.LastSeen(t.Context(), operator, watched, at(8, 0))
	if err != nil || seen[ip("203.0.113.70")].Records != 5 || seen[ip("203.0.113.71")].Records != 1 || seen[ip("203.0.113.72")].Records != 1 {
		t.Errorf("records of the week: %+v %v", seen, err)
	}
}

// TestLimitsOfThePageSecurity: each list says that it is cut, and Contacts keeps the threat that got through.
func TestLimitsOfThePageSecurity(t *testing.T) {
	p, s := database(t), settings()
	host := func(i int) string { return fmt.Sprintf("198.18.%d.%d", []int{1, 2, 5}[i/250%3], i%250+1) }
	var talking []talk
	for i := range 600 { // more than the 500 of each other list
		far := netip.AddrFrom4([4]byte{198, 51, byte(101 + i/250), byte(i%250 + 1)}).String()
		talking = append(talking, conversed(s, host(i), far, uint16(20000+i), at(13, 0), 100, 100)...)
	}
	flows := counted(append(talking, conversed(s, host(0), "198.18.200.5", 443, at(8, 0), 1, 1)...))
	for i := range 1100 {
		far := "203.0.113." + itoa(int64(96+i/750))
		flows = append(flows, crossing(conversed(s, host(i%750), far, 443, at(13, 30), 100, 0), ofRouter(edge))...)
	}
	flows = append(flows, crossing(conversed(s, "198.18.1.10", "203.0.113.70", 443, at(12, 0), 5000, 700), never)...)
	flows = append(flows, crossing(conversed(s, "198.18.1.10", "203.0.113.71", 443, at(12, 0), 100, 0), ofRouter(edge))...)
	store(t, p, flows)
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	threats, watched := []netip.Prefix{prefix("203.0.113.64/28")}, []netip.Prefix{prefix("203.0.113.64/28"), prefix("203.0.113.96/28")}
	got, err := q.Touches(t.Context(), operator, focusOn(6), watched, threats)
	if err != nil || len(got.List) != mostTouched || got.List[0].Far.Address != "203.0.113.70" || got.List[1].Far.Address != "203.0.113.71" || !noted(got.Info, "more than 1000 contacts") {
		t.Errorf("%d contacts, %q %v", len(got.List), got.Info.Coverage.Notes, err)
	}
	fans, err := q.FanOut(t.Context(), reader, apitypes.FanOutQuery{Time: lastHours(6)})
	if err != nil || len(fans.Items) != mostFans || !noted(fans.Info, "more than 200 hosts") {
		t.Errorf("%d hosts, %q %v", len(fans.Items), fans.Info.Coverage.Notes, err)
	}
	heavy, err := q.FanOut(t.Context(), reader, apitypes.FanOutQuery{Time: lastHours(6), Order: "bytes"})
	if err != nil || len(heavy.Items) != mostFans || !noted(heavy.Info, "more than 500 hosts") {
		t.Errorf("%d hosts by bytes, %q %v", len(heavy.Items), heavy.Info.Coverage.Notes, err)
	}
	rare, err := q.RarePorts(t.Context(), reader, focusOn(6))
	if err != nil || len(rare.Items) != mostPorts || !noted(rare.Info, "more than 500 rare ports") {
		t.Errorf("%d ports, %q %v", len(rare.Items), rare.Info.Coverage.Notes, err)
	}
	fresh, err := q.NewDestinations(t.Context(), reader, apitypes.Focus{Time: model.TimeRange{From: at(11, 0), To: at(15, 0)}})
	if err != nil || len(fresh.Items) != mostNew || !noted(fresh.Info, "more than 500 new contacts") {
		t.Errorf("%d new contacts, %q %v", len(fresh.Items), fresh.Info.Coverage.Notes, err)
	}
	if err := chdb.Exec(t.Context(), p, "INSERT INTO flow SELECT f.* REPLACE (toIPv6(concat('2001:db8:1::', lower(hex(intDiv(k.n, 65536))), ':', lower(hex(k.n % 65536)))) AS dst_addr) FROM (SELECT * FROM flow LIMIT 1) AS f CROSS JOIN (SELECT number AS n FROM numbers(100001)) AS k"); err != nil {
		t.Fatal(err)
	}
	if seen, err := q.LastSeen(t.Context(), operator, []netip.Prefix{prefix("2001:db8:1::/48")}, at(8, 0)); err != nil || seen != nil {
		t.Errorf("%d addresses, and more than flo reads: %v", len(seen), err)
	}
}

// TestNewDestinationsStepsBack: where the records before are too many for one question, flo compares with fewer days, and says from when.
func TestNewDestinationsStepsBack(t *testing.T) {
	p, s := database(t), settings()
	var flows []talk
	for day := range 9 {
		flows = append(flows, conversed(s, "198.18.1.10", "198.18.200.5", 443, at(9, 0).AddDate(0, 0, -day), 100, 100)...)
	}
	store(t, p, counted(flows))
	if err := chdb.Exec(t.Context(), p, "INSERT INTO flow SELECT f.* FROM flow AS f CROSS JOIN numbers(20000) AS k"); err != nil {
		t.Fatal(err)
	}
	store(t, p, counted(conversed(s, "198.18.1.10", "198.51.100.77", 443, at(13, 0), 900, 100)))
	healthy(t, p, at(0, 0).AddDate(0, 0, -9), at(15, 0), nil)
	in := apitypes.Focus{Time: model.TimeRange{From: at(11, 0), To: at(15, 0)}}
	all, err := querier(p, s).NewDestinations(t.Context(), reader, in)
	if err != nil {
		t.Fatal(err)
	}
	few := querier(p, s)
	limits := few.o.Limits
	few.o.Limits = func() Limits { l := limits(); l.ReadRecords = 200_000; return l }
	got, err := few.NewDestinations(t.Context(), reader, in)
	if err != nil || len(got.Items) != 1 || got.Items[0].Far.Address != "198.51.100.77" || !got.ComparedFrom.After(all.ComparedFrom) {
		t.Errorf("%+v, from %s, and with no limit from %s: %v", got, got.ComparedFrom, all.ComparedFrom, err)
	}
}

// TestPeriodsOfThePageSecurity: the last minutes are whole ones, as on every other page, and of a period to come nothing is known.
func TestPeriodsOfThePageSecurity(t *testing.T) {
	p, s := database(t), settings()
	store(t, p, counted(conversed(s, "198.18.1.10", "198.18.200.5", 443, at(14, 58), 700, 100)))
	healthy(t, p, at(0, 0), at(15, 0), func(site uint32, _ model.Direction, when time.Time) float64 {
		if when.Equal(at(3, 0)) {
			return 0 // before the period: it matters only when something new is in the list
		}
		return 1
	})
	q := querier(p, s)
	asks := map[string]func(model.TimeRange) (model.Info, error){
		"new destinations": func(when model.TimeRange) (model.Info, error) {
			x, err := q.NewDestinations(t.Context(), reader, apitypes.Focus{Time: when, Selection: []model.Term{is("site", itoa(s05))}})
			return x.Info, err
		},
		"rare ports": func(when model.TimeRange) (model.Info, error) {
			x, err := q.RarePorts(t.Context(), reader, apitypes.Focus{Time: when})
			return x.Info, err
		},
		"fan-out": func(when model.TimeRange) (model.Info, error) {
			x, err := q.FanOut(t.Context(), reader, apitypes.FanOutQuery{Time: when})
			return x.Info, err
		},
	}
	for name, ask := range asks {
		info, err := ask(model.TimeRange{Last: "2m"})
		if err != nil || !info.To.Equal(at(15, 0)) || name != "fan-out" && !info.From.Equal(at(14, 58)) || info.Coverage.Status != "complete" || noted(info, "need not be new") {
			t.Errorf("%s of the last 2 minutes: %+v %v", name, info, err)
		}
		info, err = ask(model.TimeRange{From: now.AddDate(3, 0, 0), To: now.AddDate(3, 0, 1)})
		if err != nil || !info.From.Equal(info.To) || info.Coverage.Status != "none" || !noted(info, NotYet) {
			t.Errorf("%s of a period to come: %+v %v", name, info, err)
		}
	}
}
