package ranges

import (
	"net/netip"
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// MergeRanges ranks what the sources say (docs/design/addresses.md). It gives one Range for each prefix, with codes already
// turned into numbers by names, and the values that lost. It has no clock: the caller leaves out the rows that have expired.
//
// A label, a group or a rule that names a prefix needs a range of its own there: give a row with only the prefix.
// It says nothing, so it changes no fact. A source that lists the networks of the enterprise says so with a
// site, a scope or the class internal. Public address space without one of these is outside, whatever organization,
// function or tags it has: a partner has them too.
//
// A site or an organization that flo does not have is left out, and the next source decides. It is in the
// conflicts, with "flo" as the winner: one wrong row in an outside system must not stop every other change. The range is
// still one of the enterprise, with a site that is not known.
//
// Number, Since, Parent and Label are still to be set: see Finish.
func MergeRanges(rows []model.SourceRange, names *model.Settings) ([]model.Range, []model.RangeConflict, error) {
	k := knownNames(names)
	var out []model.Range
	var conflicts []model.RangeConflict
	err := k.walk(rows, func(n *node, lost []loss) {
		out = append(out, k.complete(n))
		for _, l := range lost {
			if l.why >= smallerRange || l.loser.value == l.winner.value {
				continue
			}
			conflicts = append(conflicts, model.RangeConflict{Prefix: n.prefix, Field: l.field,
				Winner: l.winner.row.Source, WinnerValue: l.winner.value, Loser: l.loser.row.Source, LoserValue: l.loser.value,
				Masked: l.why == masked || l.why == cleared})
		}
	})
	if err != nil {
		return nil, nil, err
	}
	return out, conflicts, nil
}

// known turns the codes of sites and organizations into numbers. Upper and lower case are the same.
type known struct{ sites, organizations map[string]uint32 }

func knownNames(s *model.Settings) *known {
	k := &known{map[string]uint32{}, map[string]uint32{}}
	for _, x := range s.Sites {
		k.sites[strings.ToLower(x.Code)] = x.ID
	}
	for _, x := range s.Organizations {
		k.organizations[strings.ToLower(x.Code)] = x.ID
	}
	return k
}

// has says that flo has the site or the organization that a row names. nil has every one.
func (k *known) has(s said) bool {
	if k == nil || s.value == "" {
		return true
	}
	switch s.field {
	case fieldSite:
		return k.sites[strings.ToLower(s.value)] != 0
	case fieldOrganization:
		return k.organizations[strings.ToLower(s.value)] != 0
	}
	return true
}

// complete makes the range of a node, with a default for each fact that no source gives.
func (k *known) complete(n *node) model.Range {
	value := func(field string) string { return n.facts[field].value }
	r := model.Range{Prefix: n.prefix, Scope: n.scope(), Function: value(fieldFunction), Organization: k.organizations[strings.ToLower(value(fieldOrganization))]}
	switch site := k.sites[strings.ToLower(value(fieldSite))]; {
	case r.Scope == model.ScopeNone:
		r.Site = model.SiteNone
	case r.Scope.Outside():
		r.Site = model.SiteOutside // also when a source names a site: an outside address belongs to none
	case site != 0:
		r.Site = site
	default:
		r.Site = model.SiteUnknown
	}
	_ = r.Class.UnmarshalText([]byte(value(fieldClass))) // the text is from Class.String
	if r.ClassGiven = r.Class != 0; !r.ClassGiven {
		r.Class = model.ClassInternal
		if r.Scope.Outside() {
			r.Class = model.ClassInternet
		}
	}
	r.Class |= n.watched()
	for f, t := range n.facts {
		if key, isTag := strings.CutPrefix(f, fieldTag); isTag && t.value != "" {
			if r.Tags == nil {
				r.Tags = map[string]string{}
			}
			r.Tags[key] = t.value
		}
	}
	return r
}

// global6 is the address space of IPv6 that is routed on the Internet.
var global6 = Prefixes("2000::/3")

// scope gives what the sources say. Without that, private address space is private. A public range of the enterprise is
// translated at the firewall when it is IPv4, and passes it with its own addresses when it is IPv6: that is the rule
// there (docs/DECISIONS.md, D-75). Any other one is outside. Only that last word decides what the role firewall counts.
func (n *node) scope() (s model.Scope) {
	if within(noSiteSpace, n.prefix) {
		return model.ScopeNone
	}
	if text := n.facts[fieldScope].value; text != "" {
		_ = s.UnmarshalText([]byte(text)) // the text is from Scope.String
		return s
	}
	switch {
	case within(privateSpace, n.prefix):
		return model.ScopePrivate
	case n.enterprise && within(global6, n.prefix):
		return model.ScopeRegisteredRaw
	case n.enterprise:
		return model.ScopeRegistered
	}
	return model.ScopeInternet
}

// Finish completes merged ranges once each one has its number: Parent, Label, and the facts of those that have
// ended, which are those of the range that holds the prefix now. labels has the ranges of the labels that are not
// disabled.
func Finish(ranges []model.Range, labels map[netip.Prefix]uint32) {
	order := make([]*model.Range, len(ranges))
	for i := range ranges {
		order[i] = &ranges[i]
	}
	slices.SortStableFunc(order, func(a, b *model.Range) int {
		if c := comparePrefix(a.Prefix, b.Prefix); c != 0 {
			return c
		}
		return boolInt(a.Ended != nil) - boolInt(b.Ended != nil) // the one in force first: it holds the ended one
	})
	var around []*model.Range // in force, each inside the one before
	for _, r := range order {
		for len(around) > 0 && !Holds(around[len(around)-1].Prefix, r.Prefix) {
			around = around[:len(around)-1]
		}
		in := unlisted(r.Prefix)
		if len(around) > 0 {
			in = *around[len(around)-1]
		}
		r.Parent = in.Number
		if r.Ended != nil {
			r.Site, r.Scope, r.Class, r.ClassGiven, r.Organization, r.Label, r.Function, r.Tags = in.Site, in.Scope, in.Class, in.ClassGiven, in.Organization, in.Label, in.Function, in.Tags
			continue
		}
		if r.Label = labels[r.Prefix]; r.Label == 0 {
			r.Label = in.Label
		}
		around = append(around, r)
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// unlisted gives the facts of address space that no range holds.
func unlisted(p netip.Prefix) model.Range {
	e := internet
	switch {
	case within(noSiteSpace, p):
		e = nowhere
	case within(privateSpace, p):
		e = unassigned
	}
	return model.Range{Number: e.Range, Site: e.Site, Scope: e.Scope, Class: e.Class}
}
