package query

import (
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestTheTableOfAnAnswer: the question layer says which table a kept answer was read from. The tables are not kept equally long.
func TestTheTableOfAnAnswer(t *testing.T) {
	s := settings()
	s.Groups = append(s.Groups, model.Group{ID: 190, Name: "West sites", Slug: "west-sites", Order: 9, Includes: model.Members{Sites: []uint32{s01, s02}}})
	q := querier(nil, s)
	near := []model.Term{is("near.site", "101")}
	for _, x := range []struct {
		in   model.Query
		read apitypes.InfoResolution
		want string
	}{
		{model.Query{View: "counted", GroupBy: []string{"app"}, Selection: near}, "minute", "site_pair_1m"},
		{model.Query{View: "counted", GroupBy: []string{"near.region", "hour"}}, "hour", "site_pair_1h"},
		{model.Query{View: "counted", GroupBy: []string{"far.organization"}}, "hour", "range_pair_1h"},
		{model.Query{View: "counted", GroupBy: []string{"near.site"}, Selection: []model.Term{is("provider", itoa(microsoft))}}, "hour", "outside_1h"},
		{model.Query{View: "counted", GroupBy: []string{"near.site"}, Selection: []model.Term{is("as", "64501")}}, "hour", "outside_1h"},
		{model.Query{View: "counted", GroupBy: []string{"far.provider"}, Selection: []model.Term{is("far.scope", "internet")}}, "hour", "outside_1h"},
		{model.Query{View: "counted", GroupBy: []string{"app"}, Selection: []model.Term{is("group", "190")}}, "hour", "site_pair_1h"},
		{model.Query{View: "counted", GroupBy: []string{"near.host"}}, "5-minutes", "host_5m"},
		{model.Query{View: "interface", Selection: []model.Term{is("router", "301")}}, "minute", "interface_1m"},
		{model.Query{View: "outside", GroupBy: []string{"far.provider"}}, "hour", "outside_1h"},
		{model.Query{View: "counted", GroupBy: []string{"far.host"}}, "records", "flow"},
		{model.Query{View: "counted", Search: "label:contractors"}, "hour", "range_pair_1h"},
		{model.Query{}, "hour", "site_pair_1h"},                                                           // another route, which has no view
		{model.Query{View: "counted", Selection: []model.Term{is("site", "99999")}}, "hour", ""},          // it is not there any more
		{model.Query{View: "counted", GroupBy: []string{"near.host", "far.host"}}, "hour", ""},            // records alone can answer it
		{model.Query{View: "counted", Selection: []model.Term{is("near.site", "nothing")}}, "minute", ""}, // no number at all
	} {
		if got := q.tableOf(t.Context(), x.in, x.read); got != x.want {
			t.Errorf("%+v by %s: %q, want %q", x.in, x.read, got, x.want)
		}
	}
}

// TestSecret: what a page had selected can name what a read-only account must not know. A thing that is gone is no secret.
func TestSecret(t *testing.T) {
	s := settings()
	s.Ranges = append(s.Ranges, model.Range{Number: 1777, Prefix: prefix("203.0.113.9/32"), Class: model.ClassThreat, WatchOnly: true, Scope: model.ScopeInternet, Site: model.SiteOutside})
	s.Groups = append(s.Groups, model.Group{ID: 191, Name: "Suspects", Slug: "suspects", Order: 9, Includes: model.Members{Classes: model.ClassThreat}})
	q := querier(nil, s)
	for _, x := range []struct {
		name   string
		terms  []model.Term
		search string
		want   bool
	}{
		{"nothing", nil, "", false},
		{"a site", []model.Term{is("site", "101")}, "app:backup", false},
		{"a site that is gone", []model.Term{is("site", "99999")}, "", false},
		{"an ordinary range", []model.Term{is("range", itoa(rangeS01))}, "", false},
		{"an ordinary class", []model.Term{is("far.class", "internet")}, "", false},
		{"a range of the list", []model.Term{is("site", "101"), is("far.range", "1777")}, "", true},
		{"a class", []model.Term{is("class", "threat")}, "", true},
		{"a class that is typed", nil, "far.class:watched", true},
		{"a group", []model.Term{is("group", "191")}, "", true},
	} {
		if got := q.Secret(t.Context(), x.terms, x.search); got != x.want {
			t.Errorf("%s: %v", x.name, got)
		}
	}
}

// TestGone: the records of a day go, and the minutes stay. A chart that was read from the records then knows it.
func TestGone(t *testing.T) {
	p, s := database(t), settings()
	midnight := at(0, 0).AddDate(0, 0, -2)
	steady(t, p, s, midnight.Add(-3*time.Hour), midnight.Add(3*time.Hour), time.Minute)
	q := querier(p, s)
	was := model.Info{From: midnight.Add(-time.Hour), Resolution: "records"}
	later := model.Info{From: midnight.Add(time.Hour + time.Minute), Resolution: "records"}
	minutes := model.Info{From: was.From, Resolution: "minute"}
	reach := func() *Reach {
		t.Helper()
		q.mu.Lock()
		q.kept = nil // as two seconds later
		q.mu.Unlock()
		r, err := q.Reach(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	in := model.Query{View: "counted", GroupBy: []string{"near.host"}}
	if r := reach(); r.Gone(t.Context(), in, was) || r.Gone(t.Context(), in, later) || r.Gone(t.Context(), in, minutes) || r.Gone(t.Context(), in, model.Info{}) {
		t.Error("something is gone before anything went")
	}
	if err := chdb.Exec(t.Context(), p, "ALTER TABLE flow DROP PARTITION "+midnight.AddDate(0, 0, -1).Format("20060102")); err != nil {
		t.Fatal(err)
	}
	r := reach()
	if !r.Gone(t.Context(), in, was) || r.Gone(t.Context(), in, later) || r.Gone(t.Context(), in, minutes) || r.Gone(t.Context(), in, model.Info{}) {
		t.Errorf("gone: the day before %v, the day after %v, its minutes %v", r.Gone(t.Context(), in, was), r.Gone(t.Context(), in, later), r.Gone(t.Context(), in, minutes))
	}
}
