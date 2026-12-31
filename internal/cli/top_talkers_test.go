package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// TestTopTalkers: a person sees eight lists with units, and a script has the plain numbers of the same rows.
func TestTopTalkers(t *testing.T) {
	people, errOut, code := runMock(t, "", "top", "talkers", "--last", "1h")
	if code != ExitOK {
		t.Fatalf("it ended with %d: %s", code, errOut)
	}
	last := -1
	for _, list := range []string{"volume", "received", "sent", "packets", "connections", "clients", "destinations", "grew"} {
		at := strings.Index(people, "\n"+list+" ")
		if at <= last {
			t.Errorf("%s stands at %d, after %d:\n%s", list, at, last, people)
		}
		last = at
	}
	for _, text := range []string{"SERVER", " TB", "Nobody knows who began 2.0% of the traffic.", "the rows add up to more than the total", "give a larger --limit"} {
		if !strings.Contains(people, text) {
			t.Errorf("no %q in:\n%s", text, people)
		}
	}
	csv, _, _ := runMock(t, "", "top", "talkers", "--by", "sites", "--limit", "3", "-o", "csv")
	rows := strings.Split(strings.TrimSpace(csv), "\n")
	if len(rows) != 1+8*3 || !strings.HasPrefix(rows[0], "list,near.site,") || !strings.HasSuffix(rows[0], ",value,before") || !strings.HasPrefix(rows[3], "volume,") || strings.Contains(csv, "TB") {
		t.Errorf("%d rows:\n%s", len(rows), csv)
	}
	if _, errOut, code := runMock(t, "", "top", "talkers", "--view", "outside"); code != ExitUsage || !strings.Contains(errOut, "has no --view") {
		t.Errorf("--view ended with %d: %s", code, errOut)
	}
	if _, errOut, code := runMock(t, "", "top", "talkers", "--limit", "51"); code != ExitUsage || !strings.Contains(errOut, "1 to 50") {
		t.Errorf("--limit 51 ended with %d: %s", code, errOut)
	}
	if hosts, _, code := runMock(t, "", "top", "hosts", "--last", "1h"); code != ExitOK || !strings.Contains(hosts, "Total") {
		t.Errorf("flo top hosts ended with %d: %s", code, hosts)
	}
}

// TestWhatTopTalkersAsks: each option arrives, and what a list lacks is said once for all lists that lack the same.
func TestWhatTopTalkersAsks(t *testing.T) {
	var asked apitypes.TopTalkersQuery
	own := routes{"POST /top-talkers": func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &asked); err != nil {
			t.Error(err)
		}
		lack := `{"rows":[],"more":false,"about":true,"note":"The answer would read too many flows. Choose a shorter period."}`
		some := `{"rows":[{"key":{"id":"101","name":"Backup"},"value":5000000000}],"more":false,"about":false}`
		info := `{"from":"2026-12-26T13:00:00Z","to":"2026-12-26T14:00:00Z","newest":"2026-12-26T14:00:00Z","resolution":"minute","coverage":{"status":"complete"}}`
		says(200, `{"volume":`+some+`,"received":{"rows":[],"more":false,"about":false},"sent":`+some+`,"packets":`+some+`,"connections":`+lack+`,"clients":`+lack+`,"destinations":`+lack+`,"grew":{"rows":[{"key":{"id":"101","name":"Backup"},"value":7,"before":0}],"more":false,"about":false,"note":"Not sure what grew. This period: 100% covered. The period before: 40.0% covered."},"both_ends":false,"info":`+info+`,"before":`+info+`}`)(w, r)
	}}
	out, errOut, code := runOver(t, own, "", "", "top", "talkers", "--by", "apps", "--site", "S01", "--direction", "in", "--limit", "7", "--period", "yesterday")
	if code != ExitOK || asked.By != "app" || asked.Limit != 7 || asked.Direction != "in" || asked.Time.Preset != "yesterday" || len(asked.Selection) != 1 {
		t.Errorf("it ended with %d %s and asked %+v", code, errOut, asked)
	}
	lines := strings.Split(out, "\n")
	if !slices.Contains(lines, "Received: none.") || !slices.Contains(lines, "Grew: Not sure what grew. This period: 100% covered. The period before: 40.0% covered.") || !slices.Contains(lines, "Connections, clients, destinations: The answer would read too many flows. Choose a shorter period.") || strings.Count(out, "too many flows") != 1 || strings.Contains(out, "add up to more") || strings.Contains(out, "--limit") || !strings.Contains(out, "5.00 GB") {
		t.Errorf("it says:\n%s", out)
	}
}
