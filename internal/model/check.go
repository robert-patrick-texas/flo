package model

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// Question is what the rules for a query need to know of it. Whole says that the answer has one row for each
// conversation: then a size or a duration tests the conversation, and a record in a list of records.
type Question struct {
	View     apitypes.QueryView
	Terms    []Term // of the selection and of the search text together
	GroupBy  []string
	Whole    bool
	Kind     apitypes.QueryKind // "": it is no Query
	Measure  apitypes.Measure
	BothEnds bool
}

// What a question by server can have beside it: the tables by server hold nothing else. A term by region or by the kind of a site is
// one by some sites.
var (
	serverBeside = []string{"site", "app", "initiator", "hour", "weekday"}
	serverTerms  = append([]string{"server", "region", "site_kind"}, serverBeside...)
)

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
	if q.BothEnds && (q.Kind != apitypes.QueryKindRanking || !OwnTraffic(q.GroupBy)) {
		return apitypes.NotPossible("Only a list of hosts, of sites or of servers can count each one with all of its own traffic.", "Leave out both_ends, or ask for the kind ranking and group by near.host, near.site or near.server alone.")
	}
	if err := cmp.Or(q.checkServers(), q.checkGateways()); err != nil {
		return err
	}
	if q.View == apitypes.QueryViewInterface && !slices.ContainsFunc(q.Terms, namesRouters) && !slices.Contains(q.GroupBy, "data_center") {
		return apitypes.NotPossible("The view of interfaces needs to know which ones.", "Select a router, an interface, a circuit, a carrier or a role.")
	}
	return nil
}

// OwnTraffic says whether a list by these fields can count each row with all of its own traffic (both_ends).
func OwnTraffic(groupBy []string) bool {
	return len(groupBy) == 1 && slices.Contains([]string{"near.host", "near.site", "near.server"}, groupBy[0])
}

// checkServers holds a grouping by server against what the tables by server have.
func (q *Question) checkServers() error {
	at := slices.IndexFunc(q.GroupBy, isServer)
	if at < 0 {
		return nil
	}
	field := func(name string) string { _, f, _ := FindField(name); return f.Name }
	if q.View != apitypes.QueryViewCounted {
		return apitypes.NotPossible("The traffic by server is known for counted traffic only.", "Ask for the view counted, without a router or an interface. Or select one server.")
	}
	if q.Measure == apitypes.MeasureHosts {
		return apitypes.NotPossible("flo does not know the number of hosts by server.", "Choose another measure. Or select one server, and ask for its hosts.")
	}
	for i, name := range q.GroupBy {
		if i != at && !slices.Contains(serverBeside, field(name)) {
			return apitypes.NotPossible(fmt.Sprintf("flo does not know the traffic by server and %q together.", name), "Group by server with the time, a site, the application or who started it. Or select one server, and group by the other field.")
		}
	}
	for _, t := range q.Terms {
		if !slices.Contains(serverTerms, field(t.Field)) {
			return apitypes.NotPossible(fmt.Sprintf("flo does not know the traffic by server for a selection by %q.", t.Field), "Take that part out of the selection. Or select one server, and group by another field.")
		}
	}
	return nil
}

// checkGateways holds a grouping by gateway against what flo knows of it: contract/query.md, "The gateway".
func (q *Question) checkGateways() error {
	if !slices.Contains(q.GroupBy, "gateway") {
		return nil
	}
	if q.View != apitypes.QueryViewCounted {
		return apitypes.NotPossible("The gateway is known for counted traffic only.", "Ask for the view counted, without a router or an interface.")
	}
	if slices.ContainsFunc(q.GroupBy, func(name string) bool { return !slices.Contains([]string{"gateway", "site", "near.site"}, name) }) {
		return apitypes.NotPossible("flo knows the gateway alone or beside a site.", "Group by gateway, or by near.site and gateway.")
	}
	return nil
}

func isServer(name string) bool { _, f, _ := FindField(name); return f.Name == "server" }

// ByServer says whether a question names a server, or has a row for each.
func (q *Question) ByServer() bool {
	return slices.ContainsFunc(q.GroupBy, isServer) || slices.ContainsFunc(q.Terms, func(t Term) bool { return isServer(t.Field) })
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
	if f.Name == "server" && slices.Contains(t.Values, "0") {
		return apitypes.NotPossible("The traffic without a server cannot be selected.", "Select one or more servers. Or group by server: the traffic of none has a row of its own.")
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
