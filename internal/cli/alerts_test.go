package cli

import (
	"strings"
	"testing"
)

// No alert is good news only while flo can judge each rule.
func TestARuleThatNobodyCanJudge(t *testing.T) {
	const why = "Flows are missing in the last minutes."
	own := routes{"GET /alerts": says(200, `{"items":[],"total":0}`),
		"GET /alert-rules": says(200, `{"items":[{"id":1,"name":"All traffic","enabled":true,"problem":"`+why+`"},{"id":2,"name":"Backup","enabled":true},{"id":3,"name":"Off","enabled":false,"problem":"x"}],"total":3}`)}
	out, _, code := runOver(t, own, "", "", "alerts", "list")
	if code != ExitOK {
		t.Errorf("it ended with %d", code)
	}
	holds(t, "alerts list", out, "No open alert to show here.", "flo cannot judge 1 of 2 rules now", "flo alerts rules")
	out, _, _ = runOver(t, own, "", "", "alerts", "rules")
	holds(t, "alerts rules", out, "All traffic: "+why)
	if out, _, _ = runOver(t, own, "", "", "alerts", "rules", "-o", "csv"); !strings.Contains(out, "opened_week,in_words,problem,id\n") || !strings.Contains(out, why) {
		t.Errorf("as CSV:\n%s", out)
	}
	own["GET /alert-rules"] = says(200, `{"items":[{"id":2,"name":"Backup","enabled":true}],"total":1}`)
	if out, _, _ = runOver(t, own, "", "", "alerts", "list"); out != "No open alert to show here.\n" {
		t.Errorf("with rules that work:\n%s", out)
	}
}
