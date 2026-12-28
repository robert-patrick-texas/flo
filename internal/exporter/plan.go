package exporter

import (
	"net/netip"
	"time"

	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// plan is what the settings say, in the form that the work needs. Nobody changes it: new settings make a new one.
type plan struct {
	version uint32
	sites   []model.Site
	rules   *counting.Rules
	routers map[uint32]*model.Router
	senders map[netip.Addr]uint32 // the router that sends from an address
	ignored map[netip.Addr]bool
	periods map[uint32]map[uint32][]model.IndexPeriod // by router and index
}

func newPlan(s *model.Settings) *plan {
	p := &plan{version: s.Version, sites: s.Sites, rules: counting.New(s), routers: map[uint32]*model.Router{}, senders: map[netip.Addr]uint32{}, ignored: map[netip.Addr]bool{},
		periods: map[uint32]map[uint32][]model.IndexPeriod{}}
	for i := range s.Routers {
		if r := &s.Routers[i]; !r.Retired {
			p.routers[r.ID], p.senders[model.PlainAddress(r.Address)] = r, r.ID
			p.periods[r.ID] = map[uint32][]model.IndexPeriod{}
		}
	}
	for _, a := range s.Ignored {
		p.ignored[model.PlainAddress(a)] = true
	}
	for i := range s.Interfaces {
		f := &s.Interfaces[i]
		if p.routers[f.Router] == nil {
			continue
		}
		for _, x := range f.Indexes {
			p.periods[f.Router][x.Index] = append(p.periods[f.Router][x.Index], x)
		}
	}
	return p
}

func covers(periods []model.IndexPeriod, at time.Time) bool {
	for _, x := range periods {
		if !x.From.After(at) && (x.To == nil || at.Before(*x.To)) {
			return true
		}
	}
	return false
}

// knows says whether the settings name an interface of a router at a time.
func (p *plan) knows(router, index uint32, at int64) bool {
	return covers(p.periods[router][index], time.UnixMilli(at))
}
