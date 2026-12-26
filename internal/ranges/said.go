package ranges

import (
	"maps"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// The fields that a source can fill. An address tag is a field for each key: "tag:owner".
const (
	fieldSite         = "site"
	fieldScope        = "scope"
	fieldClass        = "class"
	fieldOrganization = "organization"
	fieldFunction     = "function"
	fieldTag          = "tag:"
)

const watchClasses = model.ClassWatched | model.ClassThreat

// said is one field that a row fills. The value "" clears it on purpose.
type said struct{ field, value string }

// fields lists what a row says, all in text, so that one rule ranks them all. The classes watched and threat are
// not in it: they add up and are never overruled (watch).
func fields(r *model.SourceRange) []said {
	out := make([]said, 0, 8)
	for _, t := range []struct {
		field string
		value *string
	}{{fieldSite, r.Site}, {fieldOrganization, r.Organization}, {fieldFunction, r.Function}} {
		if t.value != nil {
			out = append(out, said{t.field, *t.value})
		}
	}
	if r.Scope != nil {
		// The word none in a CSV clears the scope. Which prefixes have the scope none is known without a source.
		text := ""
		if *r.Scope != 0 && *r.Scope != model.ScopeNone {
			text = r.Scope.String()
		}
		out = append(out, said{fieldScope, text})
	}
	if r.Class != nil {
		if trust := *r.Class &^ watchClasses; trust != 0 || *r.Class == 0 {
			out = append(out, said{fieldClass, trust.String()})
		}
	}
	for _, k := range slices.Sorted(maps.Keys(r.Tags)) {
		out = append(out, said{fieldTag + k, r.Tags[k]})
	}
	return out
}

// clearsTags says that the row has the word none in place of its tags.
func clearsTags(r *model.SourceRange) bool { return r.Tags != nil && len(r.Tags) == 0 }

// enterprise says that a row describes a range of the enterprise. A row that only marks a prefix for a label, a
// group or a rule says nothing, and one for a partner or a watched address speaks of somebody else.
func enterprise(r *model.SourceRange) bool {
	if r.Scope != nil && *r.Scope != 0 && *r.Scope != model.ScopeNone {
		return !r.Scope.Outside()
	}
	if r.Site != nil && *r.Site != "" {
		return true
	}
	if r.Class != nil && *r.Class != 0 {
		return *r.Class&model.ClassInternal != 0
	}
	return slices.ContainsFunc(fields(r), func(s said) bool { return s.value != "" })
}
