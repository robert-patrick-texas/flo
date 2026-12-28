package mockapi

import (
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// scene is what a test wants to see.
type scene struct {
	role    apitypes.AccountRole
	state   string
	only    string
	display string // ID of the dashboard of a wall screen
}

func readScene(r *http.Request) scene {
	s := scene{role: apitypes.AccountRoleAdmin, state: "ok"}
	text := r.Header.Get("X-Flo-Mock")
	if c, err := r.Cookie("flo_mock"); err == nil && text == "" {
		text, _ = url.QueryUnescape(c.Value) // a value that is not text sets no scene
	}
	for part := range strings.SplitSeq(text, ",") {
		name, value, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch name {
		case "role":
			s.role = apitypes.AccountRole(value)
		case "state":
			s.state = value
		case "only":
			s.only = value
		case "display":
			s.display, s.role = value, apitypes.AccountRoleReadOnly
		}
	}
	return s
}

// allows says whether the person or the wall screen of the scene may use a route.
func (s scene) allows(r *http.Request, route contract.Route) bool {
	if s.display == "" || route.Public {
		return route.Allows(s.role)
	}
	return route.Display && (route.Operation != "getDashboard" || r.PathValue("id") == s.display)
}

// me is who is signed in.
func (s scene) me() apitypes.Me {
	me := apitypes.Me{Id: 100, SignIn: "example-" + string(s.role), Name: "Example " + string(s.role), Role: s.role, ExpiresAt: Now.Add(12 * time.Hour)}
	if s.display != "" {
		me.Id, me.SignIn, me.Name, me.Display = 0, "", "Example wall", true
		me.DashboardId, _ = strconv.ParseInt(s.display, 10, 64) // a scene of the test's own making
	}
	return me
}

// refs has one thing of the made-up network for each field that holds a Ref, so that each name on a page opens the
// right kind of page. The example in the contract is always a site.
var refs = map[string]map[string]any{
	"router": ref("router", 301, "s01-wan-r01"), "add_router": ref("router", 302, "s02-wan-r01"), "from": ref("router", 301, "s01-wan-r01"), "to": ref("router", 302, "s02-wan-r01"),
	"interface": ref("interface", 501, "Te0/0/0"), "in_interface": ref("interface", 502, "Te0/0/1"), "out_interface": ref("interface", 501, "Te0/0/0"),
	"circuit": ref("circuit", 801, "S01 main"), "category": ref("category", 106, "Web browsing"), "tags": ref("tag", 101, "Teams unmarked"),
	"range": ref("range", 1000, "198.18.0.0/24"), "network": ref("range", 1301, "Microsoft 365"), "new": ref("range", 1301, "Microsoft 365"), "provider": ref("provider", 1301, "Microsoft 365"),
	"organization": ref("organization", 102, "Field operations"), "parent": ref("organization", 101, "Operations"), "label": ref("label", 101, "Contractors"),
	"groups": ref("group", 101, "Internet business"), "changed": ref("group", 101, "Internet business"), "used_by": ref("group", 101, "Internet business"),
	"region": ref("region", 101, "West"), "behind": ref("site", 201, "DC1"), "dashboard": ref("dashboard", 100, "Network today"), "rule": ref("alert_rule", 101, "Circuit nearly full"),
	"propose": ref("router", 303, "s03-wan-r01"), "gone": ref("router", 303, "s03-wan-r01"),
}

// dress puts the scene into an example: the coverage of the state, and the right kind of thing behind each name.
func (m *mock) dress(v any, s scene) {
	switch v := v.(type) {
	case []any:
		for _, x := range v {
			m.dress(x, s)
		}
	case map[string]any:
		for name, x := range v {
			switch {
			case name == "coverage" && isCoverage(x):
				q := m.q
				q.Gap = s.state == "partial"
				v[name] = clone(q.Coverage(Now.Add(-24*time.Hour), Now))
			case refs[name] != nil && isExampleRef(x):
				v[name] = maps.Clone(refs[name])
			case refs[name] != nil && isListOfExampleRefs(x):
				v[name] = []any{maps.Clone(refs[name])}
			default:
				m.dress(x, s)
			}
		}
	}
}

func isCoverage(v any) bool {
	m, ok := v.(map[string]any)
	return ok && m["status"] != nil
}

func isExampleRef(v any) bool {
	m, ok := v.(map[string]any)
	return ok && m["kind"] == "site" && m["id"] == "101" && m["name"] == "S01"
}

func isListOfExampleRefs(v any) bool {
	list, ok := v.([]any)
	return ok && len(list) == 1 && isExampleRef(list[0])
}

// hollow makes the page of a thing without traffic: its lists are empty and its amounts are 0. A thing without info has
// no amounts, and stays.
func hollow(page map[string]any) {
	if page["info"] == nil {
		return
	}
	for name, v := range page {
		switch v.(type) {
		case []any:
			page[name] = []any{}
		case float64, int:
			page[name] = 0
		}
	}
}
