package cli

import (
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/mockapi"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// The flags become the words of the search box. The parser of flo-api itself must read them as they were meant.
func TestTheFlagsAreWordsOfTheSearchBox(t *testing.T) {
	clock := new(model.TestClock)
	clock.Set(mockapi.Now)
	parser := query.New(query.Options{Settings: fake.Settings{S: fake.Network()}, Clock: clock,
		Directory: fake.Directory{Hosts: map[netip.Addr]string{netip.MustParseAddr("198.18.0.10"): "s01-ws-010.example.com"}}})
	for _, c := range []struct{ args, want string }{
		{"--site S01", "site is 101"},
		{"--site S01,S02", "site is 101,102"},
		{"--host 192.0.2.25", "host is 192.0.2.25"},
		{"--host 2001:db8::1", "host is 2001:db8::1"},
		{"--host 192.0.2.25,192.0.2.0/28", "address is 192.0.2.25,192.0.2.0/28"},
		{"--host 2001:db8:42::/48", "address is 2001:db8:42::/48"},
		{"--host s01-ws-010", "host is 198.18.0.10"},
		{"--circuit S01~main", "circuit is 801"},
		{"--circuit S01~main,S02~main", "circuit is 801,802"},
		{"--interface s01-wan-r01:Te0/0/0 --port 443,445", "port is 443,445; interface is 501"},
		{`--circuit "S01~main",S02~main`, "circuit is 801,802"},
		{"--site S01,~S02", "site is 101,102"},
		{"--app backup --org ops-field --label contractors", "app is 104; organization is 102; label is 101"},
		{"--group internet-business --provider microsoft-365 --tag teams-unmarked --region west", "region is 101; group is 101; provider is 1301; tag is 101"},
		{"--site S01 --search -app:backup~>1GB~far.site:DC1", "site is 101; app not 104; bytes over 1000000000; far.site is 201"},
	} {
		var got []string
		own := routes{"POST /search/parse": func(w http.ResponseWriter, r *http.Request) {
			var in apitypes.SearchText
			if err := apitypes.Read(r.Body, &in, true); err != nil {
				t.Error(err)
			}
			out, err := parser.Parse(r.Context(), model.Viewer{Key: "root", Role: model.Admin}, in.Text)
			if err != nil {
				t.Error(err)
				return
			}
			for _, term := range out.Terms {
				got = append(got, fmt.Sprintf("%s %s %s", term.Field, max(string(term.Op), "is"), strings.Join(term.Values, ",")))
			}
			_ = apitypes.Write(w, out) // the command says so
		}}
		_, errOut, code := runOver(t, own, "", "", append([]string{"flows", "--limit", "1"}, cutAtSpaces(c.args)...)...)
		if joined := strings.Join(got, "; "); code != ExitOK || joined != c.want {
			t.Errorf("%s means %q, want %q (%d: %s)", c.args, joined, c.want, code, errOut)
		}
	}
}

// The router that counts the traffic into a site stands in a data center. So a question about a router reads what it saw.
func TestTheViewFollowsTheSelection(t *testing.T) {
	for _, c := range []struct{ args, want string }{
		{"--site S01", "counted"}, {"--router 301", "interface"}, {"--circuit 801", "interface"}, {"--search role:wan", "interface"}, {"--view counted --router 301", "interface"},
		{"--view outside", "outside"}, {"--view outside --router 301", "outside"},
	} {
		var q apitypes.Query
		own := routes{"POST /query": keeps(t, &q, says(503, `{"code":"busy","title":"Enough.","next":"","status":503}`))}
		runOver(t, own, "", "", append([]string{"top", "apps"}, strings.Fields(c.args)...)...)
		if string(q.View) != c.want {
			t.Errorf("%s asks for the view %q, want %q", c.args, q.View, c.want)
		}
	}
}

// The mock holds each question against the rules of contract/query.md, as flo-api does.
func TestEachRankingIsAQuestionThatFloAnswers(t *testing.T) {
	for _, x := range things {
		args := []string{"top", x.word, "--limit", "1", "-o", "csv"}
		if slices.Contains(ofRouters, x.field) {
			args = append(args, "--search", "role:wan")
		}
		if out, errOut, code := runMock(t, "", args...); code != ExitOK || strings.Count(out, "\n") != 2 {
			t.Errorf("%v gave %q, %q and %d", args, out, errOut, code)
		}
	}
	if got, err := columnsOf("data-centers,apps"); err != nil || !slices.Equal(got, []string{"near.site", centers, "app"}) {
		t.Errorf("data centers without their sites are %q, %v", got, err)
	}
}

// A rate by the hour has no rest: without a word, ten hours would look like all.
func TestARateByTheHourSaysThatRowsAreCut(t *testing.T) {
	row := `{"key":[{"id":"9","name":"09:00"}],"in":1,"out":1}`
	own := routes{"POST /query": says(200, `{"measure":"bits_per_second","columns":["hour"],"total":{"key":[],"in":1,"out":1},"rest":null,"rows":[`+row+","+row+`],"info":{"coverage":{"status":"complete","share":1}}}`)}
	const said = "There can be more rows"
	if out, _, _ := runOver(t, own, "", "", "top", "hours", "--measure", "bits_per_second", "--limit", "2"); !strings.Contains(out, said) {
		t.Errorf("rows are cut, and it says nothing:\n%s", out)
	}
	if out, _, _ := runOver(t, own, "", "", "top", "hours", "--measure", "bits_per_second"); strings.Contains(out, said) {
		t.Errorf("nothing is cut, and it says so:\n%s", out)
	}
}

func TestWhatIsNotKnownIsNeverZero(t *testing.T) {
	answer := `{"measure":"bytes","columns":["app"],"total":{"key":[],"in":null,"out":5},"rest":{"count":0,"row":{"key":[],"in":null,"out":null}},
		"rows":[{"key":[{"id":"1","name":"One"}],"in":null,"out":5,"before_in":3,"before_out":0},{"key":[{"id":"2","name":"Two"}],"in":1,"out":1,"before_in":0,"before_out":0},{"key":[{"id":"3","name":"Three"}],"in":0,"out":0,"before_in":2,"before_out":2}],
		"info":{"from":"2026-12-26T14:00:00Z","to":"2026-12-26T15:00:00Z","seconds_in":0,"seconds_out":3600,"resolution":"minute","newest":"2026-12-26T14:59:00Z","age_seconds":60,"settings_version":1,"demo":true,"took_ms":1,
			"coverage":{"status":"incomplete","share":0.5,"lost":0.002,"silent":[],"notes":["S77 is not connected yet."]}},
		"before":{"from":"2026-12-25T14:00:00Z","to":"2026-12-25T15:00:00Z","coverage":{"status":"complete","share":1,"lost":0,"silent":[],"notes":[]}}}`
	own := routes{"POST /query": says(200, answer)}
	out, errOut, code := runOver(t, own, "", "", "compare", "apps")
	if code != ExitOK {
		t.Fatalf("it ended with %d: %s", code, errOut)
	}
	lines := strings.Split(out, "\n")
	for i, want := range []string{"", "One - 5 bytes - 3 bytes - -", "Two 1 bytes 1 bytes 2 bytes 0 bytes +2 bytes new", "Three 0 bytes 0 bytes 0 bytes 4 bytes -4 bytes -100%", "Total - 5 bytes - - - -"} {
		if got := strings.Join(strings.Fields(lines[i]), " "); i > 0 && got != want {
			t.Errorf("line %d is %q, want %q", i, got, want)
		}
	}
	holds(t, "notes", out, "50.0% covered.", "Lost on the way to flo: 0.2% of the records.", "S77 is not connected yet.", "demo network", "The changes are not sure")
	out, _, _ = runOver(t, own, "", "", "compare", "apps", "-o", "csv")
	if rows := strings.Split(out, "\n"); !slices.Contains(rows, "One,,1,,5,,3,,") || !slices.Contains(rows, "Two,,2,1,1,2,0,2,") {
		t.Errorf("as CSV:\n%s", out)
	}
}

// A router can be silent several times, so the number of silences is not that of routers.
func TestTheSilencesThatAreNotNamed(t *testing.T) {
	twice := []apitypes.Silence{{Router: apitypes.Ref{Name: "r1"}}, {Router: apitypes.Ref{Name: "r1"}}}
	for times, want := range map[int]string{6: "More silences that are not named here: 2.", mostSilent / 2: "More silences that are not named here: 190 or more."} {
		notes := coverageNotes(apitypes.Coverage{Silent: slices.Repeat(twice, times)}, time.UTC)
		if len(notes) != 1+maxSilent+1 || notes[len(notes)-1] != want {
			t.Errorf("%d silences of one router give %q, want %q at the end", 2*times, notes, want)
		}
	}
}

// A name can hold a comma. In quotes it is one name, and the parser of flo-api reads it so.
func TestANameWithAComma(t *testing.T) {
	for typed, want := range map[string]string{`"Voice, Video"`: `"Voice, Video"`, `"Voice, Video",Guests`: `"Voice, Video",Guests`, "Voice, Video": "Voice,Video", `5" disk`: `"5"" disk"`, `"a ""b"", c"`: `"a ""b"", c"`} {
		if got := quoted(typed); got != want {
			t.Errorf("%s becomes %s, want %s", typed, got, want)
		}
	}
	own := routes{"POST /search/parse": says(200, `{"terms":[],"chips":[],"mistakes":[{"start":0,"end":5,"message":"There is no label external."}]}`)}
	if _, errOut, code := runOver(t, own, "", "", "top", "apps", "--label", "Contractors, external"); code != ExitUsage || !strings.Contains(errOut, `--label '"Voice, Video"'`) {
		t.Errorf("a name cut at its comma ended with %d: %s", code, errOut)
	}
	own = routes{"POST /search/suggest": says(200, `{"items":[{"ref":{"kind":"label","id":"1","name":"Voice, Video"},"text":"label:\"Voice, Video\"","start":0}]}`)}
	for typed, want := range map[string]string{"Voi": `"Voice, Video"`, `"Voice, V`: `"Voice, Video"`, `"Voice, Video",Vo`: `"Voice, Video","Voice, Video"`} {
		if out, _, _ := runOver(t, own, "", "", "__completeNoDesc", "top", "apps", "--label", typed); out != want+"\n:4\n" {
			t.Errorf("%s offers %q, want %q", typed, out, want)
		}
	}
}

// A network with many routers is seldom complete: only what is missing in a mass that matters makes a change unsure (P-20).
func TestAChangeIsSureWhenLittleIsMissing(t *testing.T) {
	const incomplete, unsure = apitypes.CoverageStatusIncomplete, "The changes are not sure"
	whole := apitypes.Coverage{Status: apitypes.CoverageStatusComplete, Share: new(1.0)}
	for _, x := range []struct {
		c    apitypes.Coverage
		sure bool
	}{{whole, true}, {apitypes.Coverage{Status: incomplete, Share: new(.9997)}, true}, {apitypes.Coverage{Status: incomplete, Share: new(.99)}, true},
		{apitypes.Coverage{Status: incomplete, Share: new(.989)}, false}, {apitypes.Coverage{Status: incomplete, Share: new(.999), Lost: .02}, false},
		{apitypes.Coverage{Status: incomplete, Share: new(1.0)}, false}, {apitypes.Coverage{Status: incomplete}, false}, {apitypes.Coverage{Status: apitypes.CoverageStatusNone}, false}} {
		for _, both := range [][2]apitypes.Coverage{{x.c, whole}, {whole, x.c}} {
			answer := apitypes.Answer{Info: apitypes.Info{Coverage: both[0]}, Before: apitypes.Info{Coverage: both[1]}}
			notes := strings.Join(rankNotes(answer, apitypes.Query{Compare: apitypes.Compare{With: apitypes.CompareWithDayBefore}}, asked{zone: time.UTC}), "\n")
			if strings.Contains(notes, unsure) == x.sure {
				t.Errorf("%+v: %s", both, notes)
			}
		}
	}
}

// Rows and "No data." together would say two things.
func TestRowsThatNobodyCanJudge(t *testing.T) {
	answer := apitypes.Answer{Info: apitypes.Info{Coverage: apitypes.Coverage{Status: apitypes.CoverageStatusNone, Share: new(0.0)}}}
	for rows, want := range [][]string{{"No data."}, {"nobody knows how large a part."}} {
		answer.Rows = make([]apitypes.Row, rows)
		if notes := strings.Join(rankNotes(answer, apitypes.Query{}, asked{zone: time.UTC}), "\n"); !strings.Contains(notes, want[0]) || rows > 0 && strings.Contains(notes, "No data") {
			t.Errorf("%d rows: %s", rows, notes)
		}
	}
}

func TestAnAmountWithItsUnit(t *testing.T) {
	for typed, want := range map[string]float64{"5": 5, "1e6": 1e6, "1GB": 1e9, "1.5 mb": 1.5e6, "0": 0} {
		if got, err := bytesOf(typed); got != want || err != nil {
			t.Errorf("%s is %g (%v)", typed, got, err)
		}
	}
	for _, typed := range []string{"", "GB", "-1GB", "1XB", "1e308PB", "NaN"} {
		if got, err := bytesOf(typed); err == nil {
			t.Errorf("%q is %g", typed, got)
		}
	}
}

func TestWhatHasAnotherMeaningIsRefused(t *testing.T) {
	for args, want := range map[string]string{
		"flows --host=-198.18.1.10":                     "-198.18.1.10 is not a host",
		"top sites,sites":                               "sites is there twice",
		"top sites,near.site":                           "near.site is there twice",
		"top apps --minimum NaN --with yesterday":       "must be a number of 0 or more",
		"top apps --minimum -5 --with yesterday":        "must be a number of 0 or more",
		"top apps --minimum 1e999 --with yesterday":     "must be a number of 0 or more",
		"top apps --minimum 5":                          "--minimum is about two periods",
		"top apps --limit 5 --export none/new.csv":      "give --limit or --export",
		"flows --limit 5 --export none/new.csv":         "give --limit or --export",
		"conversations --limit 5 --export none/new.csv": "give --limit or --export",
	} {
		if out, errOut, code := runMock(t, "", strings.Fields(args)...); code != ExitUsage || out != "" || !strings.Contains(errOut, want) {
			t.Errorf("%s gave %q, %q and %d", args, out, errOut, code)
		}
	}
}
