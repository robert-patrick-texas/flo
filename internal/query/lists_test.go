package query

import (
	"bytes"
	"encoding/csv"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// sortedBy gives what a list is sorted by, so that it never goes down.
var sortedBy = map[apitypes.FlowQueryOrder]func(apitypes.FlowRecord) int64{
	"newest":  func(r apitypes.FlowRecord) int64 { return -r.Start.UnixMilli() },
	"oldest":  func(r apitypes.FlowRecord) int64 { return r.Start.UnixMilli() },
	"largest": func(r apitypes.FlowRecord) int64 { return -r.Bytes },
	"longest": func(r apitypes.FlowRecord) int64 { return -r.End.Sub(r.Start).Milliseconds() },
}

// TestFlowPages reads all records page by page, in each order. Every one is there once, also records that are alike.
func TestFlowPages(t *testing.T) {
	p, s := database(t), settings()
	list := talks(s, 150, 4*time.Hour, 31)
	flows := counted(list)
	for range 50 { // alike in everything, and more than fit on a page
		flows = append(flows, flows[0])
	}
	store(t, p, flows)
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	when := model.TimeRange{From: at(9, 0), To: now}
	in := func(f *model.Flow) bool {
		return f.Start < when.To.UnixMilli() && (f.End > when.From.UnixMilli() || f.Start >= when.From.UnixMilli())
	}
	for _, view := range []apitypes.FlowQueryView{"all", "counted"} {
		want := 0
		for i := range flows {
			if in(&flows[i]) && (view == "all" || flows[i].Mark == model.Counted) {
				want++
			}
		}
		for order, value := range sortedBy {
			t.Run(string(view)+" "+string(order), func(t *testing.T) {
				got, last, cursor := 0, int64(-1<<62), ""
				for page := 0; page == 0 || cursor != ""; page++ {
					a, err := q.Flows(t.Context(), operator, model.FlowQuery{View: view, Order: order, Limit: 37, Cursor: cursor, Time: when})
					if err != nil {
						t.Fatal(err)
					}
					for _, r := range a.Items {
						v := value(r)
						if v < last {
							t.Fatalf("%d after %d", v, last)
						}
						last = v
						if r.WhyMark == "" || r.Router.Name == "" || r.Src.Site.Name == "" {
							t.Fatalf("%+v lacks a name", r)
						}
					}
					got += len(a.Items)
					if cursor = a.Next; page > 100 {
						t.Fatal("the pages do not end")
					}
				}
				if got != want {
					t.Errorf("%d records of %d", got, want)
				}
			})
		}
	}
	big, err := q.Flows(t.Context(), operator, model.FlowQuery{View: "counted", Limit: 1000, Time: when, Search: ">1GB"})
	if err != nil || len(big.Items) == 0 || slices.ContainsFunc(big.Items, func(r apitypes.FlowRecord) bool { return r.Bytes <= 1e9 }) {
		t.Errorf("over 1 GB: %d records, %v", len(big.Items), err)
	}
	if _, err := q.Flows(t.Context(), operator, model.FlowQuery{View: "counted", Cursor: "1.2'; DROP", Time: when}); problem(err).Code != "invalid" {
		t.Errorf("a wrong cursor gives %v", err)
	}
}

func problem(err error) apitypes.Problem {
	p, _ := err.(apitypes.Problem)
	return p
}

type sums struct{ up, down uint64 }

// upAndDown works out what each conversation holds in both directions, from its client.
func upAndDown(list []talk, when model.TimeRange) map[string]*sums {
	want := map[string]*sums{}
	name := func(a, b host, p, q uint16) string { return fmt.Sprintf("%v %d %v %d ", a.addr, p, b.addr, q) }
	for _, x := range list {
		client := x
		if x.started == model.ByDestination {
			client.src, client.dst, client.sport, client.dport = x.dst, x.src, x.dport, x.sport
		}
		k := name(client.src, client.dst, client.sport, client.dport) + fmt.Sprint(x.proto)
		if want[k] == nil {
			want[k] = &sums{}
		}
		if n := x.within(when.From.UnixMilli(), when.To.UnixMilli()).Bytes; x.started == model.BySource {
			want[k].up += n
		} else {
			want[k].down += n
		}
	}
	return want
}

// TestTheNewestMinute lists what came in the last seconds. How complete that is, nobody knows yet: that is not "no data".
func TestTheNewestMinute(t *testing.T) {
	p, s := database(t), settings()
	fresh := talks(s, 20, time.Minute, 64)
	for i := range fresh {
		fresh[i].from, fresh[i].to = now.Add(-30*time.Second).UnixMilli(), now.Add(-20*time.Second).UnixMilli()
	}
	store(t, p, counted(fresh))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	for last, want := range map[string]apitypes.CoverageStatus{"1m": "incomplete", "2m": "incomplete", "5m": "complete"} {
		f, err := q.Flows(t.Context(), operator, model.FlowQuery{View: "counted", Time: model.TimeRange{Last: last}, Limit: 5})
		if err != nil {
			t.Fatal(err)
		}
		c, err := q.Conversations(t.Context(), operator, model.ConversationQuery{View: "counted", Time: model.TimeRange{Last: last}, Limit: 5})
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range []apitypes.Coverage{f.Info.Coverage, c.Info.Coverage} {
			if len(f.Items) == 0 || len(c.Items) == 0 || x.Status != want || (x.Share == nil) != (want == "incomplete") || (len(x.Notes) > 0) != (want == "incomplete") {
				t.Errorf("last %s: %d flows, %d conversations, %+v", last, len(f.Items), len(c.Items), x)
			}
		}
	}
}

// TestConversations joins both directions, and finds the direction that the question did not see.
func TestConversations(t *testing.T) {
	p, s := database(t), settings()
	list := talks(s, 200, 3*time.Hour, 32)
	alone := talk{src: hostOf(s, ip("198.18.1.10")), dst: hostOf(s, ip("198.18.200.5")), sport: 40000, dport: 22, proto: 6, app: web, bytes: 1 << 46, packets: 5, from: at(13, 0).UnixMilli(), to: at(13, 1).UnixMilli(), started: model.BySource}
	store(t, p, counted(append(slices.Clone(list), alone)))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	in := model.ConversationQuery{Limit: 500, Time: model.TimeRange{From: at(10, 0), To: now}}
	page, err := q.Conversations(t.Context(), operator, in)
	if err != nil {
		t.Fatal(err)
	}
	want := upAndDown(append(slices.Clone(list), alone), in.Time)
	for i, c := range page.Items {
		// Every conversation begins at a client: near for a field site, and where both ends rank the same.
		k := fmt.Sprintf("%s %d %s %d %d", c.Near.Address, c.Near.Port, c.Far.Address, c.Far.Port, c.Protocol)
		w := want[k]
		if w == nil {
			t.Fatalf("%s is no conversation", k)
		}
		if c.BytesOut == nil || uint64(*c.BytesOut) != w.up || c.Initiator != "near" {
			t.Errorf("%s: out %v, want %d, started %s", k, c.BytesOut, w.up, c.Initiator)
		}
		if c.BytesIn == nil != (w.down == 0) || c.BytesIn != nil && uint64(*c.BytesIn) != w.down {
			t.Errorf("%s: in %v, want %d", k, c.BytesIn, w.down)
		}
		if len(c.SeenBy) == 0 || c.SeenBy[0].Mark != "counted" {
			t.Errorf("%s was seen by %+v", k, c.SeenBy)
		}
		if i == 0 && (c.BytesIn != nil || *c.BytesOut != 1<<46) {
			t.Errorf("the largest is %+v", c)
		}
	}
	if page.OneWay != 1 || len(page.Items) < 100 {
		t.Errorf("%d show one way, %d in all", page.OneWay, len(page.Items))
	}
	in.OneWay = true
	if one, err := q.Conversations(t.Context(), operator, in); err != nil || len(one.Items) != 1 {
		t.Errorf("one way: %d, %v", len(one.Items), err)
	}
	in.OneWay, in.Limit = false, 60
	for seen, pages := 0, 0; ; pages++ {
		part, err := q.Conversations(t.Context(), operator, in)
		if err != nil {
			t.Fatal(err)
		}
		seen += len(part.Items)
		if in.Cursor = part.Next; in.Cursor == "" {
			if seen != len(page.Items) || pages < 2 {
				t.Errorf("%d in pages, %d at once", seen, len(page.Items))
			}
			break
		}
	}
}

// TestTwoHops asks for a conversation as the hub and the inside router saw it: both of one site, and the bytes count once.
func TestTwoHops(t *testing.T) {
	p, s := database(t), settings()
	x := talk{src: hostOf(s, ip("198.18.1.10")), dst: hostOf(s, ip("203.0.113.200")), sport: 40000, dport: 443, proto: 6, app: web, bytes: 5000, packets: 5, from: at(13, 0).UnixMilli(), to: at(13, 1).UnixMilli(), started: model.BySource}
	store(t, p, counted([]talk{x}))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	page, err := querier(p, s).Conversations(t.Context(), operator, model.ConversationQuery{View: "interface", Selection: []model.Term{is("router", "311", "312")}, Time: model.TimeRange{From: at(12, 0), To: at(14, 0)}})
	if err != nil || len(page.Items) != 1 || *page.Items[0].BytesOut != 5000 || len(page.Items[0].SeenBy) != 3 {
		t.Fatalf("%+v %v", page, err)
	}
}

// TestSizes tests a whole conversation of many records by its size and its length.
func TestSizes(t *testing.T) {
	p, s := database(t), settings()
	var list []talk
	for m := range 10 { // 10 records of 200 MB each
		list = append(list, talk{src: hostOf(s, ip("198.18.1.10")), dst: hostOf(s, ip("198.18.200.5")), sport: 40000, dport: 443, proto: 6, app: web, bytes: 200e6, packets: 5, from: at(13, m).UnixMilli(), to: at(13, m+1).UnixMilli(), started: model.BySource})
	}
	store(t, p, counted(list))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	when := model.TimeRange{From: at(12, 0), To: at(14, 0)}
	for text, want := range map[string]int{">1GB": 1, ">2GB": 0, "<1GB": 0, ">9m": 1, "<9m": 0, ">1GB <1h": 1} {
		page, err := q.Conversations(t.Context(), operator, model.ConversationQuery{Search: text, Time: when})
		if err != nil || len(page.Items) != want {
			t.Errorf("%s: %d conversations, want %d, %v", text, len(page.Items), want, err)
		}
		a, err := q.Query(t.Context(), operator, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"conversation"}, Search: text, Time: when})
		if err != nil || len(a.Rows) != want {
			t.Errorf("%s: %d rows, want %d, %v", text, len(a.Rows), want, err)
		}
	}
	if _, err := q.Query(t.Context(), operator, model.Query{View: "counted", Kind: "total", Search: ">1GB", Time: when}); problem(err).Status != 422 {
		t.Errorf("a total by size gives %v", err)
	}
}

// TestExports writes the three kinds in both formats, and stops at a limit with a word about it.
func TestExports(t *testing.T) {
	p, s := database(t), settings()
	s.Routers[0].Name = "=cmd()" // a name from outside flo must not run in a spreadsheet
	store(t, p, counted(talks(s, 200, 3*time.Hour, 33)))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	when := model.TimeRange{From: at(10, 0), To: at(15, 0)}
	requests := map[string]apitypes.ExportRequest{
		"query":         {Query: model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near.host", "app"}, Time: when}},
		"series":        {Query: model.Query{View: "counted", Kind: "series", Step: 3600, Time: when}},
		"flows":         {Flows: model.FlowQuery{View: "all", Time: when}},
		"conversations": {Conversations: model.ConversationQuery{Time: when}},
	}
	for name, in := range requests {
		for _, most := range []int64{1e6, 4} {
			q := querier(p, s, func(o *Options) {
				l := o.Limits()
				l.ExportRows = most
				o.Limits = func() Limits { return l }
			})
			t.Run(fmt.Sprint(name, " ", most), func(t *testing.T) {
				var file bytes.Buffer
				in.Format = "csv"
				rows, _, err := q.Export(t.Context(), operator, in, &file)
				if err != nil {
					t.Fatal(err)
				}
				r := csv.NewReader(bytes.NewReader(file.Bytes()))
				r.FieldsPerRecord = -1
				lines, err := r.ReadAll()
				told := strings.Contains(file.String(), "The export stopped at its limit")
				lines = slices.DeleteFunc(lines, func(l []string) bool { return strings.HasPrefix(l[0], "In no row of this file: ") })
				if err != nil || rows == 0 || rows > most || told != (most == 4) || len(lines) != int(rows)+1+map[bool]int{true: 1}[told] {
					t.Errorf("%d rows, %d lines, told %v, %v", rows, len(lines), told, err)
				}
				if name == "flows" && strings.Contains(file.String(), ",=cmd") {
					t.Error("a cell begins with =")
				}
				file.Reset()
				in.Format = "json"
				again, _, err := q.Export(t.Context(), operator, in, &file)
				var got struct {
					Rows     []map[string]any `json:"rows"`
					Stopped  string           `json:"stopped"`
					Units    string           `json:"units"`
					Question map[string]any   `json:"question"`
				}
				if err := json.Unmarshal(file.Bytes(), &got); err != nil {
					t.Fatal(err)
				}
				if err != nil || again != rows || len(got.Rows) != int(rows) || (got.Stopped != "") != (most == 4) || got.Units == "" || got.Question == nil {
					t.Errorf("%d rows of %d, stopped %q, %v", len(got.Rows), rows, got.Stopped, err)
				}
			})
		}
	}
	if _, _, err := querier(p, s).Export(t.Context(), operator, apitypes.ExportRequest{Format: "csv"}, new(bytes.Buffer)); problem(err).Code != "invalid" {
		t.Errorf("an export of nothing gives %v", err)
	}
}
