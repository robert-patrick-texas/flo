package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robert-patrick-texas/flo"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/client"
)

func TestVersionAndHelp(t *testing.T) {
	out, _, code := runMock(t, "", "--version")
	if code != ExitOK || !strings.HasPrefix(out, "flo ") {
		t.Errorf("--version gave %q and %d", out, code)
	}
	if out, _, code = runMock(t, "", "--help"); code != ExitOK || !strings.Contains(out, "--output") {
		t.Errorf("--help gave %q and %d", out, code)
	}
}

func TestExitCodes(t *testing.T) {
	for _, c := range []struct {
		err  error
		want int
	}{
		{errors.New("something"), ExitFailed},
		{usage("no such site"), ExitUsage},
		{apitypes.Problem{Status: 403}, ExitRefused},
		{fmt.Errorf("asking: %w", apitypes.Problem{Status: 401}), ExitRefused},
		{apitypes.Problem{Status: 503}, ExitFailed},
		{fmt.Errorf("%w at /run", client.ErrAway), ExitAway},
	} {
		if got := exitCode(c.err); got != c.want {
			t.Errorf("%v ends with %d, want %d", c.err, got, c.want)
		}
	}
	if _, errOut, code := runMock(t, "", "nothing"); code != ExitUsage || errOut == "" {
		t.Errorf("an unknown command ended with %d and said %q", code, errOut)
	}
	if _, errOut, code := runMock(t, "", "--nothing"); code != ExitUsage || !strings.Contains(errOut, "flo --help") {
		t.Errorf("an unknown flag ended with %d and said %q", code, errOut)
	}
}

func TestASuggestionHasNoBrokenCharacter(t *testing.T) {
	if _, errOut, _ := runMock(t, "", "export"); !strings.HasSuffix(errOut, "Did you mean this?\n import\n\n") {
		t.Errorf("it says %q", errOut)
	}
}

// A command that only holds others never ends with 0: a script would go on as if the work were done.
func TestAMistypedSubcommandIsAMistake(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"spool", "drian"}, `unknown command "drian" for "flo spool"`},
		{[]string{"spool"}, "flo spool --help"},
		{[]string{"completion", "bsh"}, `unknown command "bsh" for "flo completion"`},
	} {
		if out, errOut, code := runMock(t, "", c.args...); code != ExitUsage || out != "" || !strings.Contains(errOut, c.want) {
			t.Errorf("%v gave %q, %q and %d", c.args, out, errOut, code)
		}
	}
	for _, args := range [][]string{{"spool", "--help"}, {"help", "spool"}, {}} {
		if out, _, code := runMock(t, "", args...); code != ExitOK || !strings.Contains(out, "Usage:") {
			t.Errorf("%v gave %q and %d", args, out, code)
		}
	}
}

func TestEachCommandHasAGroupAndAnExample(t *testing.T) {
	for _, c := range New(&App{}).Commands() {
		if c.Name() == "help" || c.Name() == "completion" {
			continue
		}
		if c.GroupID == "" || c.Short == "" || (c.Example == "" && !c.HasSubCommands()) {
			t.Errorf("flo %s needs a group, a short text and an example", c.Name())
		}
	}
}

var table = Table{
	Columns: []Column{{Name: "site"}, {Name: "bits_per_second", Title: "RATE", Show: func(v any) string { return fmt.Sprintf("%.1f Gbps", v.(float64)/1e9) }}},
	Rows:    [][]any{{"S01", 1.5e9}, {"=cmd()", 12e9}, {"bad\x1b[2J", nil}},
	Notes:   []string{"Coverage 98%"},
}

func TestPrint(t *testing.T) {
	for format, want := range map[string]string{
		"table": "SITE          RATE\nS01       1.5 Gbps\n=cmd()   12.0 Gbps\nbad\ufffd[2J  -\n\nCoverage 98%\n",
		"jsonl": "{\"site\":\"S01\",\"bits_per_second\":1500000000}\n{\"site\":\"=cmd()\",\"bits_per_second\":12000000000}\n{\"site\":\"bad\\u001b[2J\",\"bits_per_second\":null}\n",
		"csv":   "site,bits_per_second\nS01,1500000000\n'=cmd(),12000000000\nbad\x1b[2J,\n",
		"json":  "{\n  \"a\": 1\n}\n",
	} {
		var out, errOut bytes.Buffer
		a := &App{Out: &out, Err: &errOut, format: format}
		if err := a.Print(map[string]int{"a": 1}, table); err != nil {
			t.Fatal(err)
		}
		if out.String() != want {
			t.Errorf("%s:\n%q\nwant\n%q", format, out.String(), want)
		}
		if rowsOnly := format == "jsonl" || format == "csv"; rowsOnly != (errOut.String() == "Coverage 98%\n") {
			t.Errorf("%s: %q on standard error", format, errOut.String())
		}
	}
}

func TestACommandAsksTheAPI(t *testing.T) {
	want := "program,server,time_zone\n" + flo.Version() + ",1.2.3,America/New_York\n"
	if out, errOut, code := runMock(t, "", "version", "-o", "csv"); code != ExitOK || out != want {
		t.Errorf("got %q, %q and %d", out, errOut, code)
	}
	if _, errOut, code := runMock(t, "state=failed", "version"); code != ExitFailed || !strings.Contains(errOut, "Try again in a minute.") {
		t.Errorf("a failure gave %q and %d", errOut, code)
	}
}

func TestVersionGivesUpSoon(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		silent := httptest.NewTestServer(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
		usual := http.DefaultTransport
		defer func() { http.DefaultTransport = usual }()
		http.DefaultTransport = silent.Client().Transport // the client takes its connections from there
		var out, errOut bytes.Buffer
		ctx, stop := context.WithTimeout(t.Context(), time.Hour) // the test ends, whatever the client does
		defer stop()
		start := time.Now()
		code := Run(ctx, &App{Out: &out, Err: &errOut, api: client.Server("http://flo.example.com", "")}, []string{"version"})
		if took := time.Since(start); code != ExitAway || took > 15*time.Second {
			t.Errorf("after %s it ended with %d: %s", took, code, &errOut)
		}
	})
}

func TestATokenNeverGoesOverThePlainNetwork(t *testing.T) {
	for server, safe := range map[string]bool{"https://flo.example.com": true, "https://192.0.2.10:8443/flo": true, "http://127.0.0.1:8480": true, "http://[::1]:8480": true, "http://localhost:8480": true,
		"http://flo.example.com": false, "http://192.0.2.10": false, "http://127.0.0.1.example.com": false, "flo.example.com": false, "ftp://flo.example.com": false, "": false} {
		if err := safeServer(server); (err == nil) != safe || err != nil && exitCode(err) != ExitUsage {
			t.Errorf("%q: %v", server, err)
		}
	}
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("made-up"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := Run(t.Context(), &App{Out: &out, Err: &errOut}, []string{"status", "--server", "http://flo.example.com", "--token-file", token}); code != ExitUsage || !strings.Contains(errOut.String(), "https://") {
		t.Errorf("it ended with %d: %s", code, &errOut)
	}
}
