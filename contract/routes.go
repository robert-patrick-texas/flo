package contract

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// Route is one route of the API as the contract has it. The API takes the roles from here, and so do the
// tests, so nobody writes them down a second time.
type Route struct {
	Method    string // GET, POST, PUT or DELETE
	Path      string // under /api/v1, such as /sites/{id}: also a pattern of http.ServeMux
	Operation string // operationId
	Area      string // the file in contract/openapi
	Public    bool   // nobody needs to sign in
	Role      apitypes.AccountRole
	Display   bool     // a wall screen may use it
	Orders    []string // what the parameter order of a list can be
}

// Allows says that a role may use the route.
func (r Route) Allows(role apitypes.AccountRole) bool { return r.Public || role.Allows(r.Role) }

// Routes reads all routes from the OpenAPI document, sorted by path and method.
func Routes() ([]Route, error) {
	var doc struct {
		Paths map[string]map[string]struct {
			OperationID string   `json:"operationId"`
			Role        string   `json:"x-role"`
			Display     bool     `json:"x-display"`
			Tags        []string `json:"tags"`
			Parameters  []struct {
				Name   string
				Schema struct{ Enum []string }
			}
		} `json:"paths"`
	}
	if err := json.Unmarshal(OpenAPI, &doc); err != nil {
		return nil, fmt.Errorf("contract/openapi.json: %w", err)
	}
	var routes []Route
	for path, verbs := range doc.Paths {
		for verb, op := range verbs {
			r := Route{Method: strings.ToUpper(verb), Path: path, Operation: op.OperationID, Area: op.Tags[0], Public: op.Role == "public", Display: op.Display}
			if !r.Public {
				r.Role = apitypes.AccountRole(op.Role)
			}
			for _, p := range op.Parameters {
				if p.Name == "order" {
					r.Orders = p.Schema.Enum
				}
			}
			routes = append(routes, r)
		}
	}
	slices.SortFunc(routes, func(a, b Route) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Method, b.Method))
	})
	return routes, nil
}
