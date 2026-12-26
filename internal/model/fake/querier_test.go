package fake

import (
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func TestTheStandInRefusesWhatTheRealOneRefuses(t *testing.T) {
	clock := new(model.TestClock)
	clock.Set(Start)
	q := Querier{S: Network(), Clock: clock}
	for name, in := range map[string]model.Query{
		"a field that is none":        {View: apitypes.QueryViewCounted, GroupBy: []string{"nonsense"}},
		"interfaces without a router": {View: apitypes.QueryViewInterface},
		"a name that is none":         {View: apitypes.QueryViewCounted, Search: "S999"},
	} {
		in.Kind, in.Time = apitypes.QueryKindTotal, model.TimeRange{Last: "1h"}
		if a, err := q.Query(t.Context(), model.Viewer{Role: model.ReadOnly}, in); err == nil {
			t.Errorf("%s: got %v", name, a)
		}
	}
}

// The stand-in keeps the promise of the real one: rows and rest add up to the total, and a point without
// data is nil.
func TestRowsAndRestAddUp(t *testing.T) {
	clock := new(model.TestClock)
	clock.Set(Start)
	q := Querier{S: Network(), Clock: clock, Gap: true}
	for _, in := range []model.Query{
		{Kind: apitypes.QueryKindRanking, GroupBy: []string{"near.site"}, Limit: 7},
		{Kind: apitypes.QueryKindRanking, GroupBy: []string{"near.site", "app"}, Limit: 20},
		{Kind: apitypes.QueryKindSeries, GroupBy: []string{"app"}},
		{Kind: apitypes.QueryKindCross, GroupBy: []string{"near.site", "far.site"}, Limit: 100},
		{Kind: apitypes.QueryKindTotal},
	} {
		in.View, in.Measure, in.Time = apitypes.QueryViewCounted, apitypes.MeasureBitsPerSecond, model.TimeRange{Last: "6h"}
		a, err := q.Query(t.Context(), model.Viewer{Role: model.Admin}, in)
		if err != nil {
			t.Fatal(err)
		}
		sum := *a.Rest.Row.In
		for _, r := range a.Rows {
			sum += *r.In
		}
		if len(in.GroupBy) > 0 && sum != *a.Total.In {
			t.Errorf("%s by %v: rows and rest are %v, the total is %v", in.Kind, in.GroupBy, sum, *a.Total.In)
		}
		if in.Kind == apitypes.QueryKindSeries {
			gap := len(a.Total.PointsIn) * 45 / 100
			if a.Total.PointsIn[gap] != nil || a.Total.PointsIn[0] == nil {
				t.Error("the gap is not nil, or all of it is")
			}
		}
	}
}
