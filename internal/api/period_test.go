package api

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/auth"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spool"
)

// TestTheFirstCellHoldsThePeriodAlone: the period begins one minute before a cell of 5 minutes ends, and all of it is covered. What was
// before it, such as an outage, is no gap of it.
func TestTheFirstCellHoldsThePeriodAlone(t *testing.T) {
	w := newWorld(t)
	from := w.end.Add(-time.Hour).Truncate(5 * time.Minute).Add(4 * time.Minute)
	w.measure(func(code string, ago int, m *model.RouterMinute) {
		if m.Time < from.Unix() {
			m.Reporting, m.Packets, m.Records, m.LostRecords = false, 0, 0, 50
		}
	})
	before := &spool.Batch{Number: 3, Collector: 1}
	for at := from.Add(-10 * time.Minute); at.Before(from); at = at.Add(time.Minute) {
		h := model.Health{Collector: model.CollectorMinute{Time: at.Unix(), Name: "flo01", Version: "0.0.0"}}
		for _, id := range w.site {
			h.Coverage = append(h.Coverage, model.CoverageMinute{Time: at.Unix(), Site: uint32(id), Direction: model.Out, Expected: 1})
		}
		before.Health = append(before.Health, h)
	}
	w.put(before)
	when := "from=" + from.UTC().Format(time.RFC3339) + "&to=" + from.Add(20*time.Minute).UTC().Format(time.RFC3339)
	g := made[apitypes.CoverageGrid](w.bench, w.reader, "GET", "/quality/coverage?"+when, nil)
	if !g.Start.Equal(from.Truncate(5 * time.Minute)) {
		t.Errorf("the cells begin at %v", g.Start)
	}
	for _, line := range g.Sites {
		is(t, "the first cell of "+line.Site.Name, line.Out[0], 1)
	}
	if loss := made[apitypes.LossGrid](w.bench, w.reader, "GET", "/quality/loss?"+when, nil); len(loss.Routers) != 0 {
		t.Errorf("%+v", loss.Routers)
	}
}

// TestASilenceInsideThePeriod: a router that was silent for a while needs attention, also when it sends again.
func TestASilenceInsideThePeriod(t *testing.T) {
	w := newWorld(t)
	w.measure(func(code string, ago int, m *model.RouterMinute) {
		if code == "DC1" && ago >= 20 && ago < 25 {
			m.Reporting, m.Packets, m.Records = false, 0, 0
		}
	})
	q := made[apitypes.Quality](w.bench, w.reader, "GET", "/quality?last=1h", nil)
	list := made[listOf[apitypes.RouterFault]](w.bench, w.reader, "GET", "/quality/routers?last=1h", nil).Items
	i := slices.IndexFunc(list, func(f apitypes.RouterFault) bool { return f.Router.Name == "DC1-r01" })
	if len(q.Info.Coverage.Silent) != 1 || i < 0 || list[i].Fault != "silent" || !strings.HasPrefix(list[i].Detail, "Nothing came for 5 minutes of this period.") || !strings.Contains(q.Headline, " attention.") || strings.Contains(q.Headline, "No router") {
		t.Errorf("%s %+v", q.Headline, list)
	}
	if h := made[apitypes.Router](w.bench, w.reader, "GET", "/routers/"+text(w.router["DC1"]), nil).Health; h.State != "reporting" || len(h.Faults) != 0 {
		t.Errorf("now: %+v", h)
	}
}

// TestWhenASilenceWas: one that ended has both its times. A router that is still silent has only the first one.
func TestWhenASilenceWas(t *testing.T) {
	w := newWorld(t)
	w.measure(func(code string, ago int, m *model.RouterMinute) {
		if code == "DC1" && ago >= 20 && ago < 25 || code == "S01" && (ago >= 20 && ago < 25 || ago >= 40 && ago < 42) || code == "S02" && ago < 12 {
			m.Reporting, m.Packets, m.Records = false, 0, 0
		}
	})
	got := map[string]string{}
	for _, f := range made[listOf[apitypes.RouterFault]](w.bench, w.reader, "GET", "/quality/routers?last=1h", nil).Items {
		if f.Fault == "silent" {
			detail, _, _ := strings.Cut(f.Detail, ".")
			got[f.Router.Name] = fmt.Sprint(f.Until.IsZero(), " ", f.Until.Sub(f.Since).Minutes(), " ", detail)
		}
	}
	if s := got["DC1-r01"]; s != "false 5 Nothing came for 5 minutes of this period" {
		t.Errorf("one silence: %s", s)
	}
	if s := got["S01-r01"]; s != "false 22 Nothing came for 7 minutes of this period, in several parts" {
		t.Errorf("two silences: %s", s)
	}
	if s := got["S02-r01"]; !strings.HasPrefix(s, "true ") {
		t.Errorf("it is still silent: %s", s)
	}
}

// TestADatabaseThatSaysNothing: a settings database that hangs takes the connection and never answers. The page gets an error.
func TestADatabaseThatSaysNothing(t *testing.T) {
	b := newBench(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	defer l.Close()
	db, err := pgxpool.New(t.Context(), "postgres://flo@"+l.Addr().String()+"/flo?sslmode=disable")
	must(t, err)
	defer db.Close()
	b.s.Auth = auth.NewForTests(db, func() auth.Limits { return auth.LimitsFrom(b.config) })
	begin := time.Now()
	b.wants(b.reader, "GET", "/session", nil, http.StatusServiceUnavailable, "database_away")
	if took := time.Since(begin); took > 2*admitTime {
		t.Errorf("it took %v", took)
	}
}

// TestAConnectionThatBreaks: PostgreSQL that ends in the middle of a request is away. It is no fault of flo.
func TestAConnectionThatBreaks(t *testing.T) {
	b := newBench(t)
	for _, err := range []error{io.ErrUnexpectedEOF, &net.OpError{Op: "read", Net: "unix", Err: syscall.ECONNRESET}} {
		if p := b.s.problem(httptest.NewRequest("GET", "/labels", nil), fmt.Errorf("a label: %w", err)); p.Code != "database_away" {
			t.Errorf("%v is told as %q", err, p.Title)
		}
	}
}

// TestAMistakeNamesItsField, also where the contract joins two forms, as in a question.
func TestAMistakeNamesItsField(t *testing.T) {
	b := newBench(t)
	term := apitypes.Term{Field: "site", Values: []string{"1"}}
	many := term
	many.Values = slices.Repeat([]string{"1"}, 2000)
	rule := func(c apitypes.RuleContent) apitypes.AlertRuleInput {
		return apitypes.AlertRuleInput{Name: "Example", Kind: "traffic", Severity: "warning", Enabled: true, Content: c}
	}
	ask := func(change func(*apitypes.Query)) apitypes.Query {
		q := apitypes.Query{View: "counted", Kind: "total", Time: apitypes.TimeRange{Last: "1h"}}
		change(&q)
		return q
	}
	for name, x := range map[string]struct {
		path  string
		in    any
		field string
		says  string
	}{
		"51 terms":                        {"/query", ask(func(q *apitypes.Query) { q.Selection = slices.Repeat([]apitypes.Term{term}, 51) }), "selection", "has more than 50 entries"},
		"2,000 values":                    {"/query", ask(func(q *apitypes.Query) { q.Selection = []apitypes.Term{many} }), "selection.0.values", "has more than"},
		"a step below 0":                  {"/query", ask(func(q *apitypes.Query) { q.Step = -60 }), "step", "is less than 0"},
		"no view":                         {"/query", map[string]any{"kind": "total", "time": map[string]string{"last": "1h"}}, "view", "is missing"},
		"a limit of 5,000":                {"/query", ask(func(q *apitypes.Query) { q.Limit = 5000 }), "limit", "is more than"},
		"always true":                     {"/alert-rules", rule(apitypes.RuleContent{Over: 5, Under: 10}), "content.under", "is not below over"},
		"a very high limit":               {"/alert-rules", rule(apitypes.RuleContent{Over: 1e308}), "content.over", "is more than"},
		"a minimum below 0":               {"/alert-rules", rule(apitypes.RuleContent{Over: 5, Minimum: -5}), "content.minimum", "is less than 0"},
		"a word of no sense":              {"/alert-rules", rule(apitypes.RuleContent{Over: 5, Focus: apitypes.Focus{Search: "site:NOPE"}}), "content.focus.search", "There is no site NOPE."},
		"a measure of no sense":           {"/query", ask(func(q *apitypes.Query) { q.Measure = "nonsense" }), "measure", "is not one of"},
		"a measure of no sense in a rule": {"/alert-rules", rule(apitypes.RuleContent{Over: 5, Measure: "zz"}), "content.measure", "is not one of"},
		"a limit in an export":            {"/exports", apitypes.ExportRequest{Format: "csv", Query: ask(func(q *apitypes.Query) { q.Limit = 999 })}, "query.limit", "is more than 500"},
		"a panel without a time": {"/dashboards", map[string]any{"name": "x", "content": map[string]any{"panels": []any{map[string]any{"id": "p1", "title": "x", "visual": "bars", "width": 4, "height": 3, "query": map[string]any{"view": "counted", "kind": "total"}}}}},
			"content.panels.0.query.time", "is missing"},
	} {
		r := b.send(b.admin, "POST", x.path, x.in)
		var p apitypes.Problem
		if r.status >= 400 {
			p = into[apitypes.Problem](t, r)
		}
		if !slices.ContainsFunc(p.Fields, func(f apitypes.FieldProblem) bool { return f.Field == x.field && strings.Contains(f.Message, x.says) }) {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
	off := rule(apitypes.RuleContent{Over: 5, Focus: apitypes.Focus{Search: "site:NOPE"}})
	off.Enabled = false
	made[apitypes.AlertRule](b, b.admin, "POST", "/alert-rules", off)
}
