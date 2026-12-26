package exporter

import (
	"net/netip"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// plan is what the settings say, in the form that the work needs. Nobody changes it: new settings make a new one.
type plan struct {
	version uint32
	sites   []model.Site
	kinds   map[uint32]model.SiteKind // by site
	routers map[uint32]*model.Router
	senders map[netip.Addr]uint32 // the router that sends from an address
	ignored map[netip.Addr]bool
	periods map[uint32]map[uint32][]model.IndexPeriod // by router and index
	entries map[uint32][]*model.Interface             // by router: where traffic enters the network
}

func sender(a netip.Addr) netip.Addr { return a.Unmap().WithZone("") }

func newPlan(s *model.Settings) *plan {
	p := &plan{version: s.Version, sites: s.Sites, kinds: map[uint32]model.SiteKind{}, routers: map[uint32]*model.Router{}, senders: map[netip.Addr]uint32{}, ignored: map[netip.Addr]bool{},
		periods: map[uint32]map[uint32][]model.IndexPeriod{}, entries: map[uint32][]*model.Interface{}}
	for i := range s.Routers {
		if r := &s.Routers[i]; !r.Retired {
			p.routers[r.ID], p.senders[sender(r.Address)] = r, r.ID
			p.periods[r.ID] = map[uint32][]model.IndexPeriod{}
		}
	}
	for _, x := range s.Sites {
		p.kinds[x.ID] = x.Kind
	}
	for _, a := range s.Ignored {
		p.ignored[sender(a)] = true
	}
	for i := range s.Interfaces {
		f := &s.Interfaces[i]
		if p.routers[f.Router] == nil {
			continue
		}
		for _, x := range f.Indexes {
			p.periods[f.Router][x.Index] = append(p.periods[f.Router][x.Index], x)
		}
		if f.Role.Entry() {
			p.entries[f.Router] = append(p.entries[f.Router], f)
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

// counting says whether a router counts traffic in a minute: it has an interface where traffic enters. One whose index
// nobody knows yet is there too: its records come without a role, and the coverage must say so. line says that one of them
// leads to the Internet.
func (p *plan) counting(router uint32, m int64) (counts, line bool) {
	for _, f := range p.entries[router] {
		if len(f.Indexes) == 0 || covers(f.Indexes, time.UnixMilli(m*minute)) || covers(f.Indexes, time.UnixMilli((m+1)*minute-1)) {
			counts, line = true, line || f.Role == model.RoleFirewall
		}
	}
	return counts, line
}
