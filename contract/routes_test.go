package contract

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/config"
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
