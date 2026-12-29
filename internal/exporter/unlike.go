package exporter

import (
	"cmp"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Here stands what shows that a router does not measure as the settings say, where they ask for records of leaving traffic (D-66).

// unlike are the interfaces that it is about, by their ID in the settings.
type unlike struct {
	Too   []uint32 // measured where their traffic leaves, and the router reports the arrival too
	Mute  []uint32 // LANs of which the router reports nothing that leaves by them
	Since int64    // ms: since when the first of Mute sends
	Blind bool     // the records do not say which direction they are of, so nobody can say more
}

func (u *unlike) same(x *unlike) bool {
	return slices.Equal(u.Too, x.Too) && slices.Equal(u.Mute, x.Mute) && u.Blind == x.Blind
}

// both notes what shows whether such a router measures both ends where it should.
func (r *Router) both(p *plan, c *counts, f *model.Flow, asked bool, at int64) {
	if p.rules.GoesOut(&f.Record) {
		c.Out++
	}
	switch {
	case f.Leaving:
		if u := r.ports.uses[f.OutIf]; u != nil {
			u.Sends, u.Many = 0, 0
		}
	case !asked:
		r.ports.use(f.InIf).Too = at
	case f.InRole == model.RoleHosts:
		u := r.ports.use(f.InIf)
		if u.Many++; u.Sends == 0 {
			u.Sends = at
		}
	}
}

// watch looks at each minute whether the router still measures as the settings say.
func (r *Router) watch(t *round) {
	if len(r.domains) > 0 {
		r.compare(t.plan, (t.minute+1)*minute)
		r.listen(t.minute)
	}
}

// listen looks for ten minutes without any record of what the Internet answers: those that end with the newest closed minute, and the two before
// that, because a packet can come late or wait for its template.
func (r *Router) listen(m int64) {
	of := func(m int64) (sent, left uint64) {
		for _, d := range r.domains {
			if c := d.Minutes[m]; c != nil {
				sent, left = sent+c.Out, left+c.Left
			}
		}
		return sent, left
	}
	for a := m - kept + 1; a+counting.AnswerTime <= m+1; a++ {
		if delete(r.deaf, a); counting.NoAnswers(a, of) {
			r.deaf[a] = true
		}
	}
}

// noAnswers says whether a minute is one of such ten.
func (r *Router) noAnswers(m int64) bool {
	for a := m - counting.AnswerTime + 1; a <= m; a++ {
		if r.deaf[a] {
			return true
		}
	}
	return false
}

// compare finds the interfaces that a router does not measure as the settings say, though its records show what it does. When these do not say which
// direction they are of, that comes first: then a monitor can be there, and look as if it were missing or one too many. now is in ms.
func (r *Router) compare(p *plan, now int64) {
	var too, mute []*model.Interface
	is := unlike{}
	for index, u := range r.ports.uses {
		if !p.leaving[r.id] {
			break
		}
		switch x := p.rules.Interface(r.id, index, now); {
		case x == nil:
		case x.Leaving() && u.Too > 0 && now-u.Too < notMetered:
			too = append(too, x)
		case !x.Leaving() && x.Role == model.RoleHosts && u.Many >= enough && u.Arrived-u.Sends >= notMetered:
			if mute = append(mute, x); is.Since == 0 || u.Sends < is.Since {
				is.Since = u.Sends
			}
		}
	}
	if is.Blind = len(too)+len(mute) > 0 && now-r.undirected < notMetered; is.Blind {
		too, mute, is.Since = nil, nil, 0
	}
	is.Too, is.Mute = numbersOf(too), numbersOf(mute)
	was := r.unlike
	if r.unlike = is; is.same(&was) {
		return
	}
	for _, d := range r.domains {
		d.News = true
	}
	last := r.newest()
	if is.Blind && !was.Blind {
		r.once(last, now, noDirection)
	}
	if len(too) > 0 && !slices.Equal(is.Too, was.Too) {
		r.onceWith(last, now, arrivesToo, namesOf(too)+": what arrives there is measured where it leaves, and the router also reports it as it arrives. flo leaves those records out. Take the monitor with input off the interface, or say in flo that it is measured as traffic arrives.")
	}
	if len(mute) > 0 && !slices.Equal(is.Mute, was.Mute) {
		r.onceWith(last, now, muteLAN, namesOf(mute)+": the router reports what arrives there, and nothing that leaves by it. What comes in by the interfaces that are measured where it leaves, and goes there, is in no total: give this LAN a monitor with output too.")
	}
}

// numbersOf sorts some interfaces by their ID, and gives those.
func numbersOf(list []*model.Interface) (ids []uint32) {
	slices.SortFunc(list, func(a, b *model.Interface) int { return cmp.Compare(a.ID, b.ID) })
	for _, x := range list {
		ids = append(ids, x.ID)
	}
	return ids
}

func namesOf(list []*model.Interface) string {
	var names []string
	for _, x := range list {
		names = append(names, x.Name)
	}
	return format.Some(names, 3)
}
