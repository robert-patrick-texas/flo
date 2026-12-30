package security

import (
	"slices"
	"strconv"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// judge says whether the firewall stopped a contact. It is an inference from who saw it. "Nobody outside saw it" counts only when the
// routers outside missed nothing at that time: one that is silent looks the same as a block. A contact that goes on has the verdict of
// all but its last minutes, and says so.
type judge struct {
	part     bool // of query.Touches
	strict   bool // the last minutes must be known too: an alert keeps its words
	now      time.Time
	site     map[uint32]uint32   // of a router
	names    map[uint32]string   // of the routers
	codes    map[uint32]string   // of the sites
	outside  map[uint32][]uint32 // the routers outside the firewall, by site
	firewall map[uint32][]uint32 // those inside it that face it, by site
	whole    map[uint32][]query.Run
	late     map[uint32]time.Duration // how much longer than others a router takes to report
}

// A retired router sends nothing again: to wait for it would leave every later contact without a verdict.
func newJudge(s *model.Settings, part bool, now time.Time) *judge {
	j := &judge{part: part, now: now, site: map[uint32]uint32{}, names: map[uint32]string{}, codes: map[uint32]string{}, outside: map[uint32][]uint32{}, firewall: map[uint32][]uint32{}}
	for i := range s.Sites {
		j.codes[s.Sites[i].ID] = s.Sites[i].Code
	}
	at := map[uint32]uint32{} // the site of a router that is in use
	for i := range s.Routers {
		r := &s.Routers[i]
		j.names[r.ID] = r.Name
		if !r.Retired {
			at[r.ID] = r.Site
		}
		j.site[r.ID] = r.Site
	}
	for i := range s.Interfaces {
		x := &s.Interfaces[i]
		side := map[model.Role]map[uint32][]uint32{model.RoleOutside: j.outside, model.RoleFirewall: j.firewall}[x.Role]
		if site, known := at[x.Router]; known && side != nil && !slices.Contains(side[site], x.Router) {
			side[site] = append(side[site], x.Router)
		}
	}
	return j
}

// needs gives the routers whose silence would change a verdict.
func (j *judge) needs(list []query.Touch) (out []uint32) {
	for i := range list {
		others := j.outside
		if !list[i].Inside {
			others = j.firewall
		}
		for _, r := range list[i].Out.Routers {
			out = append(out, others[j.site[r]]...)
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

const (
	noFirewall = "The range is inside the enterprise, so no firewall has to stop it."
	both       = "Routers on both sides of the firewall saw it."
	lateNews   = " The last minutes are too new to tell."
	aPart      = "Some traffic with this address got through. The selection leaves out a part of it, so flo cannot tell whether this part did."
)

// out judges what a host sent to the range.
func (j *judge) out(t *query.Touch) (apitypes.ContactVerdict, string) {
	switch {
	case t.Far.Scope != "internet":
		return notKnown, noFirewall
	case !t.Inside && t.Out.Refused:
		gap, news := j.missed(j.firewall, "inside", &t.Out)
		if gap != "" {
			return notKnown, "Only refusals left. " + gap
		}
		return blocked, "Only refusals left, and no router inside saw them. The firewall itself refused what came from the address." + news
	case !t.Inside && t.Senders > 0:
		return through, both
	case !t.Inside:
		return through, "Routers outside the firewall saw it leave. No router inside saw which host sent it."
	case j.part && (t.Answered || t.OutOutside):
		return notKnown, aPart
	case t.Answered:
		return through, "The address answered, so the firewall let it through."
	case t.OutOutside && t.Senders <= 1:
		return through, both
	case t.OutOutside:
		return notKnown, strconv.FormatInt(t.Senders, 10) + " hosts sent to this address, and some of it left. The firewall translates the hosts, so flo cannot tell whose it was."
	case len(t.Out.Routers) == 0:
		return notKnown, "No router at a firewall saw it, so flo does not know where it went."
	}
	gap, news := j.missed(j.outside, "outside", &t.Out)
	if gap != "" {
		return notKnown, gap
	}
	return tried, "Only routers inside the firewall saw it, so the firewall stopped it. Look at the host." + news
}

// in judges what came from the range.
func (j *judge) in(t *query.Touch) (apitypes.ContactVerdict, string) {
	switch {
	case t.Far.Scope != "internet":
		return notKnown, noFirewall
	case t.Inside && !t.In.Refused:
		return through, "It came in through the firewall."
	case t.Inside && t.RefusedOutside && j.part:
		return notKnown, aPart
	case t.Inside && t.RefusedOutside && t.Senders > 1:
		return notKnown, "Only refusals came, and routers outside saw some too. " + strconv.FormatInt(t.Senders, 10) + " hosts sent to this address, so flo cannot tell whose they were."
	case t.Inside && t.RefusedOutside:
		return through, both
	case t.Inside: // only resets, and nobody outside saw them
		pair := *t // the routers outside must have been there for what the host sent, and for the refusals
		pair.Out.First, pair.Out.Last = model.Earlier(t.Out.First, t.In.First), model.Later(t.Out.Last, t.In.Last)
		if verdict, why := j.out(&pair); verdict != tried {
			return notKnown, "Only refusals came. " + why
		}
		_, news := j.missed(j.outside, "outside", &pair.Out)
		return blocked, "Only refusals came, and no router outside saw them. The firewall itself refused, in the name of the address." + news
	case t.InInside && j.part:
		return notKnown, aPart
	case t.InInside:
		return through, "It came in through the firewall, to a host that the selection leaves out."
	}
	gap, news := j.missed(j.firewall, "inside", &t.In)
	if gap != "" {
		return notKnown, gap
	}
	why := "Only routers outside the firewall saw it, so the firewall stopped it."
	if t.Hosts > 1 {
		why += " It went to " + strconv.FormatInt(t.Hosts, 10) + " addresses."
	}
	return blocked, why + news
}

// missed says in gap why the routers on the other side of the firewall may have missed a contact, or "". The sites are those where it came
// to the firewall. When only its last minutes are not sure yet, news says that.
func (j *judge) missed(others map[uint32][]uint32, side string, w *query.Way) (gap, news string) {
	if len(w.Routers) == 0 {
		return "flo does not know which firewall it came to.", ""
	}
	came := model.Known(j.now) // until then the minutes of all routers are stored
	for _, r := range w.Routers {
		list := others[j.site[r]]
		if len(list) == 0 {
			return "flo has no router " + side + " the firewall at " + j.code(j.site[r]) + ", so nobody can tell.", ""
		}
		for _, other := range list {
			wait := model.Settle + j.late[other] // after a packet, until its record has surely come
			needed := w.Last.Add(wait)
			switch {
			case !needed.After(j.now) && j.saw(other, w.First, needed): // no minute is newer than the flows that were read
			case w.First.Add(wait).After(came), j.strict && needed.After(came):
				return "It is too new to tell. Look again in some minutes.", ""
			case j.saw(other, w.First, came):
				news = lateNews
			default:
				return j.names[other] + " was silent or lost records at that time, or flo has no records of it from then. So it may have missed it.", ""
			}
		}
	}
	return "", news
}

func (j *judge) code(site uint32) string {
	if c := j.codes[site]; c != "" {
		return c
	}
	return "its site"
}

// saw says that a router missed nothing from the first packet on until then.
func (j *judge) saw(router uint32, first, until time.Time) bool {
	first = first.Truncate(time.Minute)
	return slices.ContainsFunc(j.whole[router], func(r query.Run) bool { return !r.From.After(first) && !r.To.Before(until) })
}
