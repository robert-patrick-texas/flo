package query

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/servers"
)

// TestUntilTheStoredDaysAreCountedAgain: after a change of a server, flo-worker writes 0 for the servers at its next look, long before the job is
// done. A collector that came later has 0 too, and none of its stored days are counted.
func TestUntilTheStoredDaysAreCountedAgain(t *testing.T) {
	p, s, x := database(t), settings(), farm(t)
	flows := counted(talks(s, 300, 5*time.Hour, 17))
	store(t, p, flows)
	summarize(t, p, flows, byServers(x), 1, 1)
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s, withFarm(x, december(1, 0, 0)))
	one := model.Query{View: "counted", Kind: "total", Time: lastHours(3), Selection: []model.Term{is("server", "501")}}
	chart := model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near.server"}, Time: lastHours(3)}
	says := func(when string, incomplete bool) {
		t.Helper()
		for name, in := range map[string]model.Query{"one server": one, "a chart by server": chart} {
			a := ask(t, q, in)
			if (a.Info.Coverage.Status == "incomplete") != incomplete || hasNote(a, "counts the stored days again") != incomplete || a.Info.To != lastHours(3).To {
				t.Errorf("%s, %s to %s is %s: %q", when, name, a.Info.To, a.Info.Coverage.Status, a.Info.Coverage.Notes)
			}
		}
	}
	never := time.Unix(0, 0)
	markCounted(t, p, 1, 1, 1, now, now, x.Mark())
	says("all is counted", false)
	markCounted(t, p, 1, 1, 1, now, now, 0)
	says("a server changed", true)
	markCounted(t, p, 1, 1, 1, now, now, x.Mark())
	markCounted(t, p, 2, 1, 1, now, never, 0)
	says("a second collector came", true)
	markCounted(t, p, 1, 1, 1, now, never, 0)
	if _, err := q.Query(t.Context(), operator, chart); !strings.Contains(problem(err).Title, "not counted the traffic of the servers yet") {
		t.Errorf("no stored day was ever counted: %v", err)
	}
}

// TestAHoleInTheCount: flo-worker stood still from December 10 on, and the records from before December 20 have expired. What came in between is
// in no table by server, and in no record.
func TestAHoleInTheCount(t *testing.T) {
	p, s, x := database(t), settings(), farm(t)
	list, stop := talks(s, 1500, 25*24*time.Hour, 3), december(10, 0, 0)
	var early, late []talk
	for _, one := range list {
		if one.to < stop.UnixMilli() {
			early = append(early, one)
		} else {
			late = append(late, one)
		}
	}
	storeBatch(t, p, counted(early), 1, 1)
	summarize(t, p, counted(early), byServers(x), 1, 1)
	storeBatch(t, p, counted(late), 1, 2)
	markCounted(t, p, 1, 1, 1, stop, stop, x.Mark())
	healthy(t, p, december(2, 0, 0), at(15, 0), nil)
	q := querier(p, s, withFarm(x, december(1, 0, 0)))
	in := model.Query{View: "counted", Kind: "total", Time: model.TimeRange{From: december(2, 0, 0), To: at(14, 0)}, Selection: []model.Term{is("server", "501")}}
	const note = "between December 10, 00:00 and December 20, 01:00 was never counted"
	if a := ask(t, q, in); both(a.Total) != ofServer(x, list, payroll, in.Time, nil) || a.Info.Coverage.Status != "complete" || hasNote(a, "never counted") {
		t.Errorf("with all records %v, %s: %q", both(a.Total), a.Info.Coverage.Status, a.Info.Coverage.Notes)
	}
	removal(t, p, december(20, 0, 0), false, flow)
	q = querier(p, s, withFarm(x, december(1, 0, 0)))
	if a := ask(t, q, in); both(a.Total) == ofServer(x, list, payroll, in.Time, nil) || a.Info.Coverage.Status != "incomplete" || !hasNote(a, note) {
		t.Errorf("without them %v, %s: %q", both(a.Total), a.Info.Coverage.Status, a.Info.Coverage.Notes)
	}
	for name, when := range map[string]model.TimeRange{"before the hole": {From: december(2, 0, 0), To: december(9, 0, 0)}, "after it": {From: december(21, 0, 0), To: at(14, 0)}} {
		in.Time = when
		if a := ask(t, q, in); both(a.Total) != ofServer(x, list, payroll, when, nil) || a.Info.Coverage.Status != "complete" || hasNote(a, "never counted") {
			t.Errorf("%s %v, %s: %q", name, both(a.Total), a.Info.Coverage.Status, a.Info.Coverage.Notes)
		}
	}
}

// countedLater gives a Querier for which the file server is counted since 06:00. It got 1000 bytes from the Internet at some hours, also before that, and
// Payroll got 50 each time.
func countedLater(t *testing.T) *Querier {
	t.Helper()
	p, s, x := database(t), settings(), farm(t)
	since := at(6, 0)
	old, err := servers.New([]servers.Entry{{Server: payroll, Range: prefix("198.18.1.10/32"), Own: true}})
	if err != nil {
		t.Fatal(err)
	}
	var before, after []model.Flow
	for _, hour := range []int{1, 3, 7, 8, 12} {
		for to, bytes := range map[string]uint64{"198.18.200.99": 1000, "198.18.1.10": 50} {
			f := between(s, "203.0.113.5", to, at(hour, 30), bytes).flows()[0]
			f.Mark = model.Counted
			if at(hour, 0).Before(since) {
				before = append(before, f)
			} else {
				after = append(after, f)
			}
		}
	}
	store(t, p, append(before, after...))
	summarize(t, p, before, byServers(old), 1, 1)
	summarize(t, p, after, byServers(x), 1, 1)
	markCounted(t, p, 1, 1, 1, now, now, x.Mark())
	healthy(t, p, december(25, 0, 0), at(15, 0), nil)
	return querier(p, s, func(o *Options) {
		withFarm(x, december(20, 0, 0))(o)
		for i, one := range o.Directory.(fake.Directory).Named {
			if one.Number == files {
				o.Directory.(fake.Directory).Named[i].CountedSince = since
			}
		}
	})
}

// rowOf finds the row of a server.
func rowOf(t *testing.T, a *model.Answer, id string) model.Row {
	t.Helper()
	for _, r := range a.Rows {
		if r.Key[0].Id == id {
			return r
		}
	}
	t.Fatalf("no row for server %s in %v", id, rowsOf(a))
	return model.Row{}
}

// TestWhatNobodyCountedIsNotZero: what a server had before it was counted is not known.
func TestWhatNobodyCountedIsNotZero(t *testing.T) {
	q := countedLater(t)
	in := model.Query{View: "counted", Kind: "series", Step: 14400, GroupBy: []string{"near.server"}, Time: model.TimeRange{From: at(0, 0), To: at(14, 0)}}
	if got := points(rowOf(t, ask(t, q, in), "502").PointsIn); got != "- 1000 1000 1000" { // the second one has what was counted of it
		t.Errorf("each 4 hours the file server has %s", got)
	}
	in.Step = 7200
	a := ask(t, q, in)
	if got := points(rowOf(t, a, "502").PointsIn); got != "- - - 1000 1000 0 1000" {
		t.Errorf("the points of the file server are %s", got)
	}
	if got := points(rowOf(t, a, "501").PointsIn); got != "50 50 0 50 50 0 50" {
		t.Errorf("the points of Payroll are %s", got)
	}
	if r := rowOf(t, a, "502"); number(r.In) != 3000 || r.Out != nil {
		t.Errorf("the file server has %s in and out: what it sent before 06:00 is not known", points([]*float64{r.In, r.Out}))
	}
	if r := rowOf(t, a, "501"); number(r.In) != 250 || r.Out == nil {
		t.Errorf("Payroll has %s in and out", points([]*float64{r.In, r.Out}))
	}
}

// TestAComparisonWithWhatNobodyCounted: such a server is neither new nor did it grow.
func TestAComparisonWithWhatNobodyCounted(t *testing.T) {
	q := countedLater(t)
	in := model.Query{View: "counted", Kind: "ranking", BothEnds: true, Trend: true, GroupBy: []string{"near.server"}, Time: model.TimeRange{From: at(6, 0), To: at(14, 0)}, Compare: apitypes.Compare{With: "previous"}}
	a := ask(t, q, in)
	if r := rowOf(t, a, "502"); number(r.In) != 3000 || r.Out == nil || r.BeforeIn != nil || r.BeforeOut != nil {
		t.Errorf("the file server has %s in and out, now and before", points([]*float64{r.In, r.Out, r.BeforeIn, r.BeforeOut}))
	}
	if r := rowOf(t, a, "501"); number(r.In) != 150 || r.BeforeIn == nil || *r.BeforeIn != 100 || r.BeforeOut == nil {
		t.Errorf("Payroll has %s in and out, now and before", points([]*float64{r.In, r.Out, r.BeforeIn, r.BeforeOut}))
	}
	in.Time, in.Compare = model.TimeRange{From: at(5, 0), To: at(14, 0)}, apitypes.Compare{}
	line := rowOf(t, ask(t, q, in), "502").Trend
	if len(line) == 0 || line[0] != nil || line[len(line)-1] == nil {
		t.Errorf("the line of the file server is %s", points(line))
	}
}

// TestWithoutAServerThatIsNewer: somebody has just added Archive, and a chart by server leaves it out. The others are counted for the whole period, and
// what Archive had stands under no server, as in the same chart with it.
func TestWithoutAServerThatIsNewer(t *testing.T) {
	p, s := database(t), settings()
	entries := []servers.Entry{{Server: payroll, Range: prefix("198.18.1.10/32"), Own: true}, {Server: files, Range: prefix("198.18.5.10/32"), Own: true}, {Server: archive, Range: prefix("198.18.2.0/24"), Own: true}}
	before, err := servers.New(entries[:2])
	if err != nil {
		t.Fatal(err)
	}
	x, err := servers.New(entries)
	if err != nil {
		t.Fatal(err)
	}
	flows := counted(talks(s, 300, 5*time.Hour, 17))
	store(t, p, flows)
	summarize(t, p, flows, byServers(before), 1, 1)
	markCounted(t, p, 1, 1, 1, now, now, x.Mark())
	healthy(t, p, at(8, 0), at(15, 0), nil)
	in := model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near.server"}, Limit: 100, Time: lastHours(3)}
	for words, since := range map[string]time.Time{"Archive (not yet)": {}, "Archive (since December 26, 14:00)": at(14, 0)} {
		q := querier(p, s, withFarm(x, december(1, 0, 0)), func(o *Options) {
			for i, one := range o.Directory.(fake.Directory).Named {
				if one.Number == archive {
					o.Directory.(fake.Directory).Named[i].CountedSince = since
				}
			}
		})
		with, without := in, in
		without.Selection = []model.Term{{Field: "server", Op: "not", Values: []string{"503"}}}
		want, err := q.Query(t.Context(), operator, with)
		if err != nil || len(want.Rows) != 3 {
			t.Fatalf("%s: with it %+v (%v)", words, want, err)
		}
		a, err := q.Query(t.Context(), operator, without)
		if err != nil {
			t.Errorf("%s: without it: %v", words, err)
			continue
		}
		if !maps.Equal(rowsOf(a), rowsOf(want)) || a.Info.From != want.Info.From || !hasNote(a, words) || hasNote(a, "Archive is counted since") {
			t.Errorf("%s: without it %v from %s, and with it %v from %s: %q", words, rowsOf(a), a.Info.From, rowsOf(want), want.Info.From, a.Info.Coverage.Notes)
		}
	}
}

// TestCollectorsWithoutRecords: collector 2 is new, and flo-worker has not seen it. Collector 9 went away before the oldest record that is kept, so it
// has nothing that somebody could count.
func TestCollectorsWithoutRecords(t *testing.T) {
	p, s, x := database(t), settings(), farm(t)
	store(t, p, counted(talks(s, 300, 10*24*time.Hour, 5)))
	removal(t, p, december(20, 0, 0), false, flow)
	load(t, p, "collector_1m", "time UInt32, collector UInt16", []string{row(december(17, 0, 0).Unix(), 9), row(december(17, 0, 0).Unix(), 1), row(at(14, 50).Unix(), 1), row(at(14, 50).Unix(), 2)})
	markCounted(t, p, 1, 1, 1, now, now, x.Mark())
	q := querier(p, s, withFarm(x, december(1, 0, 0)))
	r, err := q.roster(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if c, err := q.countsOf(q.arrived(t.Context()), serverRows, r.mark()); err != nil || !slices.Equal(c.collectors, []uint32{1, 2}) || !slices.Equal(c.taken, []uint64{1, 0}) {
		t.Errorf("counted up to %+v (%v)", c, err)
	}
}

// points writes a line, and "-" for what is not known.
func points(line []*float64) string {
	var out []string
	for _, v := range line {
		if v == nil {
			out = append(out, "-")
			continue
		}
		out = append(out, itoa(number(v)))
	}
	return strings.Join(out, " ")
}
