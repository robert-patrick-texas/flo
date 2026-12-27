package api

import (
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// TestTheEffectOfARule: a dry run says how many alerts there are by the rule now, and warns of many.
func TestTheEffectOfARule(t *testing.T) {
	b := newBench(t)
	in := apitypes.AlertRuleInput{Name: "Scans", Kind: "fan-out", Severity: "warning", Enabled: true, Content: apitypes.RuleContent{Contacts: 500}}
	if e := made[apitypes.Effect](b, b.operator, "POST", "/alert-rules?dry_run=true", in); !strings.HasSuffix(e.Summary, " 2 things are wrong now by this rule.") || len(e.Warnings) != 0 {
		t.Errorf("a few: %+v", e)
	}
	in.Content.Contacts = 5
	if e := made[apitypes.Effect](b, b.operator, "POST", "/alert-rules?dry_run=true", in); len(e.Warnings) != 1 || !strings.HasPrefix(e.Warnings[0], "200 things are wrong now by this rule") {
		t.Errorf("many: %+v", e)
	}
	r := made[apitypes.AlertRule](b, b.operator, "POST", "/alert-rules", in)
	if r.Name != "Scans" || r.Content.Contacts != 5 {
		t.Errorf("saved: %+v", r)
	}
	in.Enabled = false
	if e := made[apitypes.Effect](b, b.operator, "PUT", "/alert-rules/"+text(r.Id)+"?revision=1&dry_run=true", in); len(e.Warnings) != 0 || strings.Contains(e.Summary, "wrong now") {
		t.Errorf("a rule that is off: %+v", e)
	}
}
