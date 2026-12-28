package query

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
)

// investigated has three ranges on the Internet: a threat range with a label and an organization of its own, one that only the
// watch list names, and one like the first that is no threat. 5000, 700 and 300 bytes go to them.
func investigated(t *testing.T) (*Querier, *model.Settings) {
	p, s := database(t), settings()
	for i, x := range []struct {
		prefix string
		class  model.Class
		own    uint32
	}{{"203.0.113.64/27", model.ClassThreat, 150}, {"203.0.113.96/27", model.ClassThreat, 0}, {"203.0.113.128/27", 0, 151}} {
		s.Ranges = append(s.Ranges, model.Range{Number: uint32(1777 + i), Prefix: prefix(x.prefix), Parent: model.RangeInternet, Since: begin.AddDate(-1, 0, 0), Site: model.SiteOutside, Scope: model.ScopeInternet, Class: x.class | model.ClassInternet, Organization: x.own, Label: x.own, WatchOnly: x.class != 0 && x.own == 0})
	}
	s.Labels = append(s.Labels, model.Label{ID: 150, Name: "Case 7", Slug: "case-7"}, model.Label{ID: 151, Name: "Shop", Slug: "shop"})
	s.Organizations = append(s.Organizations, model.Organization{ID: 150, Code: "case7", Name: "Case 7"}, model.Organization{ID: 151, Code: "shop", Name: "Shop"})
	s.Groups = []model.Group{{ID: 170, Name: "Bad places", Slug: "bad", Order: 1, Includes: model.Members{Classes: model.ClassThreat}}, {ID: 171, Name: "Labeled", Slug: "labeled", Order: 2, Includes: model.Members{Labels: []uint32{150}}}}
	store(t, p, counted([]talk{between(s, "198.18.1.10", "203.0.113.70", at(13, 0), 5000), between(s, "198.18.1.10", "203.0.113.100", at(13, 0), 700), between(s, "198.18.1.10", "203.0.113.130", at(13, 0), 300)}))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	threat, internet, fn, org := model.ClassThreat, model.ClassInternet, "servers", "case7"
	return querier(p, s, func(o *Options) {
		o.Directory = fake.Directory{Rows: []model.SourceRange{{Source: "Watch list", Prefix: prefix("203.0.113.64/27"), Class: &threat, Tags: map[string]string{"reason": "ticket-1234"}},
			{Source: "CSV", Prefix: prefix("203.0.113.64/27"), Class: &internet, Function: &fn, Organization: &org}, {Source: "Watch list", Prefix: prefix("203.0.113.96/27"), Class: &threat}}}
	}), s
}

// TestNothingTellsAReader: a read-only account gets the total of an operator for every label, organization and group. A range
// that only the watch list names shows as the one around it, and any other one as if it were not watched (D-32).
func TestNothingTellsAReader(t *testing.T) {
	q, _ := investigated(t)
	ask := func(v model.Viewer, in model.Query) *model.Answer {
		t.Helper()
		in.View, in.Time = "counted", lastHours(6)
		a, err := q.Query(t.Context(), v, in)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	labels := "Case 7 5000, Shop 300, "
	for field, want := range map[string][2]string{"far.label": {labels + "No label 700, ", labels + "No label 700, "}, "far.organization": {labels + "No organization 700, ", labels + "No organization 700, "},
		"far.range": {"203.0.113.64/27 5000, 203.0.113.128/27 300, 203.0.113.96/27 700, ", "203.0.113.64/27 5000, 203.0.113.128/27 300, Internet 700, "},
		"far.group": {"Bad places 5700, Not grouped 300, ", "Labeled 5000, Not grouped 1000, "}, "far.class": {"threat 5700, internet 300, ", "internet 6000, "}} {
		for i, v := range []model.Viewer{operator, reader} {
			for _, by := range [][]string{{field}, {field, "protocol"}} { // from the summary, and from the records
				a := ask(v, model.Query{Kind: "ranking", GroupBy: by})
				var got []string
				for _, r := range a.Rows {
					got = append(got, r.Key[0].Name+" "+itoa(number(r.Out))+", ")
					again := ask(v, model.Query{Kind: "total", Selection: []model.Term{is(field, r.Key[0].Id)}})
					if number(again.Total.Out) != number(r.Out) && field != "far.class" { // an address has several classes
						t.Errorf("%s selects %s of %s: %v", v.Role, r.Key[0].Name, field, both(again.Total))
					}
				}
				for _, part := range strings.SplitAfter(want[i], ", ") {
					if part != "" && !slices.Contains(got, part) {
						t.Errorf("%s by %v from %s: %q lacks %q", v.Role, by, a.Info.Resolution, got, part)
					}
				}
				if len(got) != strings.Count(want[i], ", ") {
					t.Errorf("%s by %v: %q", v.Role, by, got)
				}
			}
		}
	}
	for _, x := range []model.Term{is("label", "150"), is("organization", "150"), is("far.group", "171")} {
		open, closed := ask(operator, model.Query{Kind: "total", Selection: []model.Term{x}}), ask(reader, model.Query{Kind: "total", Selection: []model.Term{x}})
		if both(open.Total) != both(closed.Total) || number(open.Total.In)+number(open.Total.Out) != 5000 {
			t.Errorf("by %s an operator finds %v, a reader %v", x.Field, both(open.Total), both(closed.Total))
		}
	}
	watched, plain := ask(reader, model.Query{Kind: "total", Selection: []model.Term{is("address", "203.0.113.96/27")}}), ask(reader, model.Query{Kind: "total", Selection: []model.Term{is("address", "203.0.113.192/27")}})
	if watched.Info.Resolution != plain.Info.Resolution || both(watched.Total) != [2]uint64{700, 0} {
		t.Errorf("a threat range answers from %s, and any prefix from %s: %v", watched.Info.Resolution, plain.Info.Resolution, both(watched.Total))
	}
	for text, known := range map[string]bool{"range:203.0.113.64/27": true, "range:203.0.113.128/27": true, "range:203.0.113.96/27": false, "range:203.0.113.192/27": false} {
		if p, err := q.Parse(t.Context(), reader, text); err != nil || (len(p.Mistakes) == 0) != known || known && p.Chips[0].Restricted {
			t.Errorf("%s: %+v %v", text, p, err)
		}
	}
}

// TestAWatchThatEnded: the flows of a range that was watched have its number for good. A reader sees the range around it still.
func TestAWatchThatEnded(t *testing.T) {
	q, s := investigated(t)
	ended := *s
	ended.Ranges = slices.Clone(s.Ranges)
	for i := range 2 {
		r := &ended.Ranges[len(ended.Ranges)-3+i]
		r.Ended, r.Class = new(at(14, 0)), model.ClassInternet // as internal/ranges.Finish leaves it
	}
	q = querier(q.o.Pool, &ended)
	in := model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"far.range"}, Time: lastHours(6)}
	a, err := q.Query(t.Context(), reader, in)
	if err != nil || len(a.Rows) != 3 || a.Rows[1].Key[0].Name != "Internet" || number(a.Rows[1].Out) != 700 {
		t.Errorf("%+v %v", a, err)
	}
	page, err := q.Flows(t.Context(), reader, model.FlowQuery{View: "counted", Search: "203.0.113.100", Time: in.Time})
	if err != nil || len(page.Items) != 1 || page.Items[0].Dst.Range.Name != "Internet" {
		t.Errorf("%+v %v", page, err)
	}
	if _, err := q.Query(t.Context(), reader, model.Query{View: "counted", Kind: "total", Selection: []model.Term{is("range", "1778")}, Time: in.Time}); problem(err).Code != "unknown_name" {
		t.Errorf("a reader asks for it by its number: %v", err)
	}
	if a, err := q.Query(t.Context(), reader, model.Query{View: "counted", Kind: "total", Selection: []model.Term{is("range", "1777")}, Time: in.Time}); err != nil || number(a.Total.In)+number(a.Total.Out) != 5000 {
		t.Errorf("a range of another source has ended: %+v %v", a, err)
	}
	if a := ask(t, q, in); a.Rows[1].Key[0].Name != "203.0.113.96/27" || a.Rows[1].Key[0].Detail != "(ended)" {
		t.Errorf("an operator sees %+v", a.Rows)
	}
}

// TestTheAddressPageOfAReader has no word of a threat range, and none of its source. What it says of one that is known from
// elsewhere fits together.
func TestTheAddressPageOfAReader(t *testing.T) {
	q, _ := investigated(t)
	a, err := q.ExplainAddress(t.Context(), reader, ip("203.0.113.100"))
	if err != nil || a.Range.Name != "Internet" || a.Class != "internet" || a.Label.Name != "" || a.Organization.Name != "" || len(a.Ranges) != 0 || len(a.Groups) != 0 || len(a.Facts) != 0 {
		t.Errorf("%+v %v", a, err)
	}
	a, err = q.ExplainAddress(t.Context(), reader, ip("203.0.113.70"))
	if err != nil || a.Range.Name != "203.0.113.64/27" || a.Class != "internet" || a.Label.Name != "Case 7" || a.Organization.Name != "Case 7" || !slices.Equal(a.Ranges, []string{"203.0.113.64/27"}) || len(a.Groups) != 1 {
		t.Errorf("%+v %v", a, err)
	}
	if text := fmt.Sprint(a.Facts); !strings.Contains(text, "servers") || strings.Contains(text, "threat") || strings.Contains(text, "ticket") || strings.Contains(text, "Watch list") {
		t.Errorf("the facts are %s", text)
	}
	a, err = q.ExplainAddress(t.Context(), operator, ip("203.0.113.70"))
	if err != nil || a.Class != "threat" || len(a.Groups) != 2 || !strings.Contains(fmt.Sprint(a.Facts), "Watch list") {
		t.Errorf("%+v %v", a, err)
	}
}

// TestShown: a watched range inside a provider's list shows as that list, as if the range were not there.
func TestShown(t *testing.T) {
	s := settings()
	watched := func(n, parent uint32, p string) { // with the facts of what is around it, as internal/ranges makes it
		r := model.Range{Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet}
		for _, x := range s.Ranges {
			if x.Number == parent {
				r = x
			}
		}
		if parent == model.RangeUnassigned {
			r = model.Range{Site: model.SiteUnknown, Scope: model.ScopePrivate, Class: model.ClassInternal}
		}
		r.Number, r.Prefix, r.Parent, r.Since, r.Class, r.WatchOnly = n, prefix(p), parent, begin, r.Class|model.ClassWatched, true
		s.Ranges = append(s.Ranges, r)
	}
	watched(1700, model.RangeInternet, "203.0.113.8/29")
	watched(1701, model.RangeInternet, "203.0.113.64/27")
	watched(1702, 1701, "203.0.113.64/28")
	watched(1703, rangeS01, "198.18.1.8/29")
	watched(1704, model.RangeUnassigned, "10.1.1.0/24")
	watched(1705, rangeS01, "198.18.1.16/29")
	s.Ranges[len(s.Ranges)-1].WatchOnly = false // another source names it
	ix := newIndex(s)
	for n, want := range map[uint32]uint32{1700: microsoft, 1701: model.RangeInternet, 1702: model.RangeInternet, 1703: rangeS01, 1704: model.RangeUnassigned, 1705: 1705, rangeS01: rangeS01, microsoft: microsoft, model.RangeInternet: model.RangeInternet} {
		if got := ix.shown(n); got != want {
			t.Errorf("range %d shows as %d, want %d", n, got, want)
		}
	}
}

// TestRestrictedChips: a chip says that it names a watched or threat range, however it was typed. A reader learns nothing.
func TestRestrictedChips(t *testing.T) {
	q := offline(func(s *model.Settings) {
		s.Ranges[1].Class |= model.ClassThreat
		s.Ranges = append(s.Ranges, model.Range{Number: 1700, Prefix: netip.MustParsePrefix("203.0.113.9/32"), Class: model.ClassWatched})
		s.Groups = append(s.Groups, model.Group{ID: 170, Name: "Bad places", Slug: "bad", Includes: model.Members{Classes: model.ClassThreat}})
	})
	for text, want := range map[string]bool{"threat": true, "range:198.18.1.128/25": true, "198.18.1.128/25": true, "group:bad": true, "198.18.1.0/24": false, "198.18.1.200": false, "203.0.113.9": true, "host:203.0.113.9": true, "far.address:203.0.113.9": true, "203.0.113.8": false, "group:internet": false, "extranet": false} {
		p, err := q.Parse(t.Context(), operator, text)
		if err != nil || len(p.Chips) != 1 || p.Chips[0].Restricted != want {
			t.Errorf("%s: %+v %v", text, p, err)
		}
	}
	if p, err := q.Parse(t.Context(), reader, "198.18.1.128/25"); err != nil || p.Chips[0].Restricted {
		t.Errorf("a reader learns of the range: %+v %v", p, err)
	}
}
