package cli

import (
	"net/http"
	"strings"
	"testing"
)

const wouldGo = `{"before":"2026-12-20T00:00:00Z","days":1,"records":1,"oldest":"2026-12-19T00:00:00Z","newest":"2026-12-19T00:00:00Z","job_id":null,
	"summaries":[{"table":"Hosts by 5 minutes","before":"2026-12-20T00:00:00Z"},{"table":"Ranges by the hour","before":"2026-12-01T00:00:00Z"}]}`

// The question names the summaries, and the table says up to when each of them goes. The job says at the end what went.
func TestFlowsRemoveWithSummaries(t *testing.T) {
	var sent map[string]any
	own := routes{"POST /flows/remove": keeps(t, &sent, says(200, wouldGo, strings.Replace(wouldGo, "null", "41", 1))),
		"GET /jobs/41": says(200, `{"id":41,"state":"done","summary":"1 day of flow records went."}`)}
	out, errOut, code := runOver(t, own, "", "y\n", "flows", "remove", "--before", "2026-12-20", "--summaries", "--reason", "Space")
	if code != ExitOK || sent["summaries"] != true || sent["reason"] != "Space" {
		t.Errorf("%d, and it sent %v", code, sent)
	}
	holds(t, "the table", out, `Of the summary "Ranges by the hour", all before 2026-12-01 00:00:00 goes too.`, "Times are in UTC.", "1 day of flow records went.")
	holds(t, "the question", errOut, "Remove 1 day of flow records (1 record) and the older part of 2 summaries for good? [y/N]")
}

// What is not there is not asked about, and nothing is sent but the dry run.
func TestFlowsRemoveWithNothingToRemove(t *testing.T) {
	asked := 0
	own := routes{"POST /flows/remove": func(w http.ResponseWriter, r *http.Request) {
		if asked++; r.URL.Query().Get("dry_run") != "true" {
			t.Error("it asked for more than a dry run")
		}
		says(200, `{"before":"2026-12-20T00:00:00Z","days":0,"records":0,"oldest":null,"newest":null,"job_id":null}`)(w, r)
	}}
	out, errOut, code := runOver(t, own, "", "", "flows", "remove", "--before", "2026-12-20", "--reason", "Space")
	if code != ExitOK || asked != 1 || errOut != "" {
		t.Errorf("%d after %d questions: %s", code, asked, errOut)
	}
	holds(t, "the table", out, "Nothing is changed.")
}

// flo-api knows the time, and the command gives its words.
func TestFlowsRemoveOfTheFuture(t *testing.T) {
	own := routes{"POST /flows/remove": says(400, `{"code":"invalid","status":400,"title":"Something in the request is wrong.","fields":[{"field":"before","message":"is in the future"}]}`)}
	_, errOut, code := runOver(t, own, "", "", "flows", "remove", "--before", "2027-06-01", "--reason", "Space", "--yes")
	if code == ExitOK {
		t.Error("it went on")
	}
	holds(t, "the error", errOut, "before", "is in the future")
}
