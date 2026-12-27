package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestWithoutTheFlowDatabase: a list of settings works, with amounts that are null and never 0. So does a change, and its dry run
// says what is not known. What is about flows answers 503.
func TestWithoutTheFlowDatabase(t *testing.T) {
	w := newWorld(t)
	dead, err := chdb.Open(t.Context(), chdb.Options{Address: "127.0.0.1:1", Database: "flo", User: "default", Read: true})
	must(t, err)
	t.Cleanup(dead.Close)
	w.s = w.server(dead)
	server := httptest.NewServer(w.s)
	t.Cleanup(server.Close)
	w.url = server.URL
	if x := made[apitypes.Label](w.bench, w.reader, "GET", "/labels/"+text(w.label), nil); x.BytesDay != nil {
		t.Errorf("a label shows %g bytes", *x.BytesDay)
	}
	for _, path := range []string{"/labels", "/groups", "/categories", "/tags", "/organizations", "/providers", "/ranges", "/routers", "/interfaces", "/interfaces?order=traffic", "/sites?busy=true", "/circuits", "/dashboards", "/settings-versions", "/metrics"} {
		if r := w.send(w.admin, "GET", path, nil); r.status != 200 {
			t.Errorf("%s: %d %s", path, r.status, r.body)
		}
	}
	for _, x := range made[listOf[apitypes.Interface]](w.bench, w.reader, "GET", "/interfaces", nil).Items {
		if x.BytesDay != nil || x.CountedDay != nil {
			t.Errorf("%s shows amounts", x.Name)
		}
	}
	if r := made[apitypes.Router](w.bench, w.reader, "GET", "/routers/"+text(w.router["S01"]), nil); len(r.Health.Faults) != 1 || r.Health.Last != nil {
		t.Errorf("%+v", r.Health)
	}
	e := made[apitypes.Effect](w.bench, w.operator, "POST", "/labels?dry_run=true", apitypes.LabelInput{Name: "Shop", Ranges: []string{"203.0.113.0/28"}, Enabled: true})
	if e.BytesDay != nil || e.ShareDay != nil || len(e.Warnings) != 1 {
		t.Errorf("%+v", e)
	}
	made[apitypes.Label](w.bench, w.operator, "POST", "/labels", apitypes.LabelInput{Name: "Shop", Ranges: []string{"203.0.113.0/28"}, Enabled: true})
	for path, body := range map[string]any{"/query": model.Query{View: "counted", Kind: "total", Time: yesterday}, "/flows": model.FlowQuery{View: "all", Time: yesterday}} {
		w.wants(w.reader, "POST", path, body, http.StatusServiceUnavailable, "database_away")
	}
	for _, path := range []string{"/status", "/quality", "/quality/coverage", "/quality/unknown", "/collectors", "/senders", "/ranges?quiet=true"} {
		w.wants(w.admin, "GET", path, nil, http.StatusServiceUnavailable, "database_away")
	}
}
