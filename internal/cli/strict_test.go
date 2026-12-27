package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// A script with a variable that is not set gives an empty option. Dropped without a word, a delete would take everything.
func TestAnEmptyOptionIsRefused(t *testing.T) {
	checked := 0
	for _, leaf := range leaves(New(&App{})) {
		leaf.InheritedFlags() // now Flags has those of flo itself too
		leaf.Flags().VisitAll(func(f *pflag.Flag) {
			if f.NoOptDefVal != "" { // true or false, and it takes no value
				return
			}
			checked++
			err := typed(append(strings.Fields(leaf.CommandPath())[1:], "--"+f.Name, ""))
			if err == nil || !strings.Contains(err.Error(), "--"+f.Name) {
				t.Errorf("%s --%s \"\" gives %v", leaf.CommandPath(), f.Name, err)
			}
		})
	}
	if checked < 100 {
		t.Errorf("only %d options were tried", checked)
	}
	for _, args := range [][]string{{"disabled", "delete", "--all", "--kind", "", "--older-than", "", "--reason", "Cleanup", "--yes"}, {"disabled", "delete", "--all", "--kind", " ", "--reason", "Cleanup", "--yes"}, {"top", "apps", "--site", ""}, {"top", "apps", "--site", ","}, {"routers", "report", ""}} {
		out, errOut, code := runOver(t, routes{"POST /disabled": says(500), "POST /query": says(500)}, "", "", args...)
		if code != ExitUsage || out != "" {
			t.Errorf("%q gave %q, %q and %d", args, out, errOut, code)
		}
	}
}

func TestATokenFileHasALimit(t *testing.T) {
	var out, errOut bytes.Buffer
	code := Run(t.Context(), &App{Out: &out, Err: &errOut}, []string{"status", "--server", "https://flo.example.com", "--token-file", "/dev/zero"})
	if code != ExitFailed || !strings.Contains(errOut.String(), "holds more than a token") {
		t.Errorf("it ended with %d: %s", code, &errOut)
	}
}

func TestAPasswordInTheAddressIsInNoError(t *testing.T) {
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("made-up"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := Run(t.Context(), &App{Out: &out, Err: &errOut}, []string{"status", "--server", "https://example:hunter2@127.0.0.1:1", "--token-file", token})
	if code != ExitUsage || strings.Contains(errOut.String(), "hunter2") {
		t.Errorf("it ended with %d: %s", code, &errOut)
	}
}

// A person who pressed Ctrl-C reads no words of the program itself.
func TestStoppedInPlainWords(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	stop()
	var out, errOut bytes.Buffer
	code := Run(ctx, &App{Out: &out, Err: &errOut, api: nowhere(t)}, []string{"alerts", "rules"})
	if code != ExitFailed || errOut.String() != "flo: stopped before the end\n" {
		t.Errorf("it ended with %d: %q", code, &errOut)
	}
}

// The TAB key offers files only where a file belongs, and a role only in its place.
func TestTheTabKeyOffersNoFiles(t *testing.T) {
	const files = ":0\n"
	for _, c := range []struct {
		args []string
		want string
	}{{[]string{"user", "role", ""}, ":4\n"}, {[]string{"user", "role", "example", ""}, "read-only\noperator\nadmin\n:4\n"}, {[]string{"user", "delete", ""}, ":4\n"}, {[]string{"explain", ""}, ":4\n"}, {[]string{"routers", "accept", ""}, ":4\n"},
		{[]string{"import", "ranges", ""}, files}} {
		if out, _, _ := runMock(t, "", append([]string{cobra.ShellCompNoDescRequestCmd}, c.args...)...); out != c.want {
			t.Errorf("%q offers %q, want %q", c.args, out, c.want)
		}
	}
}
