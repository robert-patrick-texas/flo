package model

import (
	"fmt"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// Question is what the rules for a query need to know of it. Whole says that the answer has one row for each
// conversation: then a size or a duration tests the conversation, and a record in a list of records.
type Question struct {
	View    apitypes.QueryView
	Terms   []Term // of the selection and of the search text together
	GroupBy []string
	Whole   bool
}

// Check holds a question against the rules of contract/query.md. The query layer calls it first, and so does the
// mock API: a page that breaks a rule fails before it meets a real server.
func (v Viewer) Check(q Question) error {
	for _, t := range q.Terms {
		if err := v.checkTerm(t, q.Whole); err != nil {
			return err
		}
	}
	for _, name := range q.GroupBy {
		_, f, ok := FindField(name)
		if !ok || !f.Group {
			return apitypes.Invalid(fmt.Sprintf("Nothing can be grouped by %q.", name), "Choose another grouping, such as site or application.")
		}
		if f.Name == "data_center" && (q.View != apitypes.QueryViewInterface || !slices.Contains(q.GroupBy, "near.site")) {
			return apitypes.NotPossible("The data center on the way is known only for each site, from what its routers saw.", "Ask for the view interface, and group by near.site too. Or select far.site.")
		}
	}
	if q.View == apitypes.QueryViewInterface && !slices.ContainsFunc(q.Terms, namesRouters) && !slices.Contains(q.GroupBy, "data_center") {
		return apitypes.NotPossible("The view of interfaces needs to know which ones.", "Select a router, an interface, a circuit, a carrier or a role.")
	}
	return nil
}

func (v Viewer) checkTerm(t Term, whole bool) error {
	_, f, ok := FindField(t.Field)
	if !ok || !f.Select {
		return apitypes.Invalid(fmt.Sprintf("Nothing can be selected by %q.", t.Field), "Take this part out of the selection.")
	}
	if len(t.Values) == 0 {
		return apitypes.Invalid("A part of the selection has no value.", "Take it away, or choose one.")
	}
	size := slices.Contains([]string{"bytes", "packets", "seconds"}, f.Name)
	if limit := t.Op == apitypes.TermOpOver || t.Op == apitypes.TermOpUnder; limit != size {
		return apitypes.Invalid(fmt.Sprintf("%q does not go with %q.", t.Op, t.Field), "over and under are for bytes, packets and seconds.")
	}
	if size && !whole {
		return apitypes.NotPossible("A size or a duration belongs to one conversation.", "Open Conversations to search by it. On the command line: flo conversations")
	}
	if f.Name == "class" && !v.Role.Allows(Operator) && slices.ContainsFunc(t.Values, restricted) {
		return apitypes.HiddenRanges()
	}
	return nil
}

func restricted(word string) bool {
	var c Class
	return c.UnmarshalText([]byte(word)) == nil && c.Restricted()
}
