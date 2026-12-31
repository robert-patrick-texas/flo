// Package mockapi answers every route of the contract with fixed data, for the tests of the web pages, the
// command line and the text interface. It checks each request against the contract, so a page that sends
// a wrong field fails here and not in the real API. It stores nothing: a change is answered and forgotten.
//
// The header X-Flo-Mock, or a cookie flo_mock with the same text, sets the scene, with parts joined by ",":
//
//	role=read-only|operator|admin    who is signed in. admin, unless said otherwise
//	state=ok|empty|partial|failed|refused|slow|signed-out
//	only=OPERATION                   the state holds for this operationId alone, such as only=query
//	display=ID                       a wall screen with the token of this dashboard, such as display=100
package mockapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the container of the browser tests has no time zones

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
)

// Now is the time of the mock. All its data ends there.
var Now = time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)

const maxBody = 33 << 20

type mock struct {
	doc    *openapi3.T
	net    *model.Settings
	boards *contract.Boards
	q      fake.Querier
}

// New makes the handler of /api/v1.
func New() (http.Handler, error) {
	doc, err := openapi3.NewLoader().LoadFromData(contract.OpenAPI)
	if err != nil {
		return nil, err
	}
	routes, err := contract.Routes()
	if err != nil {
		return nil, err
	}
	boards, err := contract.Dashboards()
	if err != nil {
		return nil, err
	}
	zone, err := time.LoadLocation(fmt.Sprint(doc.Components.Schemas["Version"].Value.Properties["time_zone"].Value.Example)) // what /version says
	if err != nil {
		return nil, err
	}
	clock := new(model.TestClock)
	clock.Set(Now)
	m := &mock{doc: doc, net: fake.Network(), boards: boards}
	m.q = fake.Querier{S: m.net, Clock: clock, Zone: zone}
	mux := http.NewServeMux()
	for _, r := range routes {
		mux.HandleFunc(r.Method+" /api/v1"+r.Path, func(w http.ResponseWriter, req *http.Request) { m.serve(w, req, r) })
	}
	mux.HandleFunc("/api/", func(w http.ResponseWriter, req *http.Request) {
		refuse(w, apitypes.Problem{Code: "not_found", Status: 404, Title: "The contract has no route " + req.Method + " " + req.URL.Path + ".", Next: "Look in contract/openapi."})
	})
	return mux, nil
}

func (m *mock) serve(w http.ResponseWriter, r *http.Request, route contract.Route) {
	s := readScene(r)
	if s.only != "" && s.only != route.Operation {
		s.state = "ok"
	}
	switch {
	case s.state == "signed-out" && !route.Public:
		refuse(w, apitypes.Problem{Code: "not_signed_in", Status: 401, Title: "You are not signed in.", Next: "Sign in, or give a token."})
		return
	case s.state == "refused" && !route.Public, !s.allows(r, route):
		refuse(w, apitypes.Problem{Code: "refused", Status: 403, Title: "Your role cannot do this.", Next: "Ask an admin.", Role: route.Role})
		return
	case s.state == "failed":
		refuse(w, apitypes.Problem{Code: "database_away", Status: 503, Title: "The flow database does not answer.", Next: "New flows wait in the spool while it has room. Try again in a minute. On the server: sudo flo doctor says what is wrong."})
		return
	case s.state == "slow":
		select {
		case <-r.Context().Done():
			return
		case <-time.After(4 * time.Second):
		}
	}
	op := m.doc.Paths.Value(route.Path).GetOperation(route.Method)
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err == nil {
		r.Body = io.NopCloser(bytes.NewReader(body))
		err = m.check(r, route, op)
	}
	if err != nil {
		refuse(w, apitypes.Invalid("The request does not fit the contract.", err.Error()))
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	if f := m.own(route.Operation, s); f != nil {
		v, err := f(r)
		send(w, http.StatusOK, v, err)
		return
	}
	m.example(w, r, route, op, body, s)
}

// check compares a request with the contract.
func (m *mock) check(r *http.Request, route contract.Route, op *openapi3.Operation) error {
	params := map[string]string{}
	for _, p := range op.Parameters {
		if p.Value.In == "path" {
			params[p.Value.Name] = r.PathValue(p.Value.Name)
		}
	}
	return openapi3filter.ValidateRequest(r.Context(), &openapi3filter.RequestValidationInput{Request: r, PathParams: params,
		Route:   &routers.Route{Spec: m.doc, Path: route.Path, PathItem: m.doc.Paths.Value(route.Path), Method: route.Method, Operation: op},
		Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}})
}

func refuse(w http.ResponseWriter, p apitypes.Problem) { send(w, int(p.Status), p, nil) }

func send(w http.ResponseWriter, status int, v any, err error) {
	kind := "application/json"
	if p, ok := err.(apitypes.Problem); ok {
		status, v, err = int(p.Status), p, nil
	}
	if _, ok := v.(apitypes.Problem); ok {
		kind = "application/problem+json"
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.WriteHeader(status)
	_ = apitypes.Write(w, v) // the test went away
}

// example answers from the examples in the contract. A thing that was sent comes back as it was sent.
func (m *mock) example(w http.ResponseWriter, r *http.Request, route contract.Route, op *openapi3.Operation, body []byte, s scene) {
	status := successOf(op)
	if r.URL.Query().Get("dry_run") == "true" && op.Responses.Value("202") != nil {
		status = "202"
	}
	code, _ := strconv.Atoi(status)
	content := op.Responses.Value(status).Value.Content
	if len(content) == 0 {
		w.WriteHeader(code)
		return
	}
	media := content.Get("application/json")
	if media == nil {
		m.text(w, r, content)
		return
	}
	v := Example(media.Schema)
	thing, isObject := v.(map[string]any)
	_, isList := thing["items"]
	switch {
	case isList:
		v = m.list(thing, op.OperationID, r, s)
	case isObject && status != "202" && len(body) > 0:
		var sent map[string]any
		if json.Unmarshal(body, &sent) == nil {
			for name, value := range sent {
				if name == "entries" { // of a server: what flo knows of each address stands beside it
					value = beside(value, thing[name])
				}
				if _, has := thing[name]; has {
					thing[name] = value
				}
			}
		}
		if server, ok := thing["server"].(map[string]any); ok && op.OperationID == "getEnterpriseServerPage" {
			thing["server"] = m.find("listEnterpriseServers", r.PathValue("id"), server)
		}
	case isObject && r.PathValue("id") != "" && thing["id"] != nil:
		if all := m.doc.Paths.Value(strings.TrimSuffix(route.Path, "/{id}")); all != nil && all.Get != nil {
			v = m.find(all.Get.OperationID, r.PathValue("id"), thing)
		}
	}
	if s.state == "empty" && isObject && !isList {
		hollow(thing)
	}
	m.dress(v, s)
	send(w, code, v, nil)
}

func successOf(op *openapi3.Operation) string {
	for _, code := range slices.Sorted(maps.Keys(op.Responses.Map())) {
		if code >= "200" && code < "300" {
			return code
		}
	}
	return "200"
}

// text answers the routes that give a file or a stream.
func (m *mock) text(w http.ResponseWriter, r *http.Request, content openapi3.Content) {
	for kind := range content {
		w.Header().Set("Content-Type", kind)
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/live"):
		fmt.Fprintf(w, "event: newest\ndata: {\"newest\":%q}\n\n", Now.Format(time.RFC3339))
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	case strings.HasSuffix(r.URL.Path, "/metrics"):
		fmt.Fprintln(w, "flo_records_total 1234567")
	default:
		fmt.Fprintln(w, "prefix,site\n198.18.0.0/24,S01")
	}
}
