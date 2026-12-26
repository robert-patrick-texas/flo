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

// ExplainRange says which source gave each fact of an address, as model.ExplainRange describes. What decided comes
// first, then what lost. Values are the codes that the sources sent. What an overruling row masks is for admins
// only: for anyone else, give it Unmasked(rows), and for a read-only account Unwatched of that.
func ExplainRange(rows []model.SourceRange, address netip.Addr) []apitypes.Fact {
	address = address.Unmap()
	rows = slices.DeleteFunc(slices.Clone(rows), func(r model.SourceRange) bool { return !r.Prefix.Contains(address) })
	var smallest *node
	var losses []loss
	_ = walk(rows, func(n *node, lost []loss) { // no error: Contains refused every prefix that is not valid
		smallest, losses = n, append(losses, lost...)
	})
	if smallest == nil {
		return nil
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

// Unmasked leaves out the rows that an overruling row masks. Only an admin may see those.
func Unmasked(rows []model.SourceRange) []model.SourceRange {
	return slices.DeleteFunc(slices.Clone(rows), func(r model.SourceRange) bool {
		return slices.ContainsFunc(rows, func(by model.SourceRange) bool {
			return by.Overrule == "all" && by.Rank < r.Rank && holds(by.Prefix.Masked(), r.Prefix.Masked())
		})
	})
}

// Unwatched takes the classes watched and threat out of the rows. A read-only account may not see those.
func Unwatched(rows []model.SourceRange) []model.SourceRange {
	rows = slices.Clone(rows)
	for i := range rows {
		c := rows[i].Class
		if c == nil || !c.Restricted() {
			continue
		}
		if rows[i].Class = nil; c.ForReader() != 0 { // never the empty class: that is the word none
			rows[i].Class = new(c.ForReader())
		}
	}
	return rows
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
	case higherSource:
		return by.Source + " ranks higher for the same range"
	case overruled, masked:
		return by.Source + " overrules it from " + by.Prefix.Masked().String()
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
