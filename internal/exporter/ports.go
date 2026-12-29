package exporter

import (
	"cmp"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/decode"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// notMetered is how long an entry interface may send no record of traffic that did leave, before flo says that nothing
// counts it.
const notMetered = 10 * minute

// ports are the interfaces that the flows of a router name.
type ports struct {
	version uint32          // of the settings that seen belongs to
	seen    map[uint32]bool // looked up already
	strange map[uint32]bool // not in the settings, and reported
	uses    map[uint32]*use
}

// use is what the records of one interface say about its metering.
type use struct {
	Entry   bool  `json:"entry"`
	Arrived int64 `json:"arrived"` // the last record that the settings ask for: that of an arrival, as a rule
	Since   int64 `json:"since"`   // the first record from the other end of the router, since that: of traffic that came in here and left, as a rule
	Last    int64 `json:"last"`    // and the last one

	// Only at a router with an interface that is measured where its traffic leaves.
	Too   int64 `json:"too,omitempty"`   // the last record of an arrival at such an interface
	Sends int64 `json:"sends,omitempty"` // the first record of what hosts here send, since one of traffic that left by it
	Many  int   `json:"many,omitempty"`  // and how many there are
}

// news says whether an index is one that the settings do not have, and that nobody was told of. It looks once for each
// version of the settings.
func (p *ports) news(index, version uint32, known func() bool) bool {
	if p.seen == nil || p.version != version {
		p.version, p.seen = version, map[uint32]bool{}
	}
	if p.seen[index] || len(p.seen) >= maxNames {
		return false
	}
	p.seen[index] = true
	if known() {
		delete(p.strange, index)
		return false
	}
	if p.strange[index] || len(p.strange) >= maxNames {
		return false
	}
	if p.strange == nil {
		p.strange = map[uint32]bool{}
	}
	p.strange[index] = true
	return true
}

// use finds an interface. One too many is not kept.
func (p *ports) use(index uint32) *use {
	u := p.uses[index]
	if u == nil {
		u = new(use)
		if p.uses == nil {
			p.uses = map[uint32]*use{}
		}
		if len(p.uses) < maxNames {
			p.uses[index] = u
		}
	}
	return u
}

// asked notes a record that the settings ask for, and other one that they do not.
func (p *ports) asked(index uint32, at int64) {
	u := p.use(index)
	u.Arrived, u.Since, u.Last = max(u.Arrived, at), 0, 0
}

func (p *ports) other(index uint32, entry bool, at int64) {
	u := p.use(index)
	u.Entry, u.Last = entry, max(u.Last, at)
	if u.Since == 0 {
		u.Since = at
	}
}

// both notes what else shows whether the router measures both ends where it should.
func (p *ports) both(f *model.Flow, asked bool, at int64) {
	switch {
	case f.Leaving:
		if u := p.uses[f.OutIf]; u != nil {
			u.Sends, u.Many = 0, 0
		}
	case !asked:
		p.use(f.InIf).Too = at
	case f.InRole == model.RoleHosts:
		u := p.use(f.InIf)
		if u.Many++; u.Sends == 0 {
			u.Sends = at
		}
	}
}

// unmetered says whether traffic crossed the router in a minute without a record at the end that the settings ask for. now is in ms. What the
// other end has within a minute of the last such record is the same traffic: after it, the interface is only quiet.
func (p *ports) unmetered(m, now int64) bool {
	for _, u := range p.uses {
		if u.Entry && u.Since > 0 && u.Last-u.Arrived >= minute && now-u.Since >= notMetered && u.Since < (m+1)*minute && u.Last >= m*minute {
			return true
		}
	}
	return false
}

// compare finds the interfaces that a router does not measure as the settings say, though its records show what it does: those that are measured
// where their traffic leaves, and send records of the arrival too, and the LANs that send no records of what leaves by them. now is in ms.
func (r *Router) compare(p *plan, now int64) {
	var too, mute []*model.Interface
	for index, u := range r.ports.uses {
		if !p.leaving[r.id] {
			break
		}
		switch x := p.rules.Interface(r.id, index, now); {
		case x == nil:
		case x.Leaving() && u.Too > 0 && now-u.Too < notMetered:
			too = append(too, x)
		case !x.Leaving() && x.Role == model.RoleHosts && u.Many >= enough && u.Arrived-u.Sends >= notMetered:
			mute = append(mute, x)
		}
	}
	last := r.newest()
	for _, x := range []struct {
		now    []*model.Interface
		was    *[]uint32
		number decode.Lack
		words  string
	}{
		{too, &r.too, arrivesToo, ": what arrives there is measured where it leaves, and the router also reports it as it arrives. flo leaves those records out. Take the monitor with input off the interface, or say in flo that it is measured as traffic arrives."},
		{mute, &r.mute, muteLAN, ": the router reports what arrives there, and nothing that leaves by it. What comes in by the interfaces that are measured where it leaves, and goes there, is in no total: give this LAN a monitor with output too."},
	} {
		ids, names := numbersOf(x.now)
		if slices.Equal(ids, *x.was) {
			continue
		}
		*x.was = ids
		for _, d := range r.domains {
			d.News = true
		}
		if len(ids) > 0 {
			r.onceWith(last, now, x.number, format.Some(names, 3)+x.words)
		}
	}
}

// numbersOf gives the IDs of some interfaces, sorted, and their names in that order.
func numbersOf(list []*model.Interface) (ids []uint32, names []string) {
	slices.SortFunc(list, func(a, b *model.Interface) int { return cmp.Compare(a.ID, b.ID) })
	for _, x := range list {
		ids, names = append(ids, x.ID), append(names, x.Name)
	}
	return ids, names
}
