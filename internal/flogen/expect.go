package flogen

import (
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// expect says what flo must report beside the numbers: the faults of the scenario, and the sites without a router.
func (r *Run) expect() []model.Expect {
	s, out := r.Scenario, []model.Expect{}
	for _, f := range s.Faults {
		kind := faultKinds[f.Kind]
		x := r.Network.routers[f.Router]
		from, to := s.From.Unix()+f.From, s.From.Unix()+f.end(s)
		if f.Kind == "template-change" {
			to = min(to, from+moment)
		}
		e := model.Expect{Kind: kind, Router: f.Router, Site: r.Network.codes[x.Site], From: time.Unix(from, 0).UTC(), To: time.Unix(to, 0).UTC(), Share: r.share(x, from, to)}
		if kind != "" || e.Share != nil {
			out = append(out, e)
		}
	}
	for _, x := range r.Network.Fields {
		if x.edge == nil {
			out = append(out, model.Expect{Site: x.Code, From: s.From, To: s.to(), Share: new(float64)})
		}
	}
	return out
}

// share is the coverage of the router's site for what it sends, as a mean over a time and over the routers that count. All
// faults of all of them are in it. nil: the total lacks nothing.
func (r *Run) share(x *Router, from, to int64) *float64 {
	var counting []*exporter
	for _, y := range r.Network.Routers {
		if y.Site == x.Site && slices.ContainsFunc(y.list, func(i *Interface) bool { return i.Role.Entry() }) && has(r.Scenario.Faults, "unregistered", y.Name) == nil {
			counting = append(counting, y.exp)
		}
	}
	if len(counting) == 0 {
		return new(float64)
	}
	sum, whole := 0.0, true
	for sec := from; sec < to; sec++ {
		for _, y := range counting {
			c := y.covers(sec)
			sum, whole = sum+c, whole && c == 1
		}
	}
	if whole {
		return nil // also when the router is one that flo does not know: nothing tells the site's coverage that one is missing
	}
	share := sum / float64(int64(len(counting))*(to-from))
	return &share
}
