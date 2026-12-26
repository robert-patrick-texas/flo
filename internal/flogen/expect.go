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
		e := model.Expect{Kind: kind, Router: f.Router, Site: r.Network.codes[x.Site], From: s.From.Add(time.Duration(f.From) * time.Second), To: s.to(), Share: r.share(&f, x)}
		if f.To > 0 {
			e.To = s.From.Add(time.Duration(f.To) * time.Second)
		}
		if f.Kind == "restart" || f.Kind == "template-change" {
			e.To = e.From.Add(time.Minute)
		}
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

// share is the coverage of the router's site for what it sends, while the fault lasts: the mean over its counting
// routers. nil: the fault takes nothing away.
func (r *Run) share(f *Fault, x *Router) *float64 {
	from, to := r.Scenario.From.Unix()+f.From, r.Scenario.From.Unix()+f.To
	if f.To == 0 {
		to = r.Scenario.to().Unix()
	}
	own := 0.0
	switch f.Kind {
	case "drop", "silent":
		own = x.exp.share(from, to)
	case "sampled":
		own = 1 / float64(f.Value)
	case "egress-only", "not-set", "unregistered":
	default:
		return nil
	}
	sum, n, counts := 0.0, 0, false
	for _, y := range r.Network.Routers {
		if y.Site != x.Site || !slices.ContainsFunc(y.list, func(i *Interface) bool { return i.Role.Entry() }) || has(r.Scenario.Faults, "unregistered", y.Name) != nil {
			continue
		}
		n++
		if y == x {
			sum, counts = sum+own, true
		} else {
			sum++
		}
	}
	if n > 0 && !counts {
		return nil // the other routers of the site do not know that one is missing
	}
	share := sum / float64(max(1, n))
	return &share
}
