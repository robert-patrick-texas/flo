package query

import (
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestTheTableOfAnAnswer: which table a kept answer was read from follows from its question and its resolution.
func TestTheTableOfAnAnswer(t *testing.T) {
	near := []model.Term{is("near.site", "101")}
	for _, x := range []struct {
		in   model.Query
		read apitypes.InfoResolution
		want string
	}{
		{model.Query{View: "counted", GroupBy: []string{"app"}, Selection: near}, "minute", "site_pair_1m"},
		{model.Query{View: "counted", GroupBy: []string{"near.region", "hour"}}, "hour", "site_pair_1h"},
		{model.Query{View: "counted", GroupBy: []string{"far.organization"}}, "hour", "range_pair_1h"},
		{model.Query{View: "counted", Selection: []model.Term{is("group", "101")}}, "5-minutes", "range_pair_5m"},
		{model.Query{View: "interface", Selection: []model.Term{is("router", "301")}}, "minute", "interface_1m"},
		{model.Query{View: "outside", GroupBy: []string{"far.provider"}}, "hour", "outside_1h"},
		{model.Query{View: "counted", GroupBy: []string{"far.host"}}, "records", "flow"},
		{model.Query{View: "counted", Search: "label:contractors"}, "hour", "site_pair_1h"}, // a text can name anything
		{model.Query{}, "", "flow"},
	} {
		if got := tableOf(x.in, x.read).name; got != x.want {
			t.Errorf("%+v by %s: %s, want %s", x.in, x.read, got, x.want)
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
	if r := reach(); r.Gone(in, was) || r.Gone(in, later) || r.Gone(in, minutes) || r.Gone(in, model.Info{}) {
		t.Error("something is gone before anything went")
	}
	if err := chdb.Exec(t.Context(), p, "ALTER TABLE flow DROP PARTITION "+midnight.AddDate(0, 0, -1).Format("20060102")); err != nil {
		t.Fatal(err)
	}
	r := reach()
	if !r.Gone(in, was) || r.Gone(in, later) || r.Gone(in, minutes) || r.Gone(in, model.Info{}) {
		t.Errorf("gone: the day before %v, the day after %v, its minutes %v", r.Gone(in, was), r.Gone(in, later), r.Gone(in, minutes))
	}
}
