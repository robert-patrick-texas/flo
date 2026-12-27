package query

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// ask runs a query as the operator, or stops the test.
func ask(t *testing.T, q *Querier, in model.Query) *model.Answer {
	t.Helper()
	a, err := q.Query(t.Context(), operator, in)
	if err != nil {
		t.Fatalf("%+v: %v", in, err)
	}
	return a
}

func lastHours(n int) model.TimeRange {
	return model.TimeRange{From: now.Truncate(time.Hour).Add(-time.Duration(n) * time.Hour), To: now.Truncate(time.Hour)}
}

// both gives in and out of a row.
func both(r model.Row) [2]uint64 { return [2]uint64{number(r.In), number(r.Out)} }

// passing adds up what arrives on an interface and what leaves by it.
func passing(flows []model.Flow, in model.TimeRange, on func(router, index uint32) bool) (sum [2]uint64) {
	for i := range flows {
		f := &flows[i]
		from, to := f.Span()
		n := talk{bytes: f.Bytes, from: from, to: to}.within(in.From.UnixMilli(), in.To.UnixMilli()).Bytes
		if on(f.Router, f.InIf) {
			sum[0] += n
		}
		if on(f.Router, f.OutIf) {
			sum[1] += n
		}
	}
	return sum
}

// TestInterfaces holds the view of the interfaces against the records that the routers sent.
func TestInterfaces(t *testing.T) {
	p, s := database(t), settings()
	list := talks(s, 700, 5*time.Hour, 4)
	flows := counted(list)
	double := slices.Clone(flows) // the routers meter what leaves them, too: such a record is stored, and in no total
	for i := range double {
		double[i].Mark = model.Extra
	}
	store(t, p, slices.Concat(flows, double))
	healthy(t, p, now.Add(-7*time.Hour).Truncate(time.Hour), now, nil)
	q := querier(p, s)
	when := lastHours(6)
	for name, c := range map[string]struct {
		terms []model.Term
		on    func(router, index uint32) bool
		reads apitypes.InfoResolution
	}{
		"an interface":                          {[]model.Term{is("interface", "3012")}, func(r, i uint32) bool { return r == r01 && i == 2 }, "minute"},
		"a router stands for its WAN":           {[]model.Term{is("router", "301")}, func(r, i uint32) bool { return r == r01 && i == 1 }, "minute"},
		"an inside router for its firewall":     {[]model.Term{is("router", "312")}, func(r, i uint32) bool { return r == inside && i == 2 }, "minute"},
		"an Internet router for both its ports": {[]model.Term{is("router", "313")}, func(r, i uint32) bool { return r == edge }, "minute"},
		"two routers of one site add up":        {[]model.Term{is("router", "311", "312")}, func(r, i uint32) bool { return r == hub && i == 1 || r == inside && i == 2 }, "minute"},
		"a circuit":                             {[]model.Term{is("circuit", "802")}, func(r, i uint32) bool { return r == r02 && i == 1 }, "minute"},
		"a carrier":                             {[]model.Term{is("carrier", "Other Carrier")}, func(r, i uint32) bool { return r == r02 && i == 1 }, "minute"},
		"a router and a role":                   {[]model.Term{is("router", "311"), is("role", "router")}, func(r, i uint32) bool { return r == hub && i == 3 }, "minute"},
		"with a port, from the records":         {[]model.Term{is("router", "301"), is("port", "443", "445", "53")}, func(r, i uint32) bool { return r == r01 && i == 1 }, "records"},
	} {
		t.Run(name, func(t *testing.T) {
			a := ask(t, q, model.Query{View: "interface", Kind: "total", Selection: c.terms, Time: when})
			if want := passing(flows, when, c.on); both(a.Total) != want || want[0] == 0 {
				t.Errorf("in and out are %v, want %v", both(a.Total), want)
			}
			if a.Info.Resolution != c.reads || a.Info.Coverage.Status != "complete" {
				t.Errorf("%s, %+v", a.Info.Resolution, a.Info.Coverage)
			}
		})
	}
	t.Run("routers in a row", func(t *testing.T) { inARow(t, q, list, flows) })
	t.Run("the data center on the way", func(t *testing.T) { byCenter(t, q, flows) })
	t.Run("seen outside the firewall", func(t *testing.T) { fromOutside(t, q, list) })
}

// inARow asks for routers of several sites: together, each direction counts once. By interface, each row stands for itself.
func inARow(t *testing.T, q *Querier, list []talk, flows []model.Flow) {
	when := lastHours(6)
	t.Run("routers in a row count each direction once", func(t *testing.T) {
		// Everything between S01 and DC1 passes both routers. The hub also carries the other sites.
		a := ask(t, q, model.Query{View: "interface", Kind: "total", Selection: []model.Term{is("router", "301", "311")}, Time: when})
		all := passing(flows, when, func(r, i uint32) bool { return r == r01 && i == 1 || r == hub && i == 1 })
		twice := uint64(0)
		for _, x := range list {
			fromS01, toS01 := x.src.Site == s01, x.dst.Site == s01
			if fromS01 != toS01 && (x.src.Site == dc1 || x.dst.Site == dc1 || outsideEnd(x.src) || outsideEnd(x.dst)) {
				twice += x.within(when.From.UnixMilli(), when.To.UnixMilli()).Bytes
			}
		}
		if got := both(a.Total); got[0]+got[1] != all[0]+all[1]-twice || twice == 0 {
			t.Errorf("%d, want %d without %d", got[0]+got[1], all[0]+all[1], twice)
		}
	})
	t.Run("by interface each row stands for itself", func(t *testing.T) {
		a := ask(t, q, model.Query{View: "interface", Kind: "ranking", GroupBy: []string{"interface"}, Selection: []model.Term{is("role", "wan")}, Time: when})
		if len(a.Rows) != 4 || !strings.Contains(strings.Join(a.Info.Coverage.Notes, " "), "row of each") {
			t.Errorf("%d rows, notes %q", len(a.Rows), a.Info.Coverage.Notes)
		}
		for _, r := range a.Rows {
			id := map[string]uint32{"3011": r01, "3021": r02, "3051": r05, "3111": hub}[r.Key[0].Id]
			if want := passing(flows, when, func(x, i uint32) bool { return x == id && i == 1 }); both(r) != want {
				t.Errorf("%s: %v, want %v", r.Key[0].Name, both(r), want)
			}
		}
	})
}

// byCenter asks which data center the traffic of a site crossed.
func byCenter(t *testing.T, q *Querier, flows []model.Flow) {
	when := lastHours(6)
	a := ask(t, q, model.Query{View: "interface", Kind: "cross", GroupBy: []string{"near.site", "data_center"}, Time: when})
	want := map[string][2]uint64{}
	for i := range flows {
		f := &flows[i]
		from, to := f.Span()
		n := talk{bytes: f.Bytes, from: from, to: to}.within(when.From.UnixMilli(), when.To.UnixMilli()).Bytes
		if f.Router == hub && f.InIf == 1 {
			v := want[itoa(f.SrcFacts.Site)]
			want[itoa(f.SrcFacts.Site)] = [2]uint64{v[0], v[1] + n}
		}
		if f.Router == hub && f.OutIf == 1 {
			v := want[itoa(f.DstFacts.Site)]
			want[itoa(f.DstFacts.Site)] = [2]uint64{v[0] + n, v[1]}
		}
	}
	for _, r := range a.Rows {
		if r.Key[1].Name != "DC1" || both(r) != want[r.Key[0].Id] {
			t.Errorf("%s by %s: %v, want %v", r.Key[0].Name, r.Key[1].Name, both(r), want[r.Key[0].Id])
		}
	}
	if len(a.Rows) != 3 {
		t.Errorf("%d rows", len(a.Rows))
	}
}

// fromOutside asks for what the Internet edge router saw, from the summary and from the records.
func fromOutside(t *testing.T, q *Querier, list []talk) {
	when := lastHours(6)
	want := [2]uint64{}
	for _, x := range list {
		if n := x.within(when.From.UnixMilli(), when.To.UnixMilli()).Bytes; outsideEnd(x.dst) {
			want[1] += n
		} else if outsideEnd(x.src) {
			want[0] += n
		}
	}
	for _, terms := range [][]model.Term{nil, {is("site", "201")}, {is("port", "443", "445", "53")}} {
		a := ask(t, q, model.Query{View: "outside", Kind: "ranking", GroupBy: []string{"near.site"}, Selection: terms, Time: when})
		if both(a.Total) != want || len(a.Rows) != 1 || a.Rows[0].Key[0].Name != "DC1" {
			t.Errorf("%v: %v, want %v, %d rows", terms, both(a.Total), want, len(a.Rows))
		}
	}
}

// TestAnIndexThatMoves gives index 1 of a router to another interface in the middle of an hour. Each interface keeps its
// own traffic, also over days, where the hours have the index only.
func TestAnIndexThatMoves(t *testing.T) {
	p, s := database(t), settings()
	moved := time.Date(2026, 12, 26, 11, 20, 30, 0, time.UTC)
	for i := range s.Interfaces {
		if x := &s.Interfaces[i]; x.Router == r01 { // 1 and 2 change places
			first := x.Indexes[0]
			first.To = &moved
			x.Indexes = []model.IndexPeriod{first, {Index: 3 - first.Index, From: moved}}
		}
	}
	list := talks(s, 500, 5*time.Hour, 5)
	flows := counted(list)
	sentAfter := func(f *model.Flow) bool { return f.Router == r01 && f.Exported >= moved.UnixMilli() }
	for i := range flows {
		if f := &flows[i]; sentAfter(f) {
			f.Start = max(f.Start, moved.UnixMilli()) // a router that starts again begins its flows again
			f.InIf, f.OutIf = 3-f.InIf, 3-f.OutIf
		}
	}
	store(t, p, flows)
	healthy(t, p, now.Add(-7*time.Hour).Truncate(time.Hour), now, nil)
	q := querier(p, s)
	for _, when := range []model.TimeRange{lastHours(6), {From: now.AddDate(0, 0, -4), To: now.Truncate(time.Hour)}} {
		var want [2]uint64
		for i := range flows {
			f := &flows[i]
			wan := uint32(1)
			if sentAfter(f) {
				wan = 2
			}
			n := talk{bytes: f.Bytes, from: f.Start, to: f.End}.within(when.From.UnixMilli(), when.To.UnixMilli()).Bytes
			if f.Router == r01 && f.InIf == wan {
				want[0] += n
			}
			if f.Router == r01 && f.OutIf == wan {
				want[1] += n
			}
		}
		if a := ask(t, q, model.Query{View: "interface", Kind: "total", Selection: []model.Term{is("interface", "3011")}, Time: when}); both(a.Total) != want {
			t.Errorf("from %s: %v, want %v", a.Info.Resolution, both(a.Total), want)
		}
	}
}

// TestARouterWithoutRoles stands for all of its interfaces, with a note: in is all that arrived.
func TestARouterWithoutRoles(t *testing.T) {
	p, s := database(t), settings()
	for i := range s.Interfaces {
		if s.Interfaces[i].Router == r01 {
			s.Interfaces[i].Role = model.RoleNotSet
		}
	}
	s.Interfaces = slices.DeleteFunc(s.Interfaces, func(x model.Interface) bool { return x.ID == 3012 }) // nobody knows index 2
	flows := counted(talks(s, 300, 3*time.Hour, 8))
	store(t, p, flows)
	healthy(t, p, at(8, 0), at(15, 0), nil)
	when := lastHours(6)
	want := passing(flows, when, func(r, _ uint32) bool { return r == r01 })
	for _, terms := range [][]model.Term{{is("router", "301")}, {is("router", "301"), is("protocol", "6", "17")}} {
		a := ask(t, querier(p, s), model.Query{View: "interface", Kind: "total", Selection: terms, Time: when})
		if both(a.Total) != want || want[0] == 0 || !strings.Contains(strings.Join(a.Info.Coverage.Notes, " "), "No interface of s01-wan-r01 has the role") {
			t.Errorf("%v from %s, want %v, notes %q", both(a.Total), a.Info.Resolution, want, a.Info.Coverage.Notes)
		}
	}
}

// TestTwoRoutersOnOneNetwork: flo cannot tell whether two routers count one packet when it does not know their addresses.
func TestTwoRoutersOnOneNetwork(t *testing.T) {
	s := settings()
	x := line(3142, 314, "Te0/0/1", model.RoleHosts)
	s.Routers = append(s.Routers, model.Router{ID: 314, Name: "s01-wan-r02", Site: s01})
	for _, known := range []bool{true, false} {
		if !known {
			x.Addresses = nil
		}
		both := *s
		both.Interfaces = append(slices.Clone(s.Interfaces), x)
		qu := &question{ix: newIndex(&both)}
		if notes := qu.doubles(covRows{sites: [3]ends{model.Out: {near: []uint32{s01}}}}); len(notes) != map[bool]int{true: 0, false: 1}[known] {
			t.Errorf("addresses known: %v, notes %q", known, notes)
		}
		if notes := qu.doubles(covRows{sites: [3]ends{model.Out: {near: []uint32{s02}}}}); len(notes) != 0 {
			t.Errorf("S02 has one router, and the note %q", notes)
		}
	}
}
