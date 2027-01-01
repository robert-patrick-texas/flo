package query

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
)

// TestRefusals: a question that breaks a rule gets a Problem that a person can act on, before the database is asked.
func TestRefusals(t *testing.T) {
	q := offline(func(s *model.Settings) {
		s.Labels[0].Disabled, s.Groups[1].Disabled = true, true
		only := &s.Ranges[2] // the watch list names it, and nothing else does
		only.Site, only.Organization, only.Class, only.WatchOnly = model.SiteUnknown, 0, model.ClassInternal|model.ClassWatched, true
		s.Groups = append(s.Groups, model.Group{ID: 110, Name: "Watched", Slug: "watched-hosts", Includes: model.Members{Classes: model.ClassWatched}})
	})
	when := lastHours(1)
	for name, c := range map[string]struct {
		v    model.Viewer
		in   model.Query
		code string
	}{
		"a disabled label":              {operator, model.Query{View: "counted", Kind: "total", Selection: []model.Term{is("label", "101")}}, "disabled"},
		"a disabled group":              {operator, model.Query{View: "counted", Kind: "total", Selection: []model.Term{is("group", "101")}}, "disabled"},
		"a site that is not there":      {operator, model.Query{View: "counted", Kind: "total", Selection: []model.Term{is("site", "999")}}, "unknown_name"},
		"a word for a number":           {operator, model.Query{View: "counted", Kind: "total", Selection: []model.Term{is("site", "S01")}}, "invalid"},
		"SQL for a number":              {operator, model.Query{View: "counted", Kind: "total", Selection: []model.Term{is("port", "1) OR (1=1")}}, "invalid"},
		"a field that is not there":     {operator, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"color"}}, "invalid"},
		"interfaces of nothing":         {operator, model.Query{View: "interface", Kind: "total"}, "not_possible"},
		"interfaces that do not exist":  {operator, model.Query{View: "interface", Kind: "total", Selection: []model.Term{is("role", "cloud")}}, "not_possible"},
		"a ranking of nothing":          {operator, model.Query{View: "counted", Kind: "ranking"}, "invalid"},
		"too many rows":                 {operator, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"app"}, Limit: 501}, "invalid"},
		"a view that is not there":      {operator, model.Query{View: "all", Kind: "total"}, "invalid"},
		"a typed name that is wrong":    {operator, model.Query{View: "counted", Kind: "total", Search: "site:S77"}, "unknown_name"},
		"a reader asks for the watched": {reader, model.Query{View: "counted", Kind: "total", Selection: []model.Term{is("class", "watched")}}, "refused"},
		"a reader types threat":         {reader, model.Query{View: "counted", Kind: "total", Search: "threat"}, "refused"},
		"a reader names such a range":   {reader, model.Query{View: "counted", Kind: "total", Selection: []model.Term{is("range", "1003")}}, "unknown_name"},
		"a range that is not there":     {reader, model.Query{View: "counted", Kind: "total", Selection: []model.Term{is("range", "1777")}}, "unknown_name"},
		"a total by data center":        {operator, model.Query{View: "interface", Kind: "total", GroupBy: []string{"near.site", "data_center"}}, "not_possible"},
		"a size over 2^63":              {operator, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"conversation"}, Selection: []model.Term{{Field: "bytes", Op: "over", Values: []string{"10000000000000000000"}}}}, "invalid"},
		"a total by size":               {operator, model.Query{View: "counted", Kind: "total", GroupBy: []string{"conversation"}, Search: ">1GB"}, "not_possible"},
		"a series by size":              {operator, model.Query{View: "counted", Kind: "series", GroupBy: []string{"conversation"}, Search: ">1GB"}, "not_possible"},
		"a matrix by size":              {operator, model.Query{View: "counted", Kind: "cross", GroupBy: []string{"conversation"}, Search: ">1GB"}, "not_possible"},
		"a part of a conversation":      {operator, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"conversation", "app"}, Search: ">1GB"}, "not_possible"},
		"a reader names such a group":   {reader, model.Query{View: "counted", Kind: "total", Selection: []model.Term{is("group", "110")}}, "refused"},
	} {
		t.Run(name, func(t *testing.T) {
			c.in.Time = when
			_, err := q.Query(t.Context(), c.v, c.in)
			if p := problem(err); p.Code != c.code || p.Title == "" || p.Next == "" {
				t.Errorf("%v, want %s", err, c.code)
			}
		})
	}
}

// TestAReaderSeesNoWatchedRange: for a read-only account a watched range shows as the range around it, and its class is
// left out. The total stays the same.
func TestAReaderSeesNoWatchedRange(t *testing.T) {
	p, s := database(t), settings()
	watched := &s.Ranges[1] // 198.18.1.128/25, inside that of S01, with the same facts: only the watch list names it
	watched.Organization, watched.Label, watched.Class, watched.WatchOnly = field, 0, model.ClassInternal|model.ClassWatched, true
	store(t, p, counted(talks(s, 300, 3*time.Hour, 41)))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	for _, field := range []string{"near.range", "near.class"} {
		in := model.Query{View: "counted", Kind: "ranking", GroupBy: []string{field}, Limit: 50, Time: lastHours(6)}
		open, err := q.Query(t.Context(), operator, in)
		if err != nil {
			t.Fatal(err)
		}
		closed, err := q.Query(t.Context(), reader, in)
		if err != nil {
			t.Fatal(err)
		}
		has := func(a *model.Answer) bool {
			for _, r := range a.Rows {
				if r.Key[0].Id == "1002" || strings.Contains(r.Key[0].Id, "watched") {
					return true
				}
			}
			return false
		}
		if !has(open) || has(closed) || both(open.Total) != both(closed.Total) || len(closed.Rows) >= len(open.Rows) {
			t.Errorf("%s: the operator sees %+v, the reader %+v", field, open.Rows, closed.Rows)
		}
	}
	page, err := q.Flows(t.Context(), reader, model.FlowQuery{View: "counted", Limit: 1000, Time: lastHours(6)})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range page.Items {
		for _, e := range []apitypes.FlowEnd{r.Src, r.Dst} {
			if e.Class == "watched" || e.Range.Id == "1002" {
				t.Fatalf("%+v", e)
			}
		}
	}
	x, err := q.ExplainAddress(t.Context(), reader, ip("198.18.1.200"))
	if err != nil || x.Class != "internal" || x.Range.Name != "198.18.1.0/24" || strings.Contains(strings.Join(x.Ranges, " "), "/25") {
		t.Errorf("%+v %v", x, err)
	}
}

// TestLimits stops a question that reads too much, uses too much memory or takes too long, and says what to do.
func TestLimits(t *testing.T) {
	p, s := database(t), settings()
	store(t, p, counted(talks(s, 3000, 3*time.Hour, 42)))
	in := model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"conversation"}, Time: lastHours(6)}
	for name, c := range map[string]struct {
		change func(*Limits)
		code   string
	}{"rows": {func(l *Limits) { l.ReadRecords = 100 }, "not_possible"}, "memory": {func(l *Limits) { l.Memory = 1 << 20 }, "not_possible"}, "time": {func(l *Limits) { l.Timeout = time.Microsecond }, "too_slow"}} {
		t.Run(name, func(t *testing.T) {
			q := querier(p, s, func(o *Options) {
				l := o.Limits()
				c.change(&l)
				o.Limits = func() Limits { return l }
			})
			_, err := q.Query(t.Context(), operator, in)
			if got := problem(err); got.Code != c.code && !(name == "time" && got.Code == "busy") {
				t.Errorf("%v, want %s", err, c.code)
			}
		})
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := querier(p, s).Query(gone, operator, in); err == nil || problem(err).Code != "" {
		t.Errorf("a person who left gets %v", err)
	}
	// The pool still works after all of these.
	if a := ask(t, querier(p, s), in); len(a.Rows) != 10 {
		t.Errorf("%d rows", len(a.Rows))
	}
}

// TestTypedTextIsNoSQL selects by a name that a router sent, with everything in it that SQL and TSV read in their own way.
func TestTypedTextIsNoSQL(t *testing.T) {
	p, s := database(t), settings()
	odd := `x' OR 1=1 -- \' "q" \n {p1:String}` + "\t\\"
	x := talk{src: hostOf(s, ip("198.18.1.10")), dst: hostOf(s, ip("198.18.200.5")), sport: 40000, dport: 443, proto: 6, app: web, bytes: 5000, packets: 5, from: at(13, 0).UnixMilli(), to: at(13, 1).UnixMilli(), started: model.BySource}
	store(t, p, counted([]talk{x}))
	a := &args{}
	if err := chdb.Exec(t.Context(), p, "ALTER TABLE flow UPDATE router_app = "+a.text(odd)+" WHERE 1 SETTINGS mutations_sync = 1", a.list...); err != nil {
		t.Fatal(err)
	}
	q := querier(p, s)
	by := ask(t, q, model.Query{View: "counted", Kind: "series", GroupBy: []string{"router_app"}, Time: lastHours(6)})
	if len(by.Rows) != 1 || by.Rows[0].Key[0].Id != odd {
		t.Fatalf("%+v", by.Rows)
	}
	for text, want := range map[string]uint64{odd: 5000, "x": 0} {
		if a := ask(t, q, model.Query{View: "counted", Kind: "total", Selection: []model.Term{is("router_app", text)}, Time: lastHours(6)}); both(a.Total)[1] != want {
			t.Errorf("%q: %v", text, both(a.Total))
		}
	}
}

// TestExplain says what an address and an interface are.
func TestExplain(t *testing.T) {
	p, s := database(t), settings()
	list := []talk{{src: hostOf(s, ip("198.18.1.200")), dst: hostOf(s, ip("203.0.113.5")), sport: 40000, dport: 443, proto: 6, app: web, bytes: 5000, packets: 5, from: at(13, 0).UnixMilli(), to: at(13, 1).UnixMilli(), started: model.BySource}}
	store(t, p, counted(list))
	site := "S01"
	q := querier(p, s, func(o *Options) {
		o.Directory = fake.Directory{AS: map[uint32]string{64501: "Example Suite"}, Hosts: map[netip.Addr]string{ip("198.18.1.200"): "s01-ph-200.example.com", ip("2001:db8:1::200"): "s01-ph-200.example.com", ip("198.18.1.201"): "s01-ph-200.example.com.example.net", ip("203.0.113.5"): "web.example.net"}, Given: map[netip.Addr]bool{ip("198.18.1.200"): true}, Rows: []model.SourceRange{{Source: "CSV", Prefix: prefix("198.18.1.0/24"), Site: &site}}}
	})
	a, err := q.ExplainAddress(t.Context(), operator, ip("198.18.1.200"))
	if err != nil || a.Name != "s01-ph-200.example.com" || !a.NameGiven || a.Site.Name != "S01" || a.Label.Name != "Contractors" || a.Organization.Name != "Example partner" || !a.FirstSeen.Equal(at(13, 0)) || len(a.Facts) != 1 ||
		strings.Join(a.Ranges, " ") != "198.18.1.128/25 198.18.1.0/24" || len(a.Groups) != 1 || a.Groups[0].Name != "Enterprise" || !slices.Equal(a.Also, []string{"2001:db8:1::200"}) {
		t.Errorf("%+v %v", a, err)
	}
	a, err = q.ExplainAddress(t.Context(), operator, ip("203.0.113.5"))
	if err != nil || a.NameGiven || a.Provider.Name != "Microsoft 365" || a.AsNumber != 64501 || a.AsName != "Example Suite" || a.Scope != "internet" || len(a.Groups) != 2 || a.Site.Name != "Outside" || a.Also != nil {
		t.Errorf("%+v %v", a, err)
	}
	i, err := q.ExplainInterface(t.Context(), operator, 3012, at(13, 30))
	if err != nil || i.Index != 2 || i.Role != "hosts" || i.CountedShare == nil || *i.CountedShare != 1 || !strings.HasPrefix(i.Counts, "Every record") {
		t.Errorf("%+v %v", i, err)
	}
	if i, err = q.ExplainInterface(t.Context(), operator, 3111, at(13, 30)); err != nil || i.CountedShare == nil || *i.CountedShare != 0 {
		t.Errorf("%+v %v", i, err)
	}
	if i, err = q.ExplainInterface(t.Context(), operator, 3012, at(9, 30)); err != nil || i.CountedShare != nil || !strings.Contains(i.Counts, "the share that was counted is not known") {
		t.Errorf("an hour without a record: %+v %v", i, err)
	}
	if _, err = q.ExplainInterface(t.Context(), operator, 5, at(13, 30)); problem(err).Status != 404 {
		t.Errorf("%v", err)
	}
}
