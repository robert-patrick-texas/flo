package model

import (
	"fmt"
	"net/http"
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
			return invalid(fmt.Sprintf("Nothing can be grouped by %q.", name), "contract/query.md lists the fields.")
		}
		if f.Name == "data_center" && (q.View != apitypes.QueryViewInterface || !slices.Contains(q.GroupBy, "near.site")) {
			return notPossible("The data center on the way is known only for each site, from what its routers saw.", "Ask for the view interface, and group by near.site too. Or select far.site.")
		}
	}
	if q.View == apitypes.QueryViewInterface && !slices.ContainsFunc(q.Terms, namesRouters) && !slices.Contains(q.GroupBy, "data_center") {
		return notPossible("The view of interfaces needs to know which ones.", "Select a router, an interface, a circuit or a role.")
	}
	return nil
}

func (v Viewer) checkTerm(t Term, whole bool) error {
	_, f, ok := FindField(t.Field)
	if !ok || !f.Select {
		return invalid(fmt.Sprintf("Nothing can be selected by %q.", t.Field), "contract/query.md lists the fields.")
	}
	if len(t.Values) == 0 {
		return invalid("A part of the selection has no value.", "Take it away, or choose one.")
	}
	size := slices.Contains([]string{"bytes", "packets", "seconds"}, f.Name)
	if limit := t.Op == apitypes.TermOpOver || t.Op == apitypes.TermOpUnder; limit != size {
		return invalid(fmt.Sprintf("%q does not go with %q.", t.Op, t.Field), "over and under are for bytes, packets and seconds.")
	}
	if size && !whole {
		return notPossible("A size or a duration belongs to one conversation.", "Open Conversations to search by it.")
	}
	if f.Name == "class" && !v.Role.Allows(Operator) && slices.ContainsFunc(t.Values, restricted) {
		return apitypes.Problem{Code: "refused", Status: http.StatusForbidden, Title: "Your role does not see these ranges.", Next: "Ask an operator.", Role: Operator}
	}
	return nil
}

func restricted(word string) bool {
	var c Class
	return c.UnmarshalText([]byte(word)) == nil && c.Restricted()
}

func invalid(title, next string) error {
	return apitypes.Problem{Code: "invalid", Status: http.StatusBadRequest, Title: title, Next: next}
}

func notPossible(title, next string) error {
	return apitypes.Problem{Code: "not_possible", Status: http.StatusUnprocessableEntity, Title: title, Next: next}
}
