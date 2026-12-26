package contract

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// The rights that DECISIONS.md settles, held against every route.
func TestRolesFollowTheDecisions(t *testing.T) {
	routes, err := Routes()
	if err != nil || len(routes) < 150 {
		t.Fatalf("%d routes, %v", len(routes), err)
	}
	seen := map[string]bool{}
	for _, r := range routes {
		at := r.Method + " " + r.Path
		if seen[r.Operation] {
			t.Errorf("%s: the operationId %s is there twice", at, r.Operation)
		}
		seen[r.Operation] = true
		if r.Public && r.Area != "session" && r.Path != "/version" && r.Path != "/health" {
			t.Errorf("%s needs no sign-in", at)
		}
		if r.Method == "DELETE" && r.Path != "/session" && r.Role != apitypes.AccountRoleAdmin {
			t.Errorf("%s: only admins delete (D-11), and this needs %s", at, r.Role)
		}
		watched := strings.HasPrefix(r.Path, "/watch-ranges") || r.Path == "/security/contacts"
		if watched && r.Allows(apitypes.AccountRoleReadOnly) {
			t.Errorf("%s: read-only accounts never see watched and threat ranges (D-26)", at)
		}
		change := r.Method == "PUT" || (r.Method == "POST" && strings.HasPrefix(r.Operation, "create"))
		if change && r.Area == "define" && r.Allows(apitypes.AccountRoleReadOnly) {
			t.Errorf("%s: a read-only account changes nothing", at)
		}
		if change && strings.HasPrefix(r.Path, "/organizations") && r.Role != apitypes.AccountRoleAdmin {
			t.Errorf("%s: only admins change organizations (D-22)", at)
		}
	}
}

// A limit that names an option names one that exists.
func TestLimitsNameOptions(t *testing.T) {
	var doc struct {
		Paths map[string]map[string]struct {
			Limits map[string]any `json:"x-limits"`
		}
	}
	if err := json.Unmarshal(OpenAPI, &doc); err != nil {
		t.Fatal(err)
	}
	options := map[string]bool{}
	for _, o := range config.Options() {
		options[o.Key] = true
	}
	name := regexp.MustCompile(`^[a-z]+\.[a-z_]+$`)
	found := 0
	for path, verbs := range doc.Paths {
		for verb, op := range verbs {
			for what, v := range op.Limits {
				if text, ok := v.(string); ok && name.MatchString(text) {
					found++
					if !options[text] {
						t.Errorf("%s %s: the limit of %s names the option %s, which does not exist", verb, path, what, text)
					}
				}
			}
		}
	}
	if found == 0 {
		t.Error("no limit names an option")
	}
}

// A pin and a panel name routes by their operationId, and each one exists and answers with info: a kept number then
// says how complete it was.
func TestPinsAndPanelsNameRoutes(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromData(OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	withInfo := map[string]bool{"getCoverage": true, "getLoss": true, // these two are the coverage itself
		"getBothSides": true} // two answers, each with info
	for _, item := range doc.Paths.Map() {
		for _, op := range item.Operations() {
			if ok := op.Responses.Value("200"); ok != nil && ok.Value.Content.Get("application/json") != nil {
				if s := ok.Value.Content.Get("application/json").Schema.Value; s.Properties["info"] != nil {
					withInfo[op.OperationID] = true
				}
			}
		}
	}
	for _, name := range []string{"PinInput", "Panel"} {
		sources := doc.Components.Schemas[name].Value.Properties["source"].Value.Enum
		if len(sources) == 0 {
			t.Errorf("%s has no sources", name)
		}
		for _, s := range sources {
			if !withInfo[s.(string)] {
				t.Errorf("%s: %v is no route that answers with info", name, s)
			}
		}
	}
}

// Every question of a dashboard that flo ships is one that a read-only account may ask, and fits the contract.
func TestShippedDashboards(t *testing.T) {
	boards, err := Dashboards()
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	for _, b := range append(slices.Clone(boards.BuiltIn), boards.Templates...) {
		if b.Key == "" || b.Name == "" || keys[b.Key] || len(b.Content.Panels) == 0 {
			t.Errorf("%q has no key of its own, no name or no panel", b.Key)
		}
		keys[b.Key] = true
		for _, p := range b.Content.Panels {
			if p.Source != "" {
				continue
			}
			q := model.Question{View: p.Query.View, Terms: p.Query.Selection, GroupBy: p.Query.GroupBy}
			if err := (model.Viewer{Role: model.ReadOnly}).Check(q); err != nil || !p.Query.Kind.Valid() || !p.Query.Measure.Valid() {
				t.Errorf("%s %s: %v", b.Key, p.Id, err)
			}
		}
	}
	if !keys["network-today"] {
		t.Error("the wall display Network today is missing")
	}
}
