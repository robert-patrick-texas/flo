package mockapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
