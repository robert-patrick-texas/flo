package mockapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

func handler(t *testing.T) (http.Handler, *openapi3.T) {
	t.Helper()
	h, err := New()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := openapi3.NewLoader().LoadFromData(contract.OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(t.Context()); err != nil {
		t.Fatalf("contract/openapi.json is not a good OpenAPI document: %v", err)
	}
	return h, doc
}

// ask sends the example of a route and gives the answer, and the operation that it belongs to.
func ask(t *testing.T, h http.Handler, doc *openapi3.T, r contract.Route, scene, query string) (*httptest.ResponseRecorder, *http.Request) {
	t.Helper()
	op := doc.Paths.Value(r.Path).GetOperation(r.Method)
	path, body := r.Path, []byte(nil)
	for _, p := range op.Parameters {
		if p.Value.In == "path" {
			value := map[string]string{"address": "198.18.0.10", "code": "k7m2p9", "kind": "ranges"}[p.Value.Name]
			if value == "" {
				value = "501"
			}
			path = strings.ReplaceAll(path, "{"+p.Value.Name+"}", value)
		}
		if p.Value.In == "query" && p.Value.Required {
			query += "&" + p.Value.Name + "=3"
		}
	}
	if op.RequestBody != nil {
		var err error
		if body, err = json.Marshal(Example(op.RequestBody.Value.Content.Get("application/json").Schema)); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequestWithContext(t.Context(), r.Method, "/api/v1"+path+"?"+strings.TrimPrefix(query, "&"), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Flo-Mock", scene)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w, req
}

func routes(t *testing.T) []contract.Route {
	t.Helper()
	all, err := contract.Routes()
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// Every answer of the mock, in each state, is one that the contract allows. So the examples in the
// contract fit their own schemas too.
func TestEveryAnswerFitsTheContract(t *testing.T) {
	h, doc := handler(t)
	for _, r := range routes(t) {
		if r.Operation == "getLive" {
			continue // it never ends
		}
		for _, scene := range []string{"state=ok", "state=empty", "state=partial", "state=failed"} {
			w, req := ask(t, h, doc, r, scene, "")
			op := doc.Paths.Value(r.Path).GetOperation(r.Method)
			if scene != "state=failed" && w.Code >= 300 {
				t.Errorf("%s with %s: %d %s", r.Operation, scene, w.Code, w.Body)
				continue
			}
			in := &openapi3filter.ResponseValidationInput{Status: w.Code, Header: w.Header(), Body: io.NopCloser(w.Body),
				RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, Route: &routers.Route{Spec: doc, Operation: op}},
				Options:                &openapi3filter.Options{IncludeResponseStatus: true}}
			if err := openapi3filter.ValidateResponse(t.Context(), in); err != nil && !strings.Contains(err.Error(), "unsupported content type") {
				t.Errorf("%s with %s: %v", r.Operation, scene, err)
			}
		}
	}
}

// Each route with each role: the roles come from the contract and nowhere else.
func TestARoleThatIsNotEnoughIsRefused(t *testing.T) {
	h, doc := handler(t)
	for _, r := range routes(t) {
		if r.Operation == "getLive" {
			continue
		}
		for _, role := range []string{"read-only", "operator", "admin"} {
			w, _ := ask(t, h, doc, r, "role="+role, "")
			if allowed := w.Code != http.StatusForbidden; allowed != r.Allows(apitypes.AccountRole(role)) {
				t.Errorf("%s as %s: %d", r.Operation, role, w.Code)
			}
		}
	}
}

func TestDryRunChangesNothing(t *testing.T) {
	h, doc := handler(t)
	for _, r := range routes(t) {
		if r.Operation != "createLabel" {
			continue
		}
		w, _ := ask(t, h, doc, r, "", "dry_run=true")
		if w.Code != http.StatusAccepted || !strings.Contains(w.Body.String(), "bytes_day") {
			t.Errorf("got %d %s", w.Code, w.Body)
		}
	}
}

func TestAWrongFieldIsRefused(t *testing.T) {
	h, _ := handler(t)
	req := httptest.NewRequestWithContext(t.Context(), "POST", "/api/v1/query", strings.NewReader(`{"view":"counted","kind":"total","time":{"last":"1h"},"groupby":["app"]}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "groupby") {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
}

func TestSitesComeInPages(t *testing.T) {
	h, _ := handler(t)
	seen := 0
	for cursor, pages := "0", 0; cursor != ""; pages++ {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), "GET", "/api/v1/sites?limit=40&cursor="+cursor, nil))
		var page struct {
			Items []struct{ Code string }
			Total int
			Next  string
		}
		if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || page.Total != 105 || pages > 3 {
			t.Fatalf("page %d: %v, total %d", pages, err, page.Total)
		}
		seen, cursor = seen+len(page.Items), page.Next
	}
	if seen != 105 {
		t.Errorf("saw %d sites, want 105", seen)
	}
}

func get(t *testing.T, h http.Handler, method, path, scene, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, "/api/v1"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Flo-Mock", scene)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	out := map[string]any{}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s: %v in %s", method, path, err, w.Body)
	}
	return w.Code, out
}

// The states that a web page must show look different, on the routes that answer from the examples too.
func TestTheSceneShowsInExamples(t *testing.T) {
	h, _ := handler(t)
	const focus = `{"time":{"last":"24h"}}`
	for state, want := range map[string]string{"state=ok": "complete", "state=partial": "incomplete"} {
		_, page := get(t, h, "POST", "/capacity/circuits", state, focus)
		if got := page["info"].(map[string]any)["coverage"].(map[string]any)["status"]; got != want {
			t.Errorf("%s: the coverage is %v, want %s", state, got, want)
		}
	}
	_, host := get(t, h, "POST", "/hosts/198.18.0.10", "state=empty", focus)
	if len(host["serves"].([]any)) != 0 || host["in"] != 0.0 {
		t.Errorf("an empty host serves %v and got %v bytes", host["serves"], host["in"])
	}
	_, page := get(t, h, "GET", "/interfaces/501", "", "")
	if kind := page["router"].(map[string]any)["kind"]; kind != "router" {
		t.Errorf("the router of an interface is a %v", kind)
	}
}

func TestTheMockHoldsQuestionsToTheRules(t *testing.T) {
	h, _ := handler(t)
	for body, want := range map[string]int{
		`{"view":"counted","kind":"ranking","group_by":["nonsense"],"time":{"last":"1h"}}`:                                                           400,
		`{"view":"interface","kind":"total","time":{"last":"1h"}}`:                                                                                   422,
		`{"view":"counted","kind":"total","selection":[{"field":"near.class","values":["threat"]}],"time":{"last":"1h"}}`:                            403,
		`{"view":"counted","kind":"cross","group_by":["near.group","far.group"],"compare":{"with":"day-before"},"time":{"last":"1h"}}`:               200,
		`{"view":"counted","kind":"ranking","group_by":["near.host"],"both_ends":true,"time":{"last":"1h"}}`:                                         200,
		`{"view":"counted","kind":"ranking","group_by":["near.host","app"],"both_ends":true,"time":{"last":"1h"}}`:                                   422,
		`{"view":"counted","kind":"series","group_by":["far.server"],"search":"site:S01","time":{"last":"1h"}}`:                                      200,
		`{"view":"counted","kind":"ranking","group_by":["near.server"],"both_ends":true,"time":{"last":"1h"}}`:                                       200,
		`{"view":"counted","kind":"ranking","group_by":["near.server"],"measure":"hosts","time":{"last":"1h"}}`:                                      422,
		`{"view":"counted","kind":"ranking","group_by":["near.server","port"],"time":{"last":"1h"}}`:                                                 422,
		`{"view":"counted","kind":"ranking","group_by":["app"],"search":"S01","selection":[{"field":"site","values":["101"]}],"time":{"last":"1h"}}`: 200,
	} {
		code, answer := get(t, h, "POST", "/query", "role=read-only", body)
		if code != want {
			t.Errorf("%s: %d %v, want %d", body, code, answer, want)
		}
		if strings.Contains(body, "compare") && answer["before"] == nil {
			t.Error("a comparison does not say how complete the other period is")
		}
	}
}

// The three servers show each way in which the Internet reaches one, and the filters of the list find them.
func TestTheServersOfTheMock(t *testing.T) {
	h, _ := handler(t)
	names := func(query string) (out string) {
		_, page := get(t, h, "GET", "/enterprise-servers"+query, "", "")
		for _, x := range page["items"].([]any) {
			out += x.(map[string]any)["name"].(string) + ";"
		}
		return out
	}
	for query, want := range map[string]string{"": "Payroll;Partner portal;File server S27;", "?public=yes": "Payroll;Partner portal;", "?public=no": "File server S27;", "?public=finding": "File server S27;", "?site=202": "Payroll;", "?ended=true": "", "?find=198.18.26": "File server S27;"} {
		if got := names(query); got != want {
			t.Errorf("%q gives %s, want %s", query, got, want)
		}
	}
	_, lines := get(t, h, "GET", "/enterprise-servers/sites", "", "")
	if n := lines["total"]; n != 3.0 {
		t.Errorf("the servers stand at %v sites, want DC1, DC2 and S27", n)
	}
	_, page := get(t, h, "POST", "/enterprise-servers/103/page", "", `{"time":{"last":"24h"}}`)
	if name := page["server"].(map[string]any)["name"]; name != "File server S27" {
		t.Errorf("the page of 103 is that of %v", name)
	}
	const talkers = `{"by":"host","limit":3,"time":{"last":"24h"}%s}`
	_, all := get(t, h, "POST", "/top-talkers", "", strings.Replace(talkers, "%s", "", 1))
	_, one := get(t, h, "POST", "/top-talkers", "", strings.Replace(talkers, "%s", `,"search":"S01"`, 1))
	if len(all["volume"].(map[string]any)["rows"].([]any)) != 3 || all["both_ends"] != true || one["both_ends"] != false {
		t.Errorf("top talkers: %v at both ends (%v), and %v with a site", all["volume"], all["both_ends"], one["both_ends"])
	}
}

// The new routers, the connections and the pairs of a host show each state that a page must draw.
func TestTheRoutersAndConnectionsOfTheMock(t *testing.T) {
	h, _ := handler(t)
	list := func(from map[string]any, name string) []any { return from[name].([]any) }
	field := func(x any, name string) any { return x.(map[string]any)[name] }
	_, checks := get(t, h, "GET", "/routers/checks", "", "")
	_, all := get(t, h, "GET", "/routers/checks?all=true", "", "")
	_, one := get(t, h, "GET", "/routers/checks?router=302", "", "")
	if checks["total"] != 5.0 || checks["fix"] != 2.0 || all["total"] != 6.0 || one["total"] != 1.0 || len(list(checks, "limits")) != 3 {
		t.Errorf("%v new routers, of which %v need a fix, %v in all, and one alone gives %v", checks["total"], checks["fix"], all["total"], one["total"])
	}
	const day = `"time":{"last":"24h"}`
	_, compared := get(t, h, "POST", "/connections/compare", "role=read-only", "{"+day+"}")
	fits := ""
	for _, x := range list(compared, "items") {
		fits += field(field(x, "connection"), "name").(string) + " " + field(x, "fit").(string) + " " + strconv.Itoa(len(field(x, "tunnels").([]any))) + ";"
	}
	if want := "VPN West less 1;VPN South not-apart 1;Cloud access more 3;Example partner fits 2;VPN East fits 1;"; fits != want {
		t.Errorf("the connections are %s, want %s", fits, want)
	}
	_, named := get(t, h, "POST", "/connections/compare", "", `{"connection":105,`+day+"}")
	backup := field(list(named, "items")[0], "tunnels").([]any)[1]
	if named["total"] != 1.0 || len(field(field(backup, "points"), "in").([]any)) != 24 {
		t.Errorf("the partner alone: %v", named)
	}
	if code, _ := get(t, h, "POST", "/connections/compare", "", `{"connection":9,`+day+"}"); code != 404 {
		t.Errorf("a connection that is not there: %d", code)
	}
	if _, x := get(t, h, "GET", "/connections/104", "", ""); x["name"] != "Cloud access" || len(list(x, "tunnels")) != 3 {
		t.Errorf("the connection 104 is %v", x)
	}
	for role, want := range map[string]string{"read-only": "internet", "operator": "threat"} { // D-26
		_, pairs := get(t, h, "POST", "/relations/pairs", "role="+role, `{"selection":[{"field":"near.host","values":["198.18.0.25"]}],"order":"-hours","limit":2,`+day+"}")
		first := list(pairs, "items")[0]
		if got := field(field(first, "server"), "class"); got != want || field(field(first, "client"), "id") != "198.18.0.25" || pairs["total"] != 6.0 || pairs["next"] != "2" {
			t.Errorf("%s sees the class %v first: %v", role, got, pairs)
		}
	}
	code, limits := get(t, h, "PUT", "/check-limits?revision=0", "", `{"items":[{"key":"bytes-low","value":85}]}`)
	wrong, _ := get(t, h, "PUT", "/check-limits?revision=0", "", `{"items":[{"key":"esp-low","value":90}]}`)
	if code != 200 || field(list(limits, "items")[1], "value") != 85.0 || wrong != 422 {
		t.Errorf("a new limit: %d %v, and one above its highest: %d", code, limits, wrong)
	}
	_, ways := get(t, h, "POST", "/query", "", `{"view":"counted","kind":"ranking","group_by":["gateway"],"selection":[{"field":"far.host","values":["203.0.113.49"]}],`+day+"}")
	if rows := list(ways, "rows"); len(rows) != 5 || len(field(field(rows[0], "key").([]any)[0], "seen_as").([]any)) != 2 {
		t.Errorf("the gateways to one address: %v", ways["rows"])
	}
}

func TestAWallScreenOpensItsOwnDashboardOnly(t *testing.T) {
	h, _ := handler(t)
	const scene = "display=100"
	if _, me := get(t, h, "GET", "/session", scene, ""); me["display"] != true || me["dashboard_id"] != 100.0 || me["role"] != "read-only" {
		t.Errorf("the screen is %v", me)
	}
	code, board := get(t, h, "GET", "/dashboards/100", scene, "")
	if code != 200 || board["key"] != "network-today" || len(board["content"].(map[string]any)["panels"].([]any)) < 3 {
		t.Errorf("its dashboard: %d %v", code, board)
	}
	for _, path := range []string{"/dashboards/101", "/dashboards", "/audit"} {
		if code, _ := get(t, h, "GET", path, scene, ""); code != 403 {
			t.Errorf("%s: %d, want 403", path, code)
		}
	}
}

// A day begins at midnight in the zone that /version gives.
func TestTodayBeginsInTheZoneOfTheMock(t *testing.T) {
	h, _ := handler(t)
	_, version := get(t, h, "GET", "/version", "", "")
	zone, err := time.LoadLocation(version["time_zone"].(string))
	if err != nil {
		t.Fatal(err)
	}
	_, answer := get(t, h, "POST", "/query", "", `{"view":"counted","kind":"total","time":{"preset":"today"}}`)
	from, err := time.Parse(time.RFC3339, answer["info"].(map[string]any)["from"].(string))
	if y, m, d := Now.In(zone).Date(); err != nil || !from.Equal(time.Date(y, m, d, 0, 0, 0, 0, zone)) {
		t.Errorf("today begins at %v (%v)", from.In(zone), err)
	}
}
