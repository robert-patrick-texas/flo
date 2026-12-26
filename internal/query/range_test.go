package query

import (
	"net/netip"
	"strings"
	"testing"
	"time"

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
	if both(a.Total) != [2]uint64{want.In.Bytes, want.Out.Bytes} || want.Out.Bytes == 0 {
		t.Errorf("%v from %s, want %+v", both(a.Total), a.Info.Resolution, want)
	}
	rows := ask(t, querier(p, s), model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near.label"}, Time: when})
	for _, r := range rows.Rows {
		if r.Key[0].Id == "102" && r.Key[0].Name != "Printers" {
			t.Errorf("%+v", r.Key)
		}
	}
	// The day before is gone from the records: their partition has expired.
	if err := chdb.Exec(t.Context(), p, "ALTER TABLE flow DROP PARTITION 20261225"); err != nil {
		t.Fatal(err)
	}
	today := label.truth(list, at(0, 0).UnixMilli(), when.To.UnixMilli())
	a = ask(t, querier(p, s), in)
	lost := uint64(0) // records that began before midnight are gone too
	for _, x := range list {
		if out, shown := label.direction(x); shown && out && x.from < at(0, 0).UnixMilli() {
			lost += x.within(at(0, 0).UnixMilli(), when.To.UnixMilli()).Bytes
		}
	}
	if number(a.Total.Out) != today.Out.Bytes-lost || !strings.Contains(strings.Join(a.Info.Coverage.Notes, " "), "are counted in the range around each new range") {
		t.Errorf("out is %v, want %d less %d. Notes %q", *a.Total.Out, today.Out.Bytes, lost, a.Info.Coverage.Notes)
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
