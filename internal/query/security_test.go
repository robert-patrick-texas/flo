package query

import (
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// conversed is one conversation: what the source sent, and what came back. 0: nothing did.
func conversed(s *model.Settings, src, dst string, port uint16, from time.Time, sent, back uint64) []talk {
	a := between(s, src, dst, from, sent)
	a.dport = port
	if back == 0 {
		return []talk{a}
	}
	b := a
	b.src, b.dst, b.sport, b.dport, b.bytes, b.started = a.dst, a.src, a.dport, a.sport, back, model.ByDestination
	return []talk{a, b}
}

func focusOn(hours int, terms ...model.Term) apitypes.Focus {
	return apitypes.Focus{Selection: terms, Time: lastHours(hours)}
}

func scan(s *model.Settings, src string, n int, at time.Time) (out []talk) {
	for i := range n {
		out = append(out, conversed(s, src, netip.AddrFrom4([4]byte{198, 18, 200, byte(i + 1)}).String(), 445, at, 40, 0)...)
	}
	return out
}

// TestFanOut: s01-ws-010 contacts 60 servers at 13:00, and usually 2. Half an hour later another host sends much more than usual.
func TestFanOut(t *testing.T) {
	p, s := database(t), settings()
	flows := scan(s, "198.18.1.10", 60, at(13, 0))
	flows = append(flows, conversed(s, "198.18.1.10", "198.18.200.7", 445, at(13, 10), 40, 40)...)
	ping := conversed(s, "198.18.1.10", "198.18.200.8", 2048, at(13, 5), 40, 0) // its type and code stand in the place of a port
	ping[0].sport, ping[0].proto = 0, 1
	flows = append(flows, ping...)
	flows = append(flows, conversed(s, "198.18.2.10", "198.18.200.5", 443, at(13, 30), 9_000_000, 100)...)
	flows = append(flows, conversed(s, "198.18.5.10", "198.18.200.5", 443, at(13, 30), 10_000_000, 100)...)
	for day := 1; day <= 4; day++ {
		then := at(13, 0).AddDate(0, 0, -day)
		flows = append(flows, scan(s, "198.18.1.10", 2, then)...)
		flows = append(flows, conversed(s, "198.18.2.10", "198.18.200.5", 443, then, 1000, 100)...)
		flows = append(flows, conversed(s, "198.18.5.10", "198.18.200.5", 443, then, 9_900_000, 100)...)
	}
	store(t, p, counted(flows))
	healthy(t, p, at(0, 0).AddDate(0, 0, -5), at(15, 0), nil)
	q := querier(p, s)
	got, err := q.FanOut(t.Context(), reader, apitypes.FanOutQuery{Time: lastHours(6)})
	if err != nil {
		t.Fatal(err)
	}
	first := got.Items[0]
	if first.Host.Address != "198.18.1.10" || first.Host.Name != "s01-ws-010.example.com" || first.Hosts != 60 || first.Ports != 1 || !first.At.Equal(at(13, 0)) || first.Usual == nil || *first.Usual != 2 || first.Bytes != 62*40 {
		t.Errorf("the scanner: %+v, usual %v", first, first.Usual)
	}
	if first.Answered == nil || *first.Answered != 1/60.0 {
		t.Errorf("of 60 hosts one answered: %v", first.Answered)
	}
	if n := len(got.Items); n != 3 { // the servers only answer
		t.Errorf("%d hosts: %+v", n, got.Items)
	}
	heavy, err := q.FanOut(t.Context(), reader, apitypes.FanOutQuery{Time: lastHours(6), Order: "bytes"})
	if err != nil || heavy.Items[0].Host.Address != "198.18.2.10" || *heavy.Items[0].UsualBytes != 1000 || heavy.Items[1].Host.Address != "198.18.5.10" {
		t.Errorf("by bytes: %+v %v", heavy, err)
	}
	one, err := q.FanOut(t.Context(), reader, apitypes.FanOutQuery{Time: lastHours(6), Selection: []model.Term{is("site", "102")}})
	if err != nil || len(one.Items) != 1 || one.Items[0].Host.Address != "198.18.2.10" {
		t.Errorf("of S02: %+v %v", one, err)
	}
}

// TestFanOutKnowsWhatItLacks: no usual value from two days, or from days that nobody measured, and no share of answers while the
// routers that count them are silent.
func TestFanOutKnowsWhatItLacks(t *testing.T) {
	p, s := database(t), settings()
	flows := scan(s, "198.18.1.10", 5, at(13, 0))
	for day := 1; day <= 4; day++ {
		flows = append(flows, scan(s, "198.18.1.10", 2, at(13, 0).AddDate(0, 0, -day))...)
	}
	store(t, p, counted(flows))
	healthy(t, p, at(0, 0).AddDate(0, 0, -5), at(15, 0), func(site uint32, d model.Direction, when time.Time) float64 {
		if site == s01 && (d == model.Out && when.Before(at(0, 0).AddDate(0, 0, -2)) || d == model.In && !when.Before(at(13, 0))) {
			return 0
		}
		return 1
	})
	got, err := querier(p, s).FanOut(t.Context(), reader, apitypes.FanOutQuery{Time: lastHours(6)})
	if err != nil || len(got.Items) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if x := got.Items[0]; x.Usual != nil || x.UsualBytes != nil || x.Answered != nil || x.Hosts != 5 {
		t.Errorf("not known: %+v", x)
	}
	if got.Info.Coverage.Status != "incomplete" {
		t.Errorf("the coverage is %s", got.Info.Coverage.Status)
	}
}

// TestNewDestinations: a host is new to a network, and a network of a watched range has no other name for an operator than for a
// reader.
func TestNewDestinations(t *testing.T) {
	q, s := investigated(t)
	flows := slices.Concat(conversed(s, "198.18.1.10", "203.0.113.5", 443, at(8, 0), 100, 100), // Microsoft 365, long known
		conversed(s, "198.18.1.10", "203.0.113.6", 443, at(12, 0), 5000, 100),  // another address of it
		conversed(s, "198.18.1.10", "198.18.200.5", 443, at(12, 0), 700, 100),  // a server
		conversed(s, "198.18.1.10", "198.51.100.77", 443, at(12, 0), 900, 100), // on no list
		conversed(s, "198.18.2.10", "203.0.113.5", 443, at(12, 30), 300, 100))  // a new host
	store(t, q.o.Pool, counted(flows))
	in := apitypes.Focus{Time: model.TimeRange{From: at(11, 0), To: at(15, 0)}}
	for _, v := range []model.Viewer{operator, reader} {
		got, err := q.NewDestinations(t.Context(), v, in)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, x := range got.Items {
			names = append(names, x.Host.Address+" "+x.Network.Kind+" "+x.Network.Name+" "+itoa(int64(x.Bytes)))
			if x.NewHost != (x.Host.Address == "198.18.2.10") {
				t.Errorf("the host %s is new: %v", x.Host.Address, x.NewHost)
			}
		}
		want := []string{"198.18.1.10 range 203.0.113.64/27 5000", "198.18.1.10 as AS64500 900", "198.18.1.10 prefix 203.0.113.0/24 700", "198.18.1.10 range 198.18.200.0/24 700", "198.18.1.10 range 203.0.113.128/27 300", "198.18.2.10 provider Microsoft 365 300"}
		if !sameSet(names, want) {
			t.Errorf("%s: %q", v.Role, names)
		}
		if !got.ComparedFrom.Equal(at(8, 0)) {
			t.Errorf("compared from %s", got.ComparedFrom)
		}
	}
	first, err := q.NewDestinations(t.Context(), reader, in)
	if err != nil || first.Items[0].Far.Scope != "internet" || first.Items[len(first.Items)-2].Far.Address != "198.18.200.5" && first.Items[len(first.Items)-2].Network.Kind != "range" {
		t.Errorf("networks outside the enterprise come first, and new hosts last: %+v %v", first.Items, err)
	}
	early, err := q.NewDestinations(t.Context(), reader, focusOn(12))
	if err != nil || len(early.Items) != 0 || !early.ComparedFrom.Equal(early.Info.From) {
		t.Errorf("with nothing older: %+v %v", early, err)
	}
}

// TestRarePorts: one host uses port 4444 and gets an answer. A scan of closed ports, and a port that six hosts use, are not rare ports.
func TestRarePorts(t *testing.T) {
	p, s := database(t), settings()
	flows := conversed(s, "198.18.1.10", "203.0.113.200", 4444, at(13, 0), 800, 1200)
	flows = append(flows, conversed(s, "198.18.1.11", "203.0.113.200", 4444, at(13, 5), 80, 20)...)
	for i := range 6 {
		flows = append(flows, conversed(s, netip.AddrFrom4([4]byte{198, 18, 2, byte(10 + i)}).String(), "198.18.200.5", 443, at(12, i), 100, 100)...)
	}
	flows = append(flows, conversed(s, "198.18.5.10", "198.18.200.5", 7777, at(12, 0), 40, 0)...)
	records := counted(flows)
	for _, f := range counted(conversed(s, "198.18.5.10", "198.18.200.5", 8888, at(12, 0), 40, 40)) {
		if f.SrcPort == 8888 {
			f.TCPFlags = 20 // a reset
		}
		records = append(records, f)
	}
	store(t, p, records)
	healthy(t, p, at(8, 0), at(15, 0), nil)
	got, err := querier(p, s).RarePorts(t.Context(), reader, focusOn(6))
	if err != nil || len(got.Items) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	x := got.Items[0]
	if x.Port != 4444 || x.ProtocolName != "TCP" || x.Hosts != 2 || x.Bytes != 2100 || x.Client.Address != "198.18.1.10" || x.Server.Address != "203.0.113.200" || x.Server.Port != 4444 || !x.First.Equal(at(13, 0)) || x.Client.Site.Name != "S01" {
		t.Errorf("%+v", x)
	}
}

// TestRarePortsOfASelection: a port that six hosts use is not rare because one of them is selected. A rare one shows in full when only one
// of its two hosts is.
func TestRarePortsOfASelection(t *testing.T) {
	p, s := database(t), settings()
	flows := slices.Concat(conversed(s, "198.18.1.10", "203.0.113.200", 4444, at(13, 0), 800, 1200), conversed(s, "198.18.2.10", "203.0.113.200", 4444, at(12, 5), 80, 20))
	for i := range 6 {
		flows = append(flows, conversed(s, netip.AddrFrom4([4]byte{198, 18, byte(1 + i%2), byte(10 + i)}).String(), "198.18.200.5", 443, at(12, i), 100, 100)...)
	}
	store(t, p, counted(flows))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	for _, terms := range [][]model.Term{{is("host", "198.18.1.10")}, {is("site", "101")}} {
		in := focusOn(6)
		in.Selection = terms
		got, err := q.RarePorts(t.Context(), reader, in)
		if err != nil || len(got.Items) != 1 {
			t.Fatalf("%+v: %+v %v", terms, got, err)
		}
		if x := got.Items[0]; x.Port != 4444 || x.Hosts != 2 || x.Bytes != 2000 || x.Client.Address != "198.18.1.10" || !x.First.Equal(at(13, 0)) {
			t.Errorf("%+v: %+v", terms, x)
		}
	}
}

func sameSet(a, b []string) bool {
	seen := map[string]int{}
	for _, x := range a {
		seen[x]++
	}
	for _, x := range b {
		seen[x]--
	}
	for _, n := range seen {
		if n != 0 {
			return false
		}
	}
	return true
}

// crossing makes the records of contacts with 203.0.113.64/27. drop says which ones never came: the firewall stopped them, or no router
// was there.
func crossing(list []talk, drop func(model.Flow) bool) (out []model.Flow) {
	for _, f := range counted(list) {
		if !drop(f) {
			out = append(out, f)
		}
	}
	return out
}

func ofRouter(id uint32) func(model.Flow) bool {
	return func(f model.Flow) bool { return f.Router == id }
}

func never(model.Flow) bool { return false }

// TestTouches: each contact with a range shows once for each host and address, with the amount of the record that counts. What only the
// router outside saw is one row for each address in the range.
func TestTouches(t *testing.T) {
	p, s := database(t), settings()
	store(t, p, slices.Concat(
		crossing(conversed(s, "198.18.1.10", "203.0.113.70", 443, at(12, 0), 5000, 700), never),
		crossing(conversed(s, "198.18.2.10", "203.0.113.71", 443, at(12, 10), 300, 0), ofRouter(edge)),
		crossing([]talk{between(s, "203.0.113.72", "198.18.1.11", at(12, 20), 60)}, func(f model.Flow) bool { return f.Router != edge }),
		crossing([]talk{between(s, "203.0.113.72", "198.18.1.12", at(12, 30), 40)}, func(f model.Flow) bool { return f.Router != edge }),
		crossing(conversed(s, "198.18.1.10", "203.0.113.130", 443, at(12, 0), 9999, 1), never)))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	got, err := q.Touches(t.Context(), operator, focusOn(6), []netip.Prefix{prefix("203.0.113.64/27")}, nil)
	if err != nil || len(got.List) != 3 {
		t.Fatalf("%+v %v", got, err)
	}
	by := map[string]Touch{}
	for _, x := range got.List {
		by[x.Far.Address] = x
	}
	whole, stopped, scan := by["203.0.113.70"], by["203.0.113.71"], by["203.0.113.72"]
	if whole.Host.Address != "198.18.1.10" || !whole.Inside || !whole.Answered || whole.Out.Bytes != 5000 || whole.Out.Flows != 1 || whole.In.Bytes != 700 || !whole.Out.First.Equal(at(12, 0)) || !whole.Out.Last.Equal(at(12, 1)) || !slices.Equal(whole.Out.Routers, []uint32{inside}) {
		t.Errorf("both sides: %+v", whole)
	}
	if stopped.Host.Address != "198.18.2.10" || !stopped.Inside || stopped.Answered || stopped.Out.Bytes != 300 || stopped.In.Flows != 0 {
		t.Errorf("inside only: %+v", stopped)
	}
	if scan.Inside || scan.In.Bytes != 100 || scan.In.Flows != 2 || scan.Out.Flows != 0 || scan.Host.Address != "198.51.100.1" || !slices.Equal(scan.In.Routers, []uint32{edge}) {
		t.Errorf("outside only: %+v", scan)
	}
	if x := whole.Passage; !x.OutOutside || !x.InInside || x.Senders != 1 {
		t.Errorf("what crossed with .70: %+v", x)
	}
	if x := stopped.Passage; x.OutOutside || x.Senders != 1 {
		t.Errorf("what crossed with .71: %+v", x)
	}
	ofS02, err := q.Touches(t.Context(), operator, focusOn(6, is("site", "102")), []netip.Prefix{prefix("203.0.113.64/27")}, nil)
	if err != nil || len(ofS02.List) != 1 || ofS02.List[0].Host.Site.Name != "S02" {
		t.Errorf("of S02: %+v %v", ofS02, err)
	}
	in := focusOn(6)
	in.Direction = "in"
	if came, err := q.Touches(t.Context(), operator, in, []netip.Prefix{prefix("203.0.113.64/27")}, nil); err != nil || len(came.List) != 2 || !came.List[0].Answered {
		t.Errorf("only what came: %+v %v", came, err)
	}
	if none, err := q.Touches(t.Context(), operator, focusOn(6), nil, nil); err != nil || len(none.List) != 0 {
		t.Errorf("with no range: %+v %v", none, err)
	}
	seen, err := q.LastSeen(t.Context(), operator, []netip.Prefix{prefix("203.0.113.64/27")}, at(8, 0))
	if err != nil || len(seen) != 3 || seen[ip("203.0.113.70")].Records != 2 || seen[ip("203.0.113.72")].Records != 2 || !seen[ip("203.0.113.71")].At.Equal(at(12, 10)) {
		t.Errorf("seen last: %+v %v", seen, err)
	}
}

// TestWhole: a router that was silent, or that lost one record, is cut into the times in which it missed nothing.
func TestWhole(t *testing.T) {
	p, s := database(t), settings()
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	runs, _, err := q.Whole(t.Context(), operator, []uint32{edge, 999}, at(9, 0), at(15, 0))
	if err != nil || len(runs) != 1 || len(runs[edge]) != 1 || !runs[edge][0].From.Equal(at(9, 0)) || !runs[edge][0].To.Equal(at(15, 0)) {
		t.Fatalf("%+v %v", runs, err)
	}
	for _, change := range []string{"reporting = false WHERE time = toDateTime('2026-12-26 10:00:00', 'UTC')", "lost_records = 1 WHERE time = toDateTime('2026-12-26 11:00:00', 'UTC')"} {
		if err := chdb.Exec(t.Context(), p, "ALTER TABLE router_1m UPDATE "+change+" SETTINGS mutations_sync = 2"); err != nil {
			t.Fatal(err)
		}
	}
	runs, _, err = q.Whole(t.Context(), operator, []uint32{edge}, at(9, 0), at(15, 0))
	if err != nil || len(runs[edge]) != 3 || !runs[edge][0].To.Equal(at(10, 0)) || !runs[edge][1].From.Equal(at(10, 1)) || !runs[edge][2].From.Equal(at(11, 1)) {
		t.Errorf("%+v %v", runs, err)
	}
	// A minute without a packet can be the first one of a silence. flod knows that after the third one, and until then it proves nothing.
	if err := chdb.Exec(t.Context(), p, "ALTER TABLE router_1m UPDATE packets = 0, records = 0 WHERE toMinute(time) >= 50 SETTINGS mutations_sync = 2"); err != nil {
		t.Fatal(err)
	}
	load(t, p, "router_state", "router UInt32, domain UInt32, collector UInt16, time UInt32, state String", []string{row(edge, 0, 1, at(15, 0).Unix(), `{"active_ms":1800000,"idle_ms":15000}`)})
	q = querier(p, s, func(o *Options) {
		clock := new(model.TestClock)
		clock.Set(at(14, 57))
		o.Clock = clock
	})
	runs, late, err := q.Whole(t.Context(), operator, []uint32{edge, inside}, at(12, 0), at(15, 0))
	if err != nil || len(runs[edge]) != 1 || !runs[edge][0].To.Equal(at(14, 54)) || late[edge] != 28*time.Minute+30*time.Second || late[inside] != 0 {
		t.Errorf("%+v, late %v, %v", runs, late, err)
	}
	// Another part of the router sends templates alone. Its silence says nothing, and that of a part that had flows does.
	part := func(domain uint32, records int, until time.Time) {
		var rows []string
		for m := at(12, 0); m.Before(at(15, 0)); m = m.Add(time.Minute) {
			if !m.Before(until) {
				records = 0
			}
			rows = append(rows, row(m.Unix(), edge, domain, dc1, 1, true, records, 1))
		}
		load(t, p, "router_1m", "time UInt32, router UInt32, domain UInt32, site UInt32, collector UInt16, reporting Bool, records UInt64, sampling UInt32", rows)
	}
	q = querier(p, s, func(o *Options) {
		clock := new(model.TestClock)
		clock.Set(at(14, 40))
		o.Clock = clock
	})
	for _, x := range []struct {
		domain  uint32
		records int
		want    time.Time
	}{{7, 0, at(14, 50)}, {8, 50, at(14, 37)}} {
		part(x.domain, x.records, at(14, 30))
		runs, _, err := q.Whole(t.Context(), operator, []uint32{edge}, at(14, 0), at(14, 50))
		if err != nil || len(runs[edge]) != 1 || !runs[edge][0].To.Equal(x.want) {
			t.Errorf("with the part %d: %+v, want an end at %s, %v", x.domain, runs, x.want, err)
		}
	}
}
