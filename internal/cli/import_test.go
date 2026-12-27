package cli

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

const (
	planHead = `{"id":42,"kind":"ranges","name":"ranges.csv","by":"root","at":"2026-12-26T14:00:00Z","source":{"kind":"","id":"","name":""},`
	planned  = planHead + `"state":"planned","plan":{"added":1,"changed":1,"removed":0,"same":7,"mistakes":[],"rows":[
		{"change":"added","object":"192.0.2.0/25","line":2,"after":{"site":"S01"}},{"change":"changed","object":"198.51.100.0/24","line":3,"before":{"site":"S01","class":"extranet","scope":"private"},"after":{"site":"S02","scope":"private"}}],
		"questions":[{"id":1,"kind":"range","object":"198.51.100.0/24","field":"site","winner":"flo","winner_value":"S01","loser":"ranges.csv","loser_value":"S02","first_at":"2026-12-26T14:00:00Z","accepted":false}],
		"effect":{"summary":"2 ranges change.","warnings":["192.0.2.0/25 has no organization."],"records_changed":12000,"bytes_day":1,"share_day":0.1,"used_by":[]}}}`
	nothing  = planHead + `"state":"planned","plan":{"added":0,"changed":0,"removed":0,"same":9,"mistakes":[],"rows":[],"questions":[],"effect":{"summary":"","warnings":[],"bytes_day":0,"share_day":0,"used_by":[]}}}`
	refused  = planHead + `"state":"refused","plan":{"added":0,"changed":0,"removed":0,"same":0,"mistakes":[{"line":14,"field":"prefix","message":"192.0.2.5/25 does not start a range."},{"field":"","message":"The file names S99 twice."}],"rows":[],"questions":[],"effect":{"summary":"","warnings":[],"bytes_day":0,"share_day":0,"used_by":[]}}}`
	checking = planHead + `"state":"checking"}`
	applied  = planHead + `"state":"applied","applied_at":"2026-12-26T14:01:00Z"}`
	backward = planHead + `"state":"rolled-back"}`
)

func TestImportAFile(t *testing.T) {
	const file = "testdata/ranges.csv"
	approval := strings.Replace(planned, `"state"`, `"needs_approval":"It would remove 8% of the ranges.","state"`, 1)
	for _, c := range []struct {
		name, plan, in, args string
		code                 int
		out, err             []string
		applies              bool
	}{
		{"yes", planned, "y\n", "", ExitOK, []string{"added    192.0.2.0/25     site: S01", "changed  198.51.100.0/24  class: extranet goes, site: S01 to S02", "1 added, 1 changed, 0 removed, 7 the same", "12,000 stored records would count",
			"Look at this: 192.0.2.0/25 has no organization.", `flo says "S01", and ranges.csv says "S02"`, "--replace-edits", "flo import rollback 42"}, []string{"Apply import 42? [y/N]"}, true},
		{"no", planned, "n\n", "", ExitFailed, nil, []string{"nothing is changed", "flo import apply 42"}, false},
		{"nobody", planned, "", "", ExitFailed, nil, []string{"nothing is changed"}, false},
		{"plan", planned, "y\n", "--plan", ExitOK, []string{"Nothing is changed yet. To apply it: flo import apply 42"}, nil, false},
		{"without a question", planned, "", "--yes", ExitOK, []string{"It is applied."}, nil, true},
		{"as JSON", planned, "", "--yes -o json", ExitOK, []string{`"state": "applied"`}, nil, true},
		{"nothing new", nothing, "y\n", "", ExitOK, []string{"9 the same"}, nil, false},
		{"mistakes", refused, "y\n", "--yes", ExitFailed, []string{"  14  prefix  192.0.2.5/25 does not start a range.", "The file names S99 twice."}, []string{"nothing of testdata/ranges.csv is taken: correct 2 mistakes"}, false},
		{"a look by a person", approval, "", "--yes", ExitFailed, []string{"It would remove 8% of the ranges."}, []string{"needs a look by a person", "flo import apply 42"}, false},
		{"a look by a person, who is there", approval, "y\n", "", ExitOK, []string{"It would remove 8% of the ranges."}, nil, true},
		{"no plan", planHead + `"state":"planned"}`, "y\n", "", ExitFailed, nil, []string{"did not say what import 42 changes"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			var sent apitypes.ImportInput
			var choice apitypes.ImportChoice
			applies := false
			own := routes{"POST /imports": keeps(t, &sent, says(202, checking)), "GET /imports/42": says(200, c.plan), "POST /imports/42/apply": keeps(t, &choice, says(200, applied))}
			apply := own["POST /imports/42/apply"]
			own["POST /imports/42/apply"] = func(w http.ResponseWriter, r *http.Request) { applies = true; apply(w, r) }
			out, errOut, code := runOver(t, own, "", c.in, append([]string{"import", "ranges", file}, strings.Fields(c.args)...)...)
			if code != c.code || applies != c.applies {
				t.Errorf("it ended with %d, applied: %v\n%s%s", code, applies, out, errOut)
			}
			holds(t, "output", out, c.out...)
			holds(t, "standard error", errOut, c.err...)
			if sent.Kind != "ranges" || sent.Name != "ranges.csv" || !strings.HasPrefix(sent.Content, "prefix,site\n") || sent.Replace {
				t.Errorf("it sent %+v", sent)
			}
		})
	}
}

func TestAnImportThatIsNotAppliedIsNoSuccess(t *testing.T) {
	own := routes{"POST /imports/42/apply": says(200, planned), "POST /imports/42/rollback": says(200, backward)}
	if out, errOut, code := runOver(t, own, "", "", "import", "apply", "42"); code != ExitFailed || out != "" || !strings.Contains(errOut, "is planned, and not applied") {
		t.Errorf("apply gave %q, %q and %d", out, errOut, code)
	}
	if out, errOut, code := runOver(t, own, "", "yes\n", "import", "rollback", "42"); code != ExitOK || !strings.Contains(out, "It is taken back.") {
		t.Errorf("rollback gave %q, %q and %d", out, errOut, code)
	}
	own["POST /imports/42/rollback"] = says(200, applied)
	if out, _, code := runOver(t, own, "", "", "import", "rollback", "42", "--yes"); code != ExitFailed || out != "" {
		t.Errorf("a rollback that did not happen gave %q and %d", out, code)
	}
}

func TestAFileThatCannotBeImported(t *testing.T) {
	dir := t.TempDir()
	latin, large := filepath.Join(dir, "latin.csv"), filepath.Join(dir, "large.csv")
	if err := os.WriteFile(latin, []byte("code,name\nS01,Caf\xe9\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(large, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(large, maxImport+1); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{latin: "is not UTF-8", large: "is larger than 32 MB"} {
		if _, errOut, code := runMock(t, "", "import", "sites", file, "--plan"); code != ExitFailed || !strings.Contains(errOut, want) {
			t.Errorf("%s gave %q and %d", file, errOut, code)
		}
	}
}

func TestImportASource(t *testing.T) {
	const sources = `{"items":[{"id":5,"kind":"infoblox","name":"Main"},{"id":6,"kind":"vakr","name":"One"},{"id":7,"kind":"vakr","name":"Two"}],"total":3}`
	hold := ""
	run := func(w http.ResponseWriter, r *http.Request) {
		hold = r.URL.Query().Get("hold")
		says(202, `{"job_id":41}`)(w, r)
	}
	of := func(id, at string) string {
		return strings.NewReplacer(`"source":{"kind":"","id":""`, `"source":{"kind":"source","id":"`+id+`"`, `"at":"2026-12-26T14:00:00Z"`, `"at":"`+at+`"`).Replace(planned)
	}
	own := routes{"GET /sources": says(200, sources), "POST /sources/5/run": run, "POST /sources/7/run": run, "GET /jobs/41": says(200, `{"id":41,"state":"done","created_at":"2026-12-26T13:59:00Z","summary":"Nothing is new."}`),
		"GET /imports": says(200, `{"items":[`+of("6", "2026-12-26T14:00:00Z")+","+of("5", "2026-12-26T14:00:00Z")+","+of("7", "2026-12-25T14:00:00Z")+`],"total":3}`)}
	out, errOut, code := runOver(t, own, "", "", "import", "infoblox", "--plan")
	if code != ExitOK || hold != "true" || !strings.Contains(out, "To apply it: flo import apply 42") {
		t.Errorf("it gave %q, %q and %d, with hold=%s", out, errOut, code, hold)
	}
	if _, errOut, code = runOver(t, own, "", "", "import", "vakr"); code != ExitUsage || !strings.Contains(errOut, "name one with --source") {
		t.Errorf("two sources of a kind gave %q and %d", errOut, code)
	}
	// The import of yesterday is not what this run did.
	if out, _, code = runOver(t, own, "", "", "import", "vakr", "--source", "Two"); code != ExitOK || hold != "false" || !strings.Contains(out, "Nothing is new.") || strings.Contains(out, "Import 42") {
		t.Errorf("a run without news gave %q and %d", out, code)
	}
}
