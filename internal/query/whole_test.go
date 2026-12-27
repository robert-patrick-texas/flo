package query

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json/v2"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestSizesOfThisPeriod: a size and a duration are those of the period asked for, in both directions.
func TestSizesOfThisPeriod(t *testing.T) {
	p, s := database(t), settings()
	yesterday := at(12, 30).AddDate(0, 0, -1)
	back := between(s, "203.0.113.200", "198.18.1.11", at(12, 40), 900)
	list := []talk{between(s, "198.18.1.10", "203.0.113.200", at(12, 30), 5000), between(s, "198.18.1.10", "203.0.113.200", yesterday, 9),
		between(s, "198.18.1.11", "203.0.113.200", at(12, 40), 300), back, between(s, "198.18.2.10", "203.0.113.200", yesterday, 700)}
	store(t, p, counted(list))
	healthy(t, p, at(8, 0).AddDate(0, 0, -1), at(15, 0), nil)
	size := func(field, op, n string) []model.Term {
		return []model.Term{{Field: field, Op: apitypes.TermOp(op), Values: []string{n}}}
	}
	for name, c := range map[string]struct {
		terms   []model.Term
		dir     apitypes.QueryDirection
		compare apitypes.CompareWith
		rows    int
		total   [2]uint64
	}{
		"over 1000":                 {terms: size("bytes", "over", "1000"), rows: 2, total: [2]uint64{900, 5300}},
		"over 1000, only out":       {terms: size("bytes", "over", "1000"), dir: "out", rows: 2, total: [2]uint64{0, 5300}},
		"long":                      {terms: size("seconds", "over", "600")},
		"long, beside another day":  {terms: size("seconds", "over", "600"), compare: "day-before"},
		"short, beside another day": {terms: size("seconds", "under", "600"), compare: "day-before", rows: 2, total: [2]uint64{900, 5300}},
	} {
		t.Run(name, func(t *testing.T) {
			a := ask(t, querier(p, s), model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"conversation"}, Direction: c.dir, Selection: c.terms, Compare: apitypes.Compare{With: c.compare}, Time: model.TimeRange{From: at(12, 0), To: at(14, 0)}})
			if len(a.Rows) != c.rows || both(a.Total) != c.total {
				t.Errorf("%d rows, total %v, want %d and %v", len(a.Rows), both(a.Total), c.rows, c.total)
			}
		})
	}
}

// TestPointsOfHosts: a chart of the top hosts has the points of the total and of the rest, and its peak.
func TestPointsOfHosts(t *testing.T) {
	p, s := database(t), settings()
	list := talks(s, 300, 30*time.Hour, 17)
	list = append(list, between(s, "198.51.100.1", "203.0.113.200", at(13, 0), 1<<40)) // the firewall itself: no host of the enterprise
	store(t, p, counted(list))
	healthy(t, p, now.Add(-32*time.Hour).Truncate(time.Hour), now.Truncate(time.Hour), nil)
	q := querier(p, s)
	for _, hours := range []int{6, 30, 100} {
		a := ask(t, q, model.Query{View: "counted", Kind: "series", GroupBy: []string{"near.host"}, Limit: 2, Time: lastHours(hours)})
		if len(a.Rows) != 2 || len(a.Total.PointsIn) != int(a.Points) || len(a.Rest.Row.PointsOut) != int(a.Points) || a.Peak.Value == 0 || a.Peak.At.Before(a.Start) {
			t.Fatalf("%d points, the total has %d, the rest %d, peak %+v", a.Points, len(a.Total.PointsIn), len(a.Rest.Row.PointsOut), a.Peak)
		}
		sum := uint64(0)
		for i := range a.Points {
			parts := number(a.Rest.Row.PointsOut[i]) + number(a.Rows[0].PointsOut[i]) + number(a.Rows[1].PointsOut[i])
			if parts != number(a.Total.PointsOut[i]) {
				t.Errorf("point %d: %v of %v", i, parts, *a.Total.PointsOut[i])
			}
			sum += parts
		}
		if sum != number(a.Total.Out) {
			t.Errorf("the points hold %v of %v", sum, *a.Total.Out)
		}
	}
}

// TestExportOfAChart: each row has a cell for each name, and the rows add up to the chart. What is left out is said.
func TestExportOfAChart(t *testing.T) {
	q, _ := working(t, 18)
	export := func(in model.Query, format apitypes.ExportRequestFormat) string {
		var file bytes.Buffer
		if _, _, err := q.Export(t.Context(), operator, apitypes.ExportRequest{Format: format, Query: in}, &file); err != nil {
			t.Fatal(err)
		}
		return file.String()
	}
	in := model.Query{View: "counted", Kind: "series", GroupBy: []string{"near.host"}, Limit: 2, Step: 3600, Time: lastHours(6), Compare: apitypes.Compare{With: "day-before"}}
	file := export(in, "csv")
	table, note, _ := strings.Cut(file, "These points")
	rows, err := csv.NewReader(strings.NewReader(strings.TrimSuffix(table, `"`))).ReadAll() // as many cells in each row
	if err != nil || len(rows) != 1+3*6 || strings.Join(rows[0], " ") != "time near.host_id near.host in out" || rows[len(rows)-1][2] != "Other" || !strings.Contains(note, "first period only") {
		t.Errorf("%d rows, %v, note %q\n%s", len(rows), err, note, file)
	}
	var got struct {
		Note    string `json:"note"`
		Stopped string `json:"stopped"`
		Rows    []struct {
			In  float64 `json:"in"`
			Out float64 `json:"out"`
		} `json:"rows"`
	}
	if err := json.Unmarshal([]byte(export(in, "json")), &got); err != nil {
		t.Fatal(err)
	}
	a, sum := ask(t, q, in), 0.
	for _, r := range got.Rows {
		sum += r.In + r.Out
	}
	if sum != *a.Total.In+*a.Total.Out || got.Note == "" || got.Stopped != "" {
		t.Errorf("the file holds %v of %v, note %q, stopped %q", sum, *a.Total.In+*a.Total.Out, got.Note, got.Stopped)
	}
	in.GroupBy, in.Compare = []string{"tag"}, apitypes.Compare{}
	in.Limit = 1
	if file = export(in, "csv"); !strings.Contains(file, "Rows that the chart leaves out: 1.") {
		t.Errorf("rows that do not add up: %s", file)
	}
	in = model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"app"}, Limit: 1, Time: lastHours(6), Compare: apitypes.Compare{With: "day-before"}}
	a = ask(t, q, in)
	rows, err = csv.NewReader(strings.NewReader(export(in, "csv"))).ReadAll()
	want := []string{amountText(a.Rows[0].In), amountText(a.Rows[0].Out), amountText(a.Rows[0].BeforeIn), amountText(a.Rows[0].BeforeOut)}
	if err != nil || len(rows) != 4 || strings.Join(rows[0][2:], " ") != "in out before_in before_out" || strings.Join(rows[1][2:], " ") != strings.Join(want, " ") || want[0] == want[2] {
		t.Errorf("%v %v, want %v", rows, err, want)
	}
}

// TestTheEndOfALongList: the last page that can be reached says that there are more.
func TestTheEndOfALongList(t *testing.T) {
	p, s := database(t), settings()
	store(t, p, []model.Flow{between(s, "198.18.1.10", "203.0.113.200", at(13, 0), 5000).flows()[0]})
	many := "INSERT INTO flow SELECT * EXCEPT (number) REPLACE (toIPv6(concat('::ffff:10.', toString(intDiv(number, 65536)), '.', toString(intDiv(number, 256) % 256), '.', toString(number % 256))) AS src_addr) FROM flow CROSS JOIN numbers(100300) AS n"
	if err := chdb.Exec(t.Context(), p, many); err != nil {
		t.Fatal(err)
	}
	list := func(skip int) *model.ConversationPage {
		page, err := querier(p, s).Conversations(t.Context(), operator, model.ConversationQuery{Limit: 100, Cursor: mark{from: at(9, 0).UnixMilli(), to: at(15, 0).UnixMilli(), skip: skip}.String()})
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	noted := func(page *model.ConversationPage) bool {
		return strings.Contains(strings.Join(page.Info.Coverage.Notes, " "), "The list ends here, after 100100 conversations")
	}
	if page := list(maxSkip - 100); page.Next == "" || noted(page) {
		t.Errorf("the page before: next %q, %q", page.Next, page.Info.Coverage.Notes)
	}
	if page := list(maxSkip); page.Next != "" || !noted(page) || len(page.Items) != 100 {
		t.Errorf("the last page: next %q, %q", page.Next, page.Info.Coverage.Notes)
	}
}

// TestManyGaps counts them all, and names each site that nobody counts, also a small one behind many gaps.
func TestManyGaps(t *testing.T) {
	p, s := database(t), settings()
	from := at(15, 0).Add(-48 * time.Hour)
	healthy(t, p, from, at(15, 0), func(site uint32, d model.Direction, when time.Time) float64 {
		if site == s01 && d == model.Out && when.Minute()%2 == 1 {
			return 0
		}
		return 1
	})
	load(t, p, "coverage_1m", "time UInt32, site UInt32, direction UInt8, collector UInt16, expected UInt16, reporting UInt16, share Float32", []string{row(at(12, 5).Unix(), s99, 2, 1, 0, 0, 0), row(at(12, 9).Unix(), s99, 2, 1, 0, 0, 0)})
	a := ask(t, querier(p, s), model.Query{View: "counted", Kind: "total", Time: lastHours(47)})
	if !hasNote(a, "There are 1407 more gaps like these.") || !hasNote(a, "1 site sends, and no router of flo counts what it sends: S99.") {
		t.Errorf("%q", a.Info.Coverage.Notes)
	}
}

// TestLost: the share of records that were lost on the way to flo.
func TestLost(t *testing.T) {
	p, s := database(t), settings()
	healthy(t, p, at(12, 0), at(12, 10), nil)
	if a := ask(t, querier(p, s), model.Query{View: "interface", Kind: "total", Selection: []model.Term{is("router", "301")}, Time: model.TimeRange{From: at(12, 0), To: at(12, 10)}}); a.Info.Coverage.Lost != 0 {
		t.Errorf("nothing was lost, and lost is %v", a.Info.Coverage.Lost)
	}
	load(t, p, "router_1m", "time UInt32, router UInt32, site UInt32, domain UInt32, collector UInt16, reporting Bool, records UInt64, lost_records UInt64, sampling UInt32", []string{row(at(12, 5).Unix(), r01, s01, 9, 1, 1, 0, 250, 1)})
	if a := ask(t, querier(p, s), model.Query{View: "interface", Kind: "total", Selection: []model.Term{is("router", "301")}, Time: model.TimeRange{From: at(12, 0), To: at(12, 10)}}); a.Info.Coverage.Lost != .2 || a.Info.Coverage.Status != "incomplete" {
		t.Errorf("250 of 1250 were lost, and lost is %v, %s", a.Info.Coverage.Lost, a.Info.Coverage.Status)
	}
}

// TestSince: a table by the hour goes in parts of a month, and the others in parts of a day.
func TestSince(t *testing.T) {
	first := time.Date(2026, 10, 17, 9, 0, 0, 0, time.UTC).UnixMilli()
	k := &kept{begin: time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC).UnixMilli(), newest: now.UnixMilli()}
	for t2, want := range map[*table]time.Time{sitePairs[0]: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), sitePairs[1]: time.Date(2026, 10, 17, 0, 0, 0, 0, time.UTC)} {
		if got := since(t2, first, first, k); got != want.UnixMilli() {
			t.Errorf("%s since %v, want %v", t2.name, time.UnixMilli(got).UTC(), want)
		}
	}
}

// TestAUserThatOnlyReads: clickhouse.read_user may change nothing, and still sets the limits of its queries.
func TestAUserThatOnlyReads(t *testing.T) {
	p, s := database(t), settings()
	store(t, p, counted([]talk{between(s, "198.18.1.10", "203.0.113.200", at(13, 0), 5000)}))
	var name proto.ColStr
	database, where := "", ""
	q := querier(p, s)
	for sql, into := range map[string]*string{"SELECT currentDatabase() AS n": &database, "SELECT toString(tcpPort()) AS n": &where} {
		if err := q.ask(t.Context(), sql, &args{}, proto.Results{{Name: "n", Data: &name}}, func(int) error { *into = name.Row(0); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	for _, level := range []string{"2", "1"} {
		user := database + "_read" + level
		for _, sql := range []string{"CREATE USER " + user + " SETTINGS readonly = " + level, "GRANT SELECT ON " + database + ".* TO " + user} {
			if err := chdb.Exec(t.Context(), p, sql); err != nil {
				t.Fatal(err)
			}
		}
		t.Cleanup(func() { // the context of the test has ended by then
			if err := chdb.Exec(context.WithoutCancel(t.Context()), p, "DROP USER "+user); err != nil {
				t.Error(err)
			}
		})
		pool, err := chdb.Open(t.Context(), chdb.Options{Address: "127.0.0.1:" + where, Database: database, User: user, Read: true})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		a, err := querier(pool, s).Query(t.Context(), operator, model.Query{View: "counted", Kind: "total", Time: lastHours(6)})
		if level == "2" && (err != nil || both(a.Total) != [2]uint64{0, 5000}) {
			t.Errorf("%+v %v", a, err)
		}
		if level == "1" && (err == nil || !strings.Contains(err.Error(), "give it readonly = 2")) {
			t.Errorf("%v", err)
		}
	}
}
