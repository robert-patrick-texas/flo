package query

import (
	"testing"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// investigated has a threat range on the Internet with a label and an organization of its own, and 5000 bytes to it.
func investigated(t *testing.T) (*Querier, *model.Settings) {
	p, s := database(t), settings()
	s.Labels = append(s.Labels, model.Label{ID: 150, Name: "Case 7", Slug: "case-7"})
	s.Organizations = append(s.Organizations, model.Organization{ID: 150, Code: "case7", Name: "Case 7"})
	s.Ranges = append(s.Ranges, model.Range{Number: 1777, Prefix: prefix("203.0.113.64/27"), Parent: model.RangeInternet, Since: begin.AddDate(-1, 0, 0), Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassThreat | model.ClassInternet, Organization: 150, Label: 150})
	s.Groups = []model.Group{{ID: 170, Name: "Bad places", Slug: "bad", Order: 1, Includes: model.Members{Classes: model.ClassThreat}}, {ID: 171, Name: "Labeled", Slug: "labeled", Order: 2, Includes: model.Members{Labels: []uint32{150}}}}
	store(t, p, counted([]talk{between(s, "198.18.1.10", "203.0.113.70", at(13, 0), 5000)}))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	threat, internal, fn, org := model.ClassThreat, model.ClassInternal|model.ClassWatched, "command server", "case7"
	return querier(p, s, func(o *Options) {
		o.Directory = fake.Directory{Rows: []model.SourceRange{{Source: "Security", Prefix: prefix("203.0.113.64/27"), Class: &threat, Function: &fn, Organization: &org, Tags: map[string]string{"reason": "ticket-1234"}},
			{Source: "CSV", Prefix: prefix("203.0.113.0/24"), Class: &internal, Tags: map[string]string{"reason": "ticket-1235"}}}}
	}), s
}

// TestNothingTellsAReader: for a read-only account a threat range shows as the range around it, in every field that a
// range leads to, and nothing says that a prefix or a number is such a range.
func TestNothingTellsAReader(t *testing.T) {
	q, _ := investigated(t)
	ask := func(v model.Viewer, in model.Query) *model.Answer {
		in.View, in.Time = "counted", lastHours(6)
		a, err := q.Query(t.Context(), v, in)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	for field, want := range map[string][2]string{"far.label": {"Case 7", "No label"}, "far.organization": {"Case 7", "No organization"}, "far.range": {"203.0.113.64/27", "Internet"}, "far.group": {"Bad places", "Not grouped"}} {
		for i, v := range []model.Viewer{operator, reader} {
			for _, by := range [][]string{{field}, {field, "protocol"}} { // from the summary, and from the records
				a := ask(v, model.Query{Kind: "ranking", GroupBy: by})
				if len(a.Rows) != 1 || a.Rows[0].Key[0].Name != want[i] || both(a.Rows[0]) != [2]uint64{0, 5000} {
					t.Errorf("%s by %v from %s: %+v, want %s", v.Role, by, a.Info.Resolution, a.Rows, want[i])
				}
				again := ask(v, model.Query{Kind: "total", Selection: []model.Term{is(field, a.Rows[0].Key[0].Id)}})
				if both(again.Total) != [2]uint64{0, 5000} {
					t.Errorf("%s selects %s of %s: %v", v.Role, a.Rows[0].Key[0].Name, field, both(again.Total))
				}
			}
		}
	}
	for _, x := range []model.Term{is("label", "150"), is("organization", "150"), is("far.group", "171")} {
		if a := ask(reader, model.Query{Kind: "total", Selection: []model.Term{x}}); both(a.Total) != [2]uint64{} {
			t.Errorf("a reader finds %v by %s", both(a.Total), x.Field)
		}
	}
	watched, plain := ask(reader, model.Query{Kind: "total", Selection: []model.Term{is("address", "203.0.113.64/27")}}), ask(reader, model.Query{Kind: "total", Selection: []model.Term{is("address", "203.0.113.96/27")}})
	if watched.Info.Resolution != plain.Info.Resolution || both(watched.Total) != [2]uint64{5000, 0} {
		t.Errorf("a threat range answers from %s, and any prefix from %s", watched.Info.Resolution, plain.Info.Resolution)
	}
}

// TestTheAddressPageOfAReader has no word of a threat range, and none of its source.
func TestTheAddressPageOfAReader(t *testing.T) {
	q, _ := investigated(t)
	a, err := q.ExplainAddress(t.Context(), reader, ip("203.0.113.70"))
	if err != nil || a.Range.Name != "Internet" || a.Class != "internet" || a.Label.Name != "" || a.Organization.Name != "" || len(a.Ranges) != 0 || len(a.Groups) != 0 {
		t.Errorf("%+v %v", a, err)
	}
	rows := ranges.Unwatched(q.o.Directory.(fake.Directory).Rows)
	if len(rows) != 1 || *rows[0].Class != model.ClassInternal || rows[0].Tags != nil {
		t.Errorf("the sources say %+v", rows)
	}
	a, err = q.ExplainAddress(t.Context(), operator, ip("203.0.113.70"))
	if err != nil || a.Range.Name != "203.0.113.64/27" || a.Label.Name != "Case 7" || len(a.Groups) != 2 {
		t.Errorf("%+v %v", a, err)
	}
}

// TestShown: a watched range inside a provider's list shows as that list, as if the range were not there.
func TestShown(t *testing.T) {
	s := settings()
	watched := func(n, parent uint32, p string) {
		s.Ranges = append(s.Ranges, model.Range{Number: n, Prefix: prefix(p), Parent: parent, Since: begin, Site: s01, Scope: model.ScopePrivate, Class: model.ClassWatched})
	}
	watched(1700, model.RangeInternet, "203.0.113.8/29")
	watched(1701, model.RangeInternet, "203.0.113.64/27")
	watched(1702, 1701, "203.0.113.64/28")
	watched(1703, rangeS01, "198.18.1.8/29")
	watched(1704, 0, "10.1.1.0/24")
	ix := newIndex(s)
	for n, want := range map[uint32]uint32{1700: microsoft, 1701: model.RangeInternet, 1702: model.RangeInternet, 1703: rangeS01, 1704: model.RangeUnassigned, rangeS01: rangeS01, microsoft: microsoft, model.RangeInternet: model.RangeInternet} {
		if got := ix.shown(n); got != want {
			t.Errorf("range %d shows as %d, want %d", n, got, want)
		}
	}
	// Nor does the coverage of an answer tell of it: a reader's label names the sites of the other ranges only.
	s.Ranges[len(s.Ranges)-2].Label = contractors
	s.Ranges[1].Label = 0
	for reader, want := range map[bool]int{true: 0, false: 1} {
		q := &question{ix: ix, reader: reader, terms: []term{{field: "label", ids: []uint32{contractors}, rank: 3}}}
		if got := q.sitesOf("near"); len(got) != want {
			t.Errorf("reader %v: the label names the sites %v", reader, got)
		}
	}
}

// TestRestrictedChips: a chip says that it names a watched or threat range, however it was typed. A reader learns nothing.
func TestRestrictedChips(t *testing.T) {
	q := offline(func(s *model.Settings) {
		s.Ranges[1].Class |= model.ClassThreat
		s.Groups = append(s.Groups, model.Group{ID: 170, Name: "Bad places", Slug: "bad", Includes: model.Members{Classes: model.ClassThreat}})
	})
	for text, want := range map[string]bool{"threat": true, "range:198.18.1.128/25": true, "198.18.1.128/25": true, "group:bad": true, "198.18.1.0/24": false, "198.18.1.200": false, "group:internet": false, "extranet": false} {
		p, err := q.Parse(t.Context(), operator, text)
		if err != nil || len(p.Chips) != 1 || p.Chips[0].Restricted != want {
			t.Errorf("%s: %+v %v", text, p, err)
		}
	}
	if p, err := q.Parse(t.Context(), reader, "198.18.1.128/25"); err != nil || p.Chips[0].Restricted {
		t.Errorf("a reader learns of the range: %+v %v", p, err)
	}
}
