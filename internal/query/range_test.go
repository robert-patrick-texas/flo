package query

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestANewRange publishes a smaller range with a label at 11:00. Older flows carry the number of the range around it.
// The label finds them by address in the records, and not when those have expired: then a note says so.
func TestANewRange(t *testing.T) {
	p, s := database(t), settings()
	list := talks(s, 900, 28*time.Hour, 21)
	since := at(11, 0)
	const fresh = 1500
	s.Labels = append(s.Labels, model.Label{ID: 102, Name: "Printers", Slug: "printers"})
	s.Ranges = append(s.Ranges, model.Range{Number: fresh, Prefix: prefix("198.18.1.8/29"), Parent: rangeS01, Since: since, Site: s01, Scope: model.ScopePrivate, Class: model.ClassInternal, Organization: field, Label: 102})
	flows := counted(list)
	for i := range flows {
		for _, x := range []struct {
			a netip.Addr
			f *model.Facts
		}{{flows[i].Src, &flows[i].SrcFacts}, {flows[i].Dst, &flows[i].DstFacts}} {
			if prefix("198.18.1.8/29").Contains(x.a) && flows[i].Received >= since.UnixMilli() {
				x.f.Range = fresh
			}
		}
	}
	store(t, p, flows)
	healthy(t, p, now.Add(-30*time.Hour).Truncate(time.Hour), now.Truncate(time.Hour), nil)
	when := model.TimeRange{From: now.Add(-27 * time.Hour).Truncate(time.Hour), To: at(15, 0)}
	label := choice{anchor: inPrefix("198.18.1.8/29")}
	want := label.truth(list, when.From.UnixMilli(), when.To.UnixMilli())
	in := model.Query{View: "counted", Kind: "total", Selection: []model.Term{is("label", "102")}, Time: when}
	a := ask(t, querier(p, s), in)
	if both(a.Total) != [2]uint64{want.In.Bytes, want.Out.Bytes} || want.Out.Bytes == 0 || !strings.Contains(strings.Join(a.Info.Coverage.Notes, " "), "by their addresses") {
		t.Errorf("%v from %s, want %+v", both(a.Total), a.Info.Resolution, want)
	}
	// A period that begins less than an hour before the range does.
	short := model.TimeRange{From: at(10, 30), To: at(15, 0)}
	soon := label.truth(list, short.From.UnixMilli(), short.To.UnixMilli())
	if a := ask(t, querier(p, s), model.Query{View: "counted", Kind: "total", Selection: in.Selection, Time: short}); both(a.Total) != [2]uint64{soon.In.Bytes, soon.Out.Bytes} {
		t.Errorf("%v from %s, want %+v", both(a.Total), a.Info.Resolution, soon)
	}
	rows := ask(t, querier(p, s), model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near.label"}, Time: when})
	for _, r := range rows.Rows {
		if r.Key[0].Id == "102" && r.Key[0].Name != "Printers" {
			t.Errorf("%+v", r.Key)
		}
	}
	// The day before is gone from the records: their partition has expired. The first hour of today lacks what began before midnight.
	if err := chdb.Exec(t.Context(), p, "ALTER TABLE flow DROP PARTITION 20261225"); err != nil {
		t.Fatal(err)
	}
	today := label.truth(list, at(1, 0).UnixMilli(), when.To.UnixMilli())
	if a = ask(t, querier(p, s), in); number(a.Total.Out) != today.Out.Bytes || !hasNote(a, "Flows from before December 26, 01:00 are counted in the range around each new range") {
		t.Errorf("out is %v, want %d. Notes %q", *a.Total.Out, today.Out.Bytes, a.Info.Coverage.Notes)
	}
}

// TestAnEndedRange asks for a range that has the flows of an ended one inside it.
func TestAnEndedRange(t *testing.T) {
	p, s := database(t), settings()
	ended := at(12, 0)
	s.Ranges[1].Ended, s.Ranges[1].Label, s.Ranges[1].Organization = &ended, 0, field // its facts are now those of the range around it
	list := talks(s, 400, 4*time.Hour, 22)
	for i := range list {
		for _, h := range []*host{&list[i].src, &list[i].dst} {
			if inPrefix("198.18.1.128/25")(*h) && list[i].to < ended.UnixMilli() {
				h.Range = rangeContract
			} else if inPrefix("198.18.1.0/24")(*h) {
				h.Range = rangeS01
			}
		}
	}
	store(t, p, counted(list))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	when := lastHours(6)
	want := choice{anchor: inPrefix("198.18.1.0/24")}.truth(list, when.From.UnixMilli(), when.To.UnixMilli())
	for _, term := range []model.Term{is("range", "1001"), is("address", "198.18.1.0/24")} {
		if a := ask(t, querier(p, s), model.Query{View: "counted", Kind: "total", Selection: []model.Term{term}, Time: when}); both(a.Total) != [2]uint64{want.In.Bytes, want.Out.Bytes} {
			t.Errorf("%+v: %v, want %+v", term, both(a.Total), want)
		}
	}
}

// TestManyNewRanges is the first day of flo: an import made thousands of ranges, all newer than the flows. A ranking by what
// they say has the traffic of the one that is selected, as when it is the only new one.
func TestManyNewRanges(t *testing.T) {
	p, s := database(t), settings()
	list := talks(s, 400, 5*time.Hour, 26)
	store(t, p, counted(list)) // each flow carries the number of a range from before
	healthy(t, p, at(8, 0), at(15, 0), nil)
	since := at(14, 0)
	add := func(number uint32, at netip.Prefix, parent uint32) {
		s.Labels = append(s.Labels, model.Label{ID: number, Name: "L" + itoa(number), Slug: "l" + itoa(number)})
		s.Ranges = append(s.Ranges, model.Range{Number: number, Prefix: at, Parent: parent, Since: since, Site: s01, Scope: model.ScopePrivate, Class: model.ClassInternal, Organization: partner, Label: number})
	}
	add(1500, prefix("198.18.1.8/29"), rangeS01)
	when := lastHours(4)
	want := choice{anchor: inPrefix("198.18.1.8/29")}.truth(list, when.From.UnixMilli(), when.To.UnixMilli())
	check := func(what string) {
		for _, one := range []model.Term{is("address", "198.18.1.8/29"), is("label", "1500"), is("range", "1500")} {
			for _, by := range []string{"app", "near.label", "near.organization", "near.range"} {
				a := ask(t, querier(p, s), model.Query{View: "counted", Kind: "ranking", GroupBy: []string{by}, Selection: []model.Term{one}, Time: when})
				if both(a.Total) != [2]uint64{want.In.Bytes, want.Out.Bytes} || want.Out.Bytes == 0 || len(a.Rows) == 0 {
					t.Errorf("%s, %s by %s: %v in %d rows, want %+v", what, one.Field, by, both(a.Total), len(a.Rows), want)
				}
			}
		}
	}
	check("one new range")
	for n := range uint32(3000) {
		add(2000+n, netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 19, byte(n / 256), byte(n)}), 32), model.RangeUnassigned)
	}
	check("many new ranges")
}

// TestNothingIsKept asks for a time whose records have expired, and for a kind of traffic that never was.
func TestNothingIsKept(t *testing.T) {
	p, s := database(t), settings()
	list := talks(s, 200, 2*time.Hour, 23)
	early := talks(s, 50, 2*time.Hour, 24)
	for i := range early {
		early[i].from, early[i].to = early[i].from-3*day, early[i].to-3*day
	}
	var inner []model.Flow
	for _, f := range counted(append(list, early...)) {
		if f.Mark != model.Outside {
			inner = append(inner, f)
		}
	}
	store(t, p, inner)
	healthy(t, p, at(8, 0), at(15, 0), nil)
	if err := chdb.Exec(t.Context(), p, "ALTER TABLE flow DROP PARTITION 20261223"); err != nil {
		t.Fatal(err)
	}
	old := model.TimeRange{From: at(9, 0).AddDate(0, 0, -3), To: at(15, 0).AddDate(0, 0, -3)}
	for _, kind := range []apitypes.QueryKind{"total", "series", "ranking", "cross"} {
		a := ask(t, querier(p, s), model.Query{View: "counted", Kind: kind, GroupBy: []string{"protocol"}, Selection: []model.Term{is("protocol", "6", "17")}, Trend: true, Time: old, Compare: apitypes.Compare{With: "previous"}})
		if a.Total.In != nil || a.Total.Out != nil || a.Info.Coverage.Status != "none" || !strings.Contains(strings.Join(a.Info.Coverage.Notes, " "), "is kept only since") {
			t.Errorf("%s: %+v", kind, a)
		}
	}
	if a := ask(t, querier(p, s), model.Query{View: "counted", Kind: "total", Time: old}); number(a.Total.In) == 0 {
		t.Errorf("the summary forgot the traffic: %+v", a)
	}
	// The same when flod removed the day early, and late records filled a little of it again.
	store(t, p, inner[len(inner)-10:])
	if err := chdb.Exec(t.Context(), p, "INSERT INTO removed_part VALUES ('flow', 20261223, '2026-12-24', now(), 'limit')"); err != nil {
		t.Fatal(err)
	}
	late := ask(t, querier(p, s), model.Query{View: "counted", Kind: "total", Selection: []model.Term{is("protocol", "6", "17")}, Time: old})
	if late.Total.In != nil || late.Info.Coverage.Status != "none" {
		t.Errorf("a day that was removed early shows the few records that came late: %+v", late)
	}
	a := ask(t, querier(p, s), model.Query{View: "outside", Kind: "total", Time: lastHours(6)})
	if a.Total.In == nil || *a.Total.In != 0 || a.Info.Coverage.Status != "complete" || !a.Info.From.Equal(lastHours(6).From) {
		t.Errorf("nothing was seen outside: %+v", a)
	}
	page, err := querier(p, s).Flows(t.Context(), operator, model.FlowQuery{View: "all", Time: old})
	if err != nil || len(page.Items) != 0 {
		t.Errorf("%+v %v", page, err)
	}
}

// TestHostsOfTwoSites ranks the hosts of a selection from host_5m, where a flow between two hosts has two rows.
func TestHostsOfTwoSites(t *testing.T) {
	p, s := database(t), settings()
	list := talks(s, 700, 5*time.Hour, 25)
	store(t, p, counted(list))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	when := lastHours(6)
	for _, c := range []choice{{terms: []model.Term{is("site", "101", "102")}, anchor: atSite(s01, s02)}, {terms: []model.Term{is("site", "201")}, anchor: atSite(dc1)}, {terms: []model.Term{is("near.region", "101"), is("far.site", "102")}, near: atSite(s01, s02), far: atSite(s02)}} {
		want := map[string]uint64{}
		for _, x := range list {
			if out, shown := c.direction(x); shown {
				near := x.dst
				if out {
					near = x.src
				}
				want[near.addr.String()] += x.within(when.From.UnixMilli(), when.To.UnixMilli()).Bytes
			}
		}
		a := ask(t, querier(p, s), model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near.host"}, Selection: c.terms, Limit: 100, Time: when})
		for _, r := range a.Rows {
			if got := both(r); got[0]+got[1] != want[r.Key[0].Id] {
				t.Errorf("%+v: %s has %v, want %d", c.terms, r.Key[0].Id, got, want[r.Key[0].Id])
			}
		}
		if len(a.Rows) != len(want) || a.Info.Resolution != "5-minutes" || both(a.Rest.Row) != [2]uint64{} {
			t.Errorf("%+v: %d hosts of %d from %s, rest %v", c.terms, len(a.Rows), len(want), a.Info.Resolution, both(a.Rest.Row))
		}
	}
}

// TestPlan holds what is read for a period against what the tables still keep.
func TestPlan(t *testing.T) {
	day := func(n int) int64 { return time.Date(2026, 12, n, 0, 0, 0, 0, time.UTC).UnixMilli() }
	all := &kept{since: map[string]int64{}}
	expired := &kept{since: map[string]int64{"flow": day(16), "site_pair_1m": day(1), "range_pair_5m": day(1)}}
	moment := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, time.UTC) }
	november := time.Date(2026, 11, 20, 10, 17, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		family   family
		kept     *kept
		from, to time.Time
		wantFrom time.Time
		wantTo   time.Time
		tables   string
		note     string
	}{
		"minutes up to 6 hours":              {sitePairs, all, moment(26, 8, 0), moment(26, 14, 0), moment(26, 8, 0), moment(26, 14, 0), "site_pair_1m", ""},
		"hours beyond 3 days, with ends":     {sitePairs, all, moment(20, 8, 17), moment(26, 14, 5), moment(20, 8, 17), moment(26, 14, 5), "site_pair_1m site_pair_1h", ""},
		"5 minutes take ends from records":   {rangePairs, all, moment(26, 8, 2), moment(26, 9, 1), moment(26, 8, 2), moment(26, 9, 1), "flow range_pair_5m", ""},
		"whole steps when the ends are gone": {sitePairs, expired, november, moment(26, 14, 5), time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC), moment(26, 14, 5), "site_pair_1m site_pair_1h", ""},
		"short and long ago":                 {rangePairs, expired, november, november.Add(3 * time.Minute), time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC), time.Date(2026, 11, 20, 11, 0, 0, 0, time.UTC), "range_pair_1h", ""},
		"records that have expired":          {records, expired, moment(10, 8, 0), moment(18, 8, 0), moment(16, 0, 0), moment(18, 8, 0), "flow", "kept only since December 16, 00:00"},
	} {
		t.Run(name, func(t *testing.T) {
			q := &question{ix: newIndex(settings()), family: c.family, zone: time.UTC}
			p := q.plan(c.kept, c.from, c.to)
			var tables []string
			covered := int64(0)
			for _, x := range p.pieces {
				tables = append(tables, x.t.name)
				for _, s := range x.spans {
					covered += s.to - s.from
				}
			}
			if got := strings.Join(tables, " "); got != c.tables || p.from != c.wantFrom.UnixMilli() || p.to != c.wantTo.UnixMilli() || covered != p.to-p.from {
				t.Errorf("%s from %v to %v, %d of %d ms", got, time.UnixMilli(p.from).UTC(), time.UnixMilli(p.to).UTC(), covered, p.to-p.from)
			}
			if !strings.Contains(strings.Join(p.notes, " "), c.note) {
				t.Errorf("notes %q", p.notes)
			}
		})
	}
}

// TestANewRangeInAList: the page of a published list has the total of its row, also when a known range inside it is new.
func TestANewRangeInAList(t *testing.T) {
	p, s := database(t), settings()
	before := settings()
	s.Ranges = append(s.Ranges, model.Range{Number: 1023, Prefix: prefix("203.0.113.4/30"), Parent: model.RangeInternet, Since: at(13, 0), Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet, Label: contractors},
		model.Range{Number: 1024, Prefix: prefix("203.0.113.128/25"), Parent: model.RangeInternet, Since: at(13, 0), Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet})
	store(t, p, counted([]talk{between(before, "198.18.1.10", "203.0.113.5", at(12, 30), 1000), between(before, "198.18.1.10", "203.0.113.9", at(12, 30), 7), between(s, "198.18.1.10", "203.0.113.5", at(14, 30), 500),
		between(before, "198.18.1.10", "203.0.113.200", at(12, 30), 90), between(before, "198.18.1.10", "203.0.113.99", at(12, 30), 3)}))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	when := model.TimeRange{From: at(12, 0), To: at(15, 0)}
	want := map[string]uint64{"1301": 7, "1023": 1500, "1024": 90, "1": 3}
	rows := ask(t, q, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"far.range"}, Time: when}).Rows
	if len(rows) != len(want) {
		t.Errorf("%+v", rows)
	}
	for _, r := range rows {
		id := r.Key[0].Id
		page := ask(t, q, model.Query{View: "counted", Kind: "total", Selection: []model.Term{is("far.range", id)}, Time: when})
		if number(r.Out) != want[id] || number(page.Total.Out) != want[id] {
			t.Errorf("range %s has %d in its row and %d on its page, want %d", id, number(r.Out), number(page.Total.Out), want[id])
		}
	}
}

// TestVeryManyRanges: with as many ranges as an import may have, each with a label and an organization, a question about both
// stays inside the memory of one question.
func TestVeryManyRanges(t *testing.T) {
	p, s := database(t), settings()
	for i := range uint32(200_000) {
		a := netip.AddrFrom4([4]byte{100, byte(64 + i>>13), byte(i >> 5), byte(i << 3)})
		s.Ranges = append(s.Ranges, model.Range{Number: 10_000 + i, Prefix: netip.PrefixFrom(a, 29), Parent: model.RangeUnassigned, Since: begin.AddDate(-1, 0, 0), Site: s01, Scope: model.ScopePrivate, Class: model.ClassInternal, Organization: field, Label: contractors})
	}
	store(t, p, counted([]talk{between(s, "198.18.1.10", "198.18.200.5", at(12, 30), 1000), between(s, "100.64.0.9", "198.18.200.5", at(12, 30), 70)}))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	selection := []model.Term{is("label", "101"), is("organization", "101")}
	a := ask(t, querier(p, s), model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near.label", "near.organization"}, Selection: selection, Time: lastHours(3), Compare: apitypes.Compare{With: "previous"}})
	if len(a.Rows) != 1 || a.Rows[0].Key[0].Name != "Contractors" || number(a.Rows[0].Out) != 70 {
		t.Errorf("%+v", a.Rows)
	}
	page, err := querier(p, s).Flows(t.Context(), operator, model.FlowQuery{View: "counted", Selection: selection, Time: lastHours(3)})
	if err != nil || len(page.Items) != 1 {
		t.Errorf("%+v %v", page, err)
	}
}
