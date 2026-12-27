package security

import (
	"slices"
	"strconv"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// settle is how long after a packet its router has surely sent the record: the active timeout of a minute, and the way here.
const settle = 2 * time.Minute

// judge says whether the firewall stopped a contact. It is an inference from who saw it. "Nobody outside saw it" counts only when the
// routers outside missed nothing at that time: one that is silent looks the same as a block.
type judge struct {
	by       map[string]query.Passage
	now      time.Time
	site     map[uint32]uint32   // of a router
	names    map[uint32]string   // of the routers
	codes    map[uint32]string   // of the sites
	outside  map[uint32][]uint32 // the routers outside the firewall, by site
	firewall map[uint32][]uint32 // those inside it that face it, by site
	whole    map[uint32][]query.Run
}

func newJudge(s *model.Settings, by map[string]query.Passage, now time.Time) *judge {
	j := &judge{by: by, now: now, site: map[uint32]uint32{}, names: map[uint32]string{}, codes: map[uint32]string{}, outside: map[uint32][]uint32{}, firewall: map[uint32][]uint32{}}
	for i := range s.Sites {
		j.codes[s.Sites[i].ID] = s.Sites[i].Code
	}
	for i := range s.Routers {
		r := &s.Routers[i]
		j.names[r.ID] = r.Name
		j.site[r.ID] = r.Site
	}
	for i := range s.Interfaces {
		x := &s.Interfaces[i]
		at := map[model.Role]map[uint32][]uint32{model.RoleOutside: j.outside, model.RoleFirewall: j.firewall}[x.Role]
		if site, known := j.site[x.Router]; known && at != nil && !slices.Contains(at[site], x.Router) {
			at[site] = append(at[site], x.Router)
		}
	}
	return j
}

// needs gives the routers whose silence would change a verdict.
func (j *judge) needs(list []query.Touch) (out []uint32) {
	for i := range list {
		for _, r := range list[i].Out.Routers {
			out = append(out, j.outside[j.site[r]]...)
		}
		for _, r := range list[i].In.Routers {
			out = append(out, j.firewall[j.site[r]]...)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

const (
	blocked  = apitypes.ContactVerdictBlocked
	tried    = apitypes.ContactVerdictTried
	through  = apitypes.ContactVerdictThrough
	notKnown = apitypes.ContactVerdictNotKnown
)

const noFirewall = "The range is inside the enterprise, so no firewall has to stop it."

// out judges what a host sent to the range.
func (j *judge) out(t *query.Touch) (apitypes.ContactVerdict, string) {
	seen := j.by[t.Far.Address]
	switch {
	case t.Far.Scope != "internet":
		return notKnown, noFirewall
	case !t.Inside:
		return through, "Routers outside the firewall saw it leave. No router inside saw which host sent it."
	case t.Answered:
		return through, "The address answered, so the firewall let it through."
	case seen.OutOutside && seen.Senders <= 1:
		return through, "Routers on both sides of the firewall saw it."
	case seen.OutOutside:
		return notKnown, strconv.FormatInt(seen.Senders, 10) + " hosts sent to this address, and some of it left. The firewall translates the hosts, so flo cannot tell whose it was."
	case len(t.Out.Routers) == 0:
		return notKnown, "No router at a firewall saw it, so flo does not know where it went."
	}
	if gap := j.missed(j.outside, "outside", &t.Out); gap != "" {
		return notKnown, gap
	}
	return tried, "Only routers inside the firewall saw it, so the firewall stopped it. Look at the host."
}

// in judges what came from the range.
func (j *judge) in(t *query.Touch) (apitypes.ContactVerdict, string) {
	seen := j.by[t.Far.Address]
	switch {
	case t.Far.Scope != "internet":
		return notKnown, noFirewall
	case t.Inside && t.Answered:
		return through, "It came in through the firewall."
	case t.Inside && seen.InOutside:
		return through, "Routers on both sides of the firewall saw it."
	case t.Inside: // only resets, and nobody outside saw them
		if verdict, why := j.out(t); t.Out.Flows == 0 || verdict != tried {
			return notKnown, "Only refusals came. " + why
		}
		return blocked, "Only refusals came, and no router outside saw them. The firewall itself refused, in the name of the address."
	case seen.InInside:
		return through, "It came in through the firewall, to a host that the selection leaves out."
	}
	if gap := j.missed(j.firewall, "inside", &t.In); gap != "" {
		return notKnown, gap
	}
	why := "Only routers outside the firewall saw it, so the firewall stopped it."
	if t.Hosts > 1 {
		why += " It went to " + strconv.FormatInt(t.Hosts, 10) + " addresses."
	}
	return blocked, why
}

// missed says why the routers on the other side of the firewall may have missed a contact, or "". The sites are those where it came to the
// firewall.
func (j *judge) missed(others map[uint32][]uint32, side string, w *query.Way) string {
	if len(w.Routers) == 0 {
		return "flo does not know which firewall it came to."
	}
	for _, r := range w.Routers {
		list := others[j.site[r]]
		if len(list) == 0 {
			return "flo has no router " + side + " the firewall at " + j.code(j.site[r]) + ", so nobody can tell."
		}
		for _, other := range list {
			switch {
			case j.saw(other, w.First, w.Last):
			case w.Last.Add(settle).After(j.now):
				return "It is too new to tell. Look again in some minutes."
			default:
				return j.names[other] + " was silent or lost records at that time, so it may have missed it."
			}
		}
	}
	return ""
}

func (j *judge) code(site uint32) string {
	if c := j.codes[site]; c != "" {
		return c
	}
	return "its site"
}

// saw says that a router missed nothing from the first packet on until the record of the last one must have come.
func (j *judge) saw(router uint32, first, last time.Time) bool {
	first, last = first.Truncate(time.Minute), last.Add(settle)
	return slices.ContainsFunc(j.whole[router], func(r query.Run) bool { return !r.From.After(first) && !r.To.Before(last) })
}
