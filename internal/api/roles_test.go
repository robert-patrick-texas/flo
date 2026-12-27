package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/mockapi"
)

// reach are the areas that later lanes build.
var reach = []string{"capacity", "entities", "internet", "investigations", "path", "relations", "security", "wall", "welcome"}

// TestEachRouteWithEachRole asks every route of the contract as nobody, as a wall screen, and with each role. The least role of
// a route comes from the contract, and so does the form of each answer.
func TestEachRouteWithEachRole(t *testing.T) {
	b := newBench(t)
	board := made[listOf[apitypes.Dashboard]](b, b.admin, "GET", "/dashboards", nil).Items[0]
	screen := person{token: made[apitypes.NewToken](b, b.admin, "POST", "/tokens", apitypes.TokenInput{Kind: "display", Name: "Wall", Role: "read-only", Days: 1, DashboardId: board.Id}).Secret}
	program := person{token: made[apitypes.NewToken](b, b.admin, "POST", "/tokens", apitypes.TokenInput{Kind: "service", Name: "Script", Role: "operator", Days: 1}).Secret}
	for _, route := range b.routes {
		if route.Operation == "getLive" || route.Operation == "signOut" {
			continue // they have tests of their own
		}
		op, err := b.s.operation(route)
		must(t, err)
		var body any
		if in := op.at.Operation.RequestBody; in != nil {
			body = mockapi.Example(in.Value.Content.Get("application/json").Schema)
		}
		path := strings.NewReplacer("{id}", "999999", "{kind}", "labels", "{code}", "made-up", "{address}", "192.0.2.25").Replace(route.Path)
		if route.Operation == "listHistory" {
			path = "/history/label/999999"
		}
		mark := "?"
		for _, p := range op.at.Operation.Parameters {
			if p.Value.Required && p.Value.In == "query" {
				path += mark + p.Value.Name + "=1"
				mark = "&"
			}
		}
		for _, x := range []struct {
			name string
			who  person
			may  bool
		}{{"nobody", b.nobody, route.Public}, {"a wall screen", screen, route.Public || route.Display && route.Operation != "getDashboard"}, {"read-only", b.reader, route.Allows("read-only")},
			{"operator", b.operator, route.Allows("operator")}, {"a token with the role operator", program, route.Allows("operator")}, {"admin", b.admin, route.Allows("admin")}} {
			if strings.HasPrefix(route.Operation, "signIn") || route.Operation == "getMetrics" && x.name == "nobody" {
				continue // the example of a sign-in is nobody's. And 127.0.0.1 may read the figures
			}
			r := b.send(x.who, route.Method, path, body)
			refused := r.status == http.StatusUnauthorized && r.code() == "not_signed_in" || r.status == http.StatusForbidden && r.code() == "refused"
			if refused == x.may {
				t.Errorf("%s asks %s %s (%s): %d %s", x.name, route.Method, path, route.Role, r.status, r.body)
			}
			if r.status >= 500 && r.status != http.StatusNotImplemented {
				t.Errorf("%s asks %s %s with the example of the contract: %d %s", x.name, route.Method, path, r.status, r.body)
			}
		}
	}
}

// TestOnlyReachIsMissing: each route of Core and Surface has a handler.
func TestOnlyReachIsMissing(t *testing.T) {
	b := newBench(t)
	built := handlers{}
	for _, area := range areas {
		for name, h := range area(b.s) {
			if built[name] != nil {
				t.Errorf("two handlers for %s", name)
			}
			built[name] = h
		}
	}
	for _, r := range b.routes {
		later := false
		for _, area := range reach {
			later = later || area == r.Area
		}
		if (built[r.Operation] == nil) != later {
			t.Errorf("%s of %s: built %v", r.Operation, r.Area, built[r.Operation] != nil)
		}
	}
	if r := b.send(b.admin, "GET", "/wall/today", nil); r.status != http.StatusNotImplemented || r.code() != "not_built" {
		t.Errorf("a route without a handler answers %d %s", r.status, r.body)
	}
}
