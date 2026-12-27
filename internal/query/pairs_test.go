package query

import (
	"errors"
	"fmt"
	"io/fs"
	"syscall"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// ping gives a question and its answer: the type and the code stand in the port of the destination.
func ping(s *model.Settings, protocol uint8, asks, answers uint16) []talk {
	x := between(s, "198.18.1.10", "198.18.2.10", at(12, 0), 5200)
	x.proto, x.sport, x.dport = protocol, 0, asks
	back := x
	back.src, back.dst, back.dport, back.bytes, back.started = x.dst, x.src, answers, 300, model.ByDestination
	return []talk{x, back}
}

// TestAPingIsOneConversation joins the question and the answer, and the routers of both.
func TestAPingIsOneConversation(t *testing.T) {
	p, s := database(t), settings()
	store(t, p, counted(append(ping(s, 1, 2048, 0), ping(s, 58, 32768, 33024)...)))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	page, err := querier(p, s).Conversations(t.Context(), operator, model.ConversationQuery{Time: model.TimeRange{From: at(11, 0), To: at(13, 0)}})
	if err != nil || len(page.Items) != 2 || page.OneWay != 0 {
		t.Fatalf("%d conversations, %d with one direction, %v", len(page.Items), page.OneWay, err)
	}
	for _, c := range page.Items {
		if c.Near.Address != "198.18.1.10" || c.BytesOut == nil || *c.BytesOut != 5200 || c.BytesIn == nil || *c.BytesIn != 300 || c.Near.Port != 0 || c.Far.Port != 0 || len(c.SeenBy) != 4 {
			t.Errorf("%+v", c)
		}
	}
}

// TestAConversationOfEquals: S01 and S02 have the same rank. The left end of the row is near, so both directions show, and the rows
// add up to the total.
func TestAConversationOfEquals(t *testing.T) {
	p, s := database(t), settings()
	x := between(s, "198.18.2.10", "198.18.1.10", at(12, 0), 5200)
	back := x
	back.src, back.dst, back.sport, back.dport, back.bytes, back.started = x.dst, x.src, x.dport, x.sport, 300, model.ByDestination
	store(t, p, counted([]talk{x, back, between(s, "198.18.1.10", "198.18.200.5", at(12, 5), 70)}))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	in := model.Query{View: "counted", Kind: "series", GroupBy: []string{"conversation"}, Step: 3600, Time: model.TimeRange{From: at(12, 0), To: at(13, 0)}}
	a := ask(t, querier(p, s), in)
	first := a.Rows[0]
	if first.Key[0].Id != "198.18.1.10 <-> 198.18.2.10" || number(first.In) != 5200 || number(first.Out) != 300 || number(a.Total.In) != 5200 || number(a.Total.Out) != 370 {
		t.Errorf("%s: in %d, out %d, in all %d and %d", first.Key[0].Id, number(first.In), number(first.Out), number(a.Total.In), number(a.Total.Out))
	}
	if number(a.Total.PointsIn[0]) != 5200 || number(a.Rest.Row.PointsIn[0]) != 0 || number(a.Rest.Row.PointsOut[0]) != 0 {
		t.Errorf("the points: %d in, and %d left", number(a.Total.PointsIn[0]), number(a.Rest.Row.PointsIn[0]))
	}
	in.Kind, in.Step, in.Direction = "ranking", 0, "in"
	if a := ask(t, querier(p, s), in); len(a.Rows) != 1 || number(a.Rows[0].In) != 5200 {
		t.Errorf("by in: %+v", a.Rows)
	}
}

// TestTheKindOfNoSite: the Internet and multicast are known, and only an address in no range is not.
func TestTheKindOfNoSite(t *testing.T) {
	p, s := database(t), settings()
	store(t, p, counted([]talk{between(s, "198.18.1.10", "203.0.113.200", at(12, 0), 5000), between(s, "198.18.1.10", "233.252.0.1", at(12, 0), 300), between(s, "198.18.1.10", "192.168.7.7", at(12, 0), 20)}))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	when := model.TimeRange{From: at(12, 0), To: at(13, 0)}
	q := querier(p, s)
	a := ask(t, q, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"far.site_kind"}, Time: when})
	got := ""
	for _, r := range a.Rows {
		got += fmt.Sprintf("%s=%s %d, ", r.Key[0].Id, r.Key[0].Name, number(r.Out))
	}
	if got != "outside=Outside 5000, none=Multicast or local 300, =Not known 20, " {
		t.Error(got)
	}
	if a := ask(t, q, model.Query{View: "counted", Kind: "total", Selection: []model.Term{is("far.site_kind", "outside", "none")}, Time: when}); number(a.Total.Out) != 5300 {
		t.Errorf("as a term: %d", number(a.Total.Out))
	}
}

// TestTheReasonIsThatOfTheRecord: a rule has many values, and the reason names those that the record has.
func TestTheReasonIsThatOfTheRecord(t *testing.T) {
	ports := func(list ...uint16) (out []model.PortRange) {
		for _, p := range list {
			out = append(out, model.PortRange{From: p, To: p})
		}
		return out
	}
	s := settings()
	s.Categories = append(s.Categories, model.Category{ID: 103, Name: "Voice", Rules: []model.Rule{{Number: 501, DSCP: []uint8{46, 34}}}}, model.Category{ID: 104, Name: "Names", Rules: []model.Rule{{Number: 502, Protocols: []uint8{6, 17}, Ports: ports(53, 88, 123)}}})
	ix := newIndex(s)
	for want, f := range map[string]model.Flow{
		"DSCP 34 in the category Voice":      {Rule: 501, Record: model.Record{DSCP: 34, Protocol: 17, DstPort: 53}},
		"UDP, port 53 in the category Names": {Rule: 502, Record: model.Record{DSCP: 34, Protocol: 17, SrcPort: 40000, DstPort: 53}},
		"TCP, port 88 in the category Names": {Rule: 502, Record: model.Record{Protocol: 6, SrcPort: 88, DstPort: 40000}},
		"No rule matches it.":                {Rule: model.RuleNone},
	} {
		if got := ix.whyCategory(&f); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// TestAFullDiskIsNoDatabase: the error of a file passes for one of the network, because every errno knows a time limit.
func TestAFullDiskIsNoDatabase(t *testing.T) {
	full := fmt.Errorf("a row: %w", &fs.PathError{Op: "write", Path: "/example/export-1.csv", Err: syscall.ENOSPC})
	if got := problemOf(t.Context(), full); !errors.Is(got, syscall.ENOSPC) {
		t.Errorf("%v", got)
	}
	var p apitypes.Problem
	if got := problemOf(t.Context(), syscall.ECONNREFUSED); !errors.As(got, &p) || p.Code != "database_away" {
		t.Errorf("%v", got)
	}
}
