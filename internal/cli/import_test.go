package cli

import (
	"encoding/json"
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
	edited   = planHead + `"state":"planned","plan":{"added":0,"changed":0,"removed":0,"same":9,"mistakes":[],"rows":[],"questions":[{"id":1,"kind":"site","object":"S04","field":"name","winner":"flo","winner_value":"Named on the page","loser":"e.csv","loser_value":"Named in the file","first_at":"2026-12-26T14:00:00Z","accepted":false}],"effect":{"summary":"","warnings":[],"used_by":[]}}}`
	refused  = planHead + `"state":"refused","plan":{"added":0,"changed":0,"removed":0,"same":0,"mistakes":[{"line":14,"field":"prefix","message":"192.0.2.5/25 does not start a range."},{"field":"","message":"The file names S99 twice."}],"rows":[],"questions":[],"effect":{"summary":"","warnings":[],"bytes_day":0,"share_day":0,"used_by":[]}}}`
	checking = planHead + `"state":"checking"}`
	applied  = planHead + `"state":"applied","applied_at":"2026-12-26T14:01:00Z","settings_version":58}`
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
		{"yes", planned, "y\n", "", ExitOK, []string{"added    192.0.2.0/25     site: S01", "changed  198.51.100.0/24  class: extranet goes, site: S01 to S02", "1 added, 1 changed, 0 removed, 7 the same", "12,000 stored records of these interfaces would count in another way. Counting the past again can also correct other routers.",
			"Look at this: 192.0.2.0/25 has no organization.", `flo says "S01", and ranges.csv says "S02"`, "--replace-edits", "flo import rollback 42"}, []string{"Apply import 42? [y/N]"}, true},
		{"no", planned, "n\n", "", ExitFailed, nil, []string{"nothing is changed", "flo import apply 42"}, false},
		{"nobody", planned, "", "", ExitFailed, nil, []string{"nothing is changed"}, false},
		{"plan", planned, "y\n", "--plan", ExitOK, []string{"Nothing is changed yet. To apply it: flo import apply 42"}, nil, false},
		{"without a question", planned, "", "--yes", ExitOK, []string{"It is applied."}, nil, true},
		{"over what people changed", planned, "", "--yes --replace-edits", ExitOK, []string{"It is applied."}, nil, true},
		{"only what people changed", edited, "", "--yes --replace-edits", ExitOK, []string{"It is applied."}, nil, true},
		{"only what people changed, which stays", edited, "", "--yes", ExitOK, []string{"They stay, unless you apply the import with --replace-edits."}, nil, false},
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
			if edits := strings.Contains(c.args, "--replace-edits"); choice.ReplaceEdits != edits {
				t.Errorf("replace what people changed: %v, want %v", choice.ReplaceEdits, edits)
			}
			if sent.Kind != "ranges" || sent.Name != "ranges.csv" || !strings.HasPrefix(sent.Content, "prefix,site\n") || sent.Replace {
				t.Errorf("it sent %+v", sent)
			}
		})
	}
}

// The API gives the reason in the import and in its effect. A person reads it once.
func TestThePlanSaysItsReasonOnce(t *testing.T) {
	const why = "It would remove 8% of the ranges."
	plan := strings.NewReplacer(`"state"`, `"needs_approval":"`+why+`","state"`, `"effect":{`, `"effect":{"needs_approval":"`+why+`",`).Replace(planned)
	if out, _, _ := runOver(t, routes{"GET /imports/42": says(200, plan)}, "", "", "import", "show", "42"); strings.Count(out, why) != 1 {
		t.Errorf("not once:\n%s", out)
	}
}

// The summary of flo-api has the numbers of the plan too.
func TestThePlanSaysItsNumbersOnce(t *testing.T) {
	plan := strings.Replace(planned, "2 ranges change.", "Import of ranges.csv. 1 added, 1 changed, 0 removed. 1 new range.", 1)
	out, _, _ := runOver(t, routes{"GET /imports/42": says(200, plan)}, "", "", "import", "show", "42")
	if strings.Count(out, "1 added") != 1 || !strings.Contains(out, "\nImport of ranges.csv. 1 new range.\n") {
		t.Errorf("not once:\n%s", out)
	}
	plan = strings.Replace(strings.Replace(plan, "1 added", "1,108 added", 1), `"added":1`, `"added":1108`, 1)
	if out, _, _ := runOver(t, routes{"GET /imports/42": says(200, plan)}, "", "", "import", "show", "42"); strings.Count(out, "1,108 added") != 1 || strings.Contains(out, "csv. 1,108") {
		t.Errorf("a large number is not there once:\n%s", out)
	}
}

func TestTheAnswerToApplyHasTheNumbers(t *testing.T) {
	own := routes{"POST /imports/42/apply": says(200, strings.Replace(planned, `"state":"planned"`, `"state":"applied"`, 1))}
	out, _, _ := runOver(t, own, "", "", "import", "apply", "42")
	// Names of hosts are in no version of the settings.
	holds(t, "output", out, "Import 42 (applied): 1 added, 1 changed, 0 removed, 7 the same.", "It is applied. flo cannot take it back.")
}

// Each command that asks takes -y for --yes.
func TestYesIsOneFlag(t *testing.T) {
	root := New(&App{})
	for _, c := range append(leaves(root), root.Commands()...) { // flo demo works alone and has commands of its own
		if yes := c.Flags().Lookup("yes"); yes != nil && (yes.Shorthand != "y" || yes.Usage != "do not ask") {
			t.Errorf("%s has --yes without -y", c.CommandPath())
		}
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

// One run of vakr makes two imports: its interfaces, and the new pairs of routers. The first alone would hide what decides what counts.
func TestASourceThatMakesTwoImports(t *testing.T) {
	of := func(id, state, plan string) string {
		return `{"id":` + id + `,"kind":"source","name":"vakr","by":"flo","at":"2026-12-26T14:00:00Z","source":{"kind":"source","id":"6","name":"vakr"},"state":"` + state + `","plan":` + plan + `}`
	}
	const routers = `{"added":2,"changed":0,"removed":0,"same":0,"mistakes":[],"rows":[{"change":"added","object":"s02-wan-r01","line":0,"after":{"site":"S02"}}],"questions":[],"effect":{"summary":"","warnings":[],"used_by":[]}}`
	const interfaces = `{"added":0,"changed":40,"removed":0,"same":0,"mistakes":[],"rows":[{"change":"changed","object":"s01-wan-r01:Te0/0/0","line":0,"before":{"role":"hosts"},"after":{"role":"wan"}}],"questions":[],"effect":{"summary":"","warnings":[],"used_by":[]}}`
	own := routes{"GET /sources": says(200, `{"items":[{"id":6,"kind":"vakr","name":"vakr"}],"total":1}`), "POST /sources/6/run": says(202, `{"job_id":41}`),
		"GET /jobs/41": says(200, `{"id":41,"state":"done","created_at":"2026-12-26T13:59:00Z","summary":"vakr: 40 to change. vakr: 2 to add."}`), "GET /imports": says(200, `{"items":[`+of("52", "planned", routers)+","+of("51", "planned", interfaces)+`],"total":2}`)}
	out, errOut, code := runOver(t, own, "", "", "import", "vakr", "--plan")
	if code != ExitOK {
		t.Errorf("it ended with %d: %s", code, errOut)
	}
	holds(t, "output", out, "    51  changed  s01-wan-r01:Te0/0/0  role: hosts to wan", "    52  added    s02-wan-r01          site: S02", "vakr: 40 to change. vakr: 2 to add.", "Import 51 (planned): 0 added, 40 changed", "flo import apply 51", "Import 52 (planned): 2 added", "flo import apply 52")
	out, _, _ = runOver(t, own, "", "", "import", "vakr", "--plan", "-o", "json")
	var run struct {
		Job     apitypes.Job
		Imports []apitypes.Import
	}
	if err := json.Unmarshal([]byte(out), &run); err != nil || len(run.Imports) != 2 || run.Job.Id != 41 {
		t.Errorf("as JSON (%v):\n%s", err, out)
	}
	mistakes := `{"added":0,"changed":0,"removed":0,"same":0,"mistakes":[{"field":"site","message":"There is no site S99."}],"rows":[]}`
	own["GET /imports"] = says(200, `{"items":[`+of("52", "refused", mistakes)+","+of("51", "applied", interfaces)+`],"total":2}`)
	out, errOut, code = runOver(t, own, "", "", "import", "vakr")
	if code != ExitFailed || !strings.Contains(errOut, "import 52 of vakr is not taken: 1 mistake") {
		t.Errorf("a refusal ended with %d: %s", code, errOut)
	}
	holds(t, "output", out, "52  mistake  site", "There is no site S99.", "Import 51 (applied)")
}
