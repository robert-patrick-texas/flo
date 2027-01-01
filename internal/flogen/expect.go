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
		if f.Kind == "silent" && to-from < quiet {
			kind = ""
		}
		// Where another fault of the site begins or ends inside it, the share is another one: so each part has its own.
		for _, part := range r.parts(x.Site, from, to) {
			e := model.Expect{Kind: kind, Router: f.Router, Site: r.Network.codes[x.Site], From: time.Unix(part[0], 0).UTC(), To: time.Unix(part[1], 0).UTC(), Share: r.share(x.Site, part[0], part[1])}
			if kind != "" || e.Share != nil {
				out = append(out, e)
			}
			for _, other := range r.Network.Settings.Sites { // what it counts of other sites is missing there
				if share := r.share(other.ID, part[0], part[1]); r.Network.ways && other.ID != x.Site && r.Network.counts(x, other.ID) && share != nil {
					out = append(out, model.Expect{Site: other.Code, From: e.From, To: e.To, Share: share})
				}
			}
		}
	}
	for _, x := range s.Routers {
		if x.Active > nominalActive/1000*3/2 {
			out = append(out, model.Expect{Kind: model.EventSetting, Router: x.Name, Site: r.Network.codes[r.Network.routers[x.Name].Site], From: s.From, To: s.to()})
		}
	}
	for _, x := range r.Network.Fields {
		if x.edge == nil {
			out = append(out, model.Expect{Site: x.Code, From: s.From, To: s.to(), Share: new(float64)})
		}
	}
	return out
}

// parts cuts a time where a fault of a site begins or ends.
func (r *Run) parts(site uint32, from, to int64) (out [][2]int64) {
	edges := []int64{from, to}
	for _, f := range r.Scenario.Faults {
		for _, edge := range []int64{f.From, f.end(r.Scenario)} {
			if at := r.Scenario.From.Unix() + edge; r.Network.counts(r.Network.routers[f.Router], site) && at > from && at < to {
				edges = append(edges, at)
			}
		}
	}
	slices.Sort(edges)
	edges = slices.Compact(edges)
	for i := range edges[1:] {
		out = append(out, [2]int64{edges[i], edges[i+1]})
	}
	return out
}

// share is the coverage of a site for what it sends, as a mean over a time and over the routers that count. All
// faults of all of them are in it. nil: the total lacks nothing.
func (r *Run) share(site uint32, from, to int64) *float64 {
	var counting []*exporter
	for _, y := range r.Network.Routers {
		if r.Network.counts(y, site) && has(r.Scenario.Faults, "unregistered", y.Name) == nil {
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
