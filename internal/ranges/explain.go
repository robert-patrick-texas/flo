package ranges

import (
	"cmp"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// maxFacts is what the API lets an answer hold (AddressExplained.facts).
const maxFacts = 100

// ExplainRange is Explain without the settings, as model.ExplainRange describes. So it takes every site and organization as
// one that flo has.
func ExplainRange(rows []model.SourceRange, address netip.Addr) []apitypes.Fact {
	var all *known
	return all.explain(rows, address)
}

// Explain says which source gave each fact of an address, by the rules of MergeRanges. What decided comes first, then
// what lost. Values are the codes that the sources sent. What an overruling row masks is for admins only: for
// anyone else, give it Unmasked(rows), and for a read-only account Unwatched of that.
func Explain(rows []model.SourceRange, names *model.Settings, address netip.Addr) []apitypes.Fact {
	return knownNames(names).explain(rows, address)
}

func (k *known) explain(rows []model.SourceRange, address netip.Addr) []apitypes.Fact {
	address = address.Unmap()
	rows = slices.DeleteFunc(slices.Clone(rows), func(r model.SourceRange) bool { return !r.Prefix.Contains(address) })
	var smallest *node
	var losses []loss
	_ = k.walk(rows, func(n *node, lost []loss) { // no error: Contains refused every prefix that is not valid
		smallest, losses = n, append(losses, lost...)
	})
	if smallest == nil {
		return nil
	}
	own := &node{prefix: netip.PrefixFrom(address, address.BitLen()), facts: smallest.facts}
	losses = append(losses, own.enterPrivate(smallest)...) // it can be the first private address below the smallest range
	if site, s := smallest.facts[fieldSite], smallest.scope(); site.value != "" && (s == model.ScopeNone || s.Outside()) {
		losses = append(losses, loss{fieldSite, site, fact{value: s.String()}, noSite})
		delete(smallest.facts, fieldSite)
	}
	var won, lost []apitypes.Fact
	for _, f := range slices.SortedFunc(maps.Keys(smallest.facts), compareField) {
		won = append(won, tell(f, smallest.facts[f], true, whyWon(f, smallest.facts[f])))
	}
	for _, w := range smallest.watch {
		won = append(won, tell(fieldClass, w, true, "A watched or threat range is never overruled"))
	}
	slices.SortStableFunc(losses, func(a, b loss) int { return compareField(a.field, b.field) })
	for _, l := range losses {
		lost = append(lost, tell(l.field, l.loser, false, whyLost(l)))
	}
	all := append(won, lost...)
	return all[:min(len(all), maxFacts)]
}

// Unmasked leaves out what an overruling row masks. Only an admin may see that. The classes watched and threat stay, and the
// word none, which clears them: no row masks those, and an operator must find the source of a threat.
func Unmasked(rows []model.SourceRange) []model.SourceRange {
	var out []model.SourceRange
	for _, r := range rows {
		if slices.ContainsFunc(rows, func(by model.SourceRange) bool {
			return by.Overrule == "all" && beats(&by, &r) && holds(by.Prefix.Masked(), r.Prefix.Masked())
		}) {
			if r.Class == nil || *r.Class != 0 && !r.Class.Restricted() {
				continue
			}
			r = model.SourceRange{Source: r.Source, Rank: r.Rank, Prefix: r.Prefix, Class: new(*r.Class & watchClasses), Expires: r.Expires}
		}
		out = append(out, r)
	}
	return out
}

// Unwatched leaves out the rows of watched and threat ranges, which a read-only account may not see: the range alone can reveal
// an investigation. A row with another class too, such as a watched partner, stays without that class and without its
// tags, because a tag can hold the reason.
func Unwatched(rows []model.SourceRange) []model.SourceRange {
	var out []model.SourceRange
	for _, r := range rows {
		if r.Class != nil && r.Class.Restricted() {
			c := r.Class.ForReader()
			if c == 0 {
				continue
			}
			r.Class, r.Tags = &c, nil
		}
		out = append(out, r)
	}
	return out
}

func tell(field string, f fact, won bool, why string) apitypes.Fact {
	return apitypes.Fact{Field: field, Value: cmp.Or(f.value, "none"), Prefix: f.row.Prefix.Masked().String(), Source: f.row.Source, Won: won, Why: why}
}

func whyWon(field string, f fact) string {
	switch {
	case f.value == "":
		return "Cleared on purpose"
	case f.row.Overrule != "":
		return "It overrules smaller ranges"
	case field == fieldOrganization:
		return "The smallest range with an organization"
	case strings.HasPrefix(field, fieldTag):
		return "The smallest range with this tag"
	}
	return "The smallest range with a " + field
}

func whyLost(l loss) string {
	by := l.winner.row
	switch l.why {
	case higherSource, cleared:
		return by.Source + " ranks higher for the same range"
	case overruled, masked:
		return by.Source + " overrules it from " + by.Prefix.Masked().String()
	case notInFlo:
		return "flo does not have this " + l.field
	case privateAddress:
		return "A private address is not on the Internet"
	case noSite:
		return "An address with the scope " + l.winner.value + " has no site"
	}
	return "The smaller range " + by.Prefix.Masked().String() + " decides"
}

var fieldOrder = []string{fieldSite, fieldScope, fieldClass, fieldOrganization, fieldFunction}

// compareField sorts by the order of the page, and tags by name after the rest.
func compareField(a, b string) int {
	place := func(f string) int {
		if i := slices.Index(fieldOrder, f); i >= 0 {
			return i
		}
		return len(fieldOrder)
	}
	return cmp.Or(cmp.Compare(place(a), place(b)), cmp.Compare(a, b))
}
