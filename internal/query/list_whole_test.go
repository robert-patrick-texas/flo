package query

import (
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// A known range that lies whole inside a published list keeps its own number in the flows, and the summary outside knows only
// the numbers of lists.
func TestARangeInAListCounts(t *testing.T) {
	p, s := database(t), settings()
	s.Ranges = append(s.Ranges, model.Range{Number: 1099, Prefix: prefix("203.0.113.0/29"), Parent: model.RangeInternet, Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassExtranet})
	x := between(s, "198.18.1.10", "203.0.113.1", at(13, 0), 1000)
	x.dst.Facts, _ = newIndex(s).factsOf(x.dst.addr)
	seen := talkFlow(x)
	seen.Mark = model.Outside
	store(t, p, []model.Flow{talkFlow(x), seen})
	healthy(t, p, at(8, 0), at(15, 0), nil)
	list := itoa(uint32(microsoft))
	period := model.TimeRange{From: at(8, 0), To: at(14, 0)}
	for _, view := range []apitypes.QueryView{apitypes.QueryViewCounted, apitypes.QueryViewOutside} {
		a := ask(t, querier(p, s), model.Query{View: view, Kind: "total", Selection: []model.Term{is("far.provider", list)}, Time: period})
		if both(a.Total) != [2]uint64{0, 1000} {
			t.Errorf("%s: the page of the list shows %v, and 1000 went out to it", view, both(a.Total))
		}
		a = ask(t, querier(p, s), model.Query{View: view, Kind: "ranking", GroupBy: []string{"far.provider"}, Time: period})
		if len(a.Rows) != 1 || a.Rows[0].Key[0].Id != list || both(a.Rows[0]) != [2]uint64{0, 1000} {
			t.Errorf("%s: the ranking of the lists shows %+v, and 1000 went out to one of them", view, a.Rows)
		}
	}
}
