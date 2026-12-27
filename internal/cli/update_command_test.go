package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/testdb"
	"github.com/robert-patrick-texas/flo/internal/update"
)

func runUpdate(t *testing.T, config, typed string, args ...string) (out, errOut string, code int) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	var o, e bytes.Buffer
	code = Run(t.Context(), &App{In: strings.NewReader(typed), Out: &o, Err: &e}, append([]string{"self-update", "--config", dir}, args...))
	return o.String(), e.String(), code
}

func TestSelfUpdateFlags(t *testing.T) {
	for _, c := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"--check", "--rollback"}, ExitUsage, "only one"},
		{[]string{"--file", "flo_1.2.3_amd64.deb"}, ExitUsage, "--sums"},
		{[]string{"--version", "newest"}, ExitUsage, "1.2.3"},
		{[]string{"--channel", "nightly"}, ExitUsage, "stable or prerelease"},
		{[]string{"--server", "https://flo.example.com"}, ExitUsage, "on the server of flo itself"},
		{[]string{"now"}, ExitUsage, "now"},
	} {
		if _, errOut, code := runUpdate(t, "", "", c.args...); code != c.code || !strings.Contains(errOut, c.want) {
			t.Errorf("%v: exit %d, %q", c.args, code, errOut)
		}
	}
	if !update.Root() {
		if _, errOut, code := runUpdate(t, "", ""); code != ExitFailed || !strings.Contains(errOut, "sudo") {
			t.Errorf("without root: exit %d, %q", code, errOut)
		}
	}
	if _, errOut, code := runUpdate(t, "[update]\nhold_version = \"soon\"\n", "", "--rollback"); code != ExitFailed || !strings.Contains(errOut, "hold_version") {
		t.Errorf("a mistake in the options: exit %d, %q", code, errOut)
	}
}

func TestAQuestion(t *testing.T) {
	for typed, want := range map[string]bool{"y\n": true, " YES \n": true, "y": true, "\n": false, "n\n": false, "yesterday\n": false} {
		a := &App{In: strings.NewReader(typed), Err: new(bytes.Buffer)}
		if got, err := a.ask("Go on?"); err != nil || got != want {
			t.Errorf("%q gives %v, %v", typed, got, err)
		}
	}
	if _, err := (&App{In: strings.NewReader(""), Err: new(bytes.Buffer)}).ask("Go on?"); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Errorf("nobody at the terminal: %v", err)
	}
}

func TestHowAnUpdateEnded(t *testing.T) {
	var o bytes.Buffer
	a := &App{Out: &o, Err: new(bytes.Buffer)}
	out := update.Outcome{Status: update.Failed, From: "1.0.0", To: "1.1.0", Message: "It failed.\nflo 1.0.0 runs again.", Lost: []string{"Example Admin created site S02"}, Notes: "New: a page."}
	if err := a.Print(out, outcomeTable(out)); err != nil {
		t.Fatal(err)
	}
	want := `STATUS  FROM   TO
failed  1.0.0  1.1.0

It failed.
flo 1.0.0 runs again.

Changes of the settings that are gone:
Example Admin created site S02

Release notes:
New: a page.
`
	if o.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", o.String(), want)
	}
}

// The two steps that the installed version does for an update, against both databases.
func TestTheDatabaseStepsOfAnUpdate(t *testing.T) {
	pool, flows := testdb.EmptyPostgres(t), testdb.ClickHouse(t)
	if err := chdb.Exec(t.Context(), flows, "INSERT INTO site_pair_1h (time, src_site, dst_site) VALUES (now(), 140, 1)"); err != nil {
		t.Fatal(err)
	}
	var database string
	if err := flows.Do(t.Context(), databaseOf(&database)); err != nil {
		t.Fatal(err)
	}
	p := pool.Config().ConnConfig
	config := fmt.Sprintf("[postgres]\nconnection = \"host=%s port=%d dbname=%s\"\n[clickhouse]\naddress = %q\ndatabase = %q\nuser = \"default\"\npassword_file = \"\"\n[settings]\ndirectory = %q\n",
		p.Host, p.Port, p.Database, os.Getenv("FLO_TEST_CLICKHOUSE"), database, t.TempDir())
	for range 2 { // safe to repeat
		for _, command := range []string{"upgrade-database", "raise-numbers"} {
			if out, errOut, code := runUpdate(t, config, "", command); code != ExitOK || out+errOut != "" {
				t.Fatalf("%s: exit %d, %q", command, code, out+errOut)
			}
		}
	}
	var next int
	if err := pool.QueryRow(t.Context(), "INSERT INTO site (code, name) VALUES ('S01', 'Example') RETURNING id").Scan(&next); err != nil || next != 141 {
		t.Errorf("the next site has the number %d, want 141: %v", next, err)
	}
}

// databaseOf asks for the name of the test's own database.
func databaseOf(name *string) ch.Query {
	var n proto.ColStr
	return ch.Query{Body: "SELECT currentDatabase() AS n", Result: proto.Results{{Name: "n", Data: &n}}, OnResult: func(context.Context, proto.Block) error {
		if n.Rows() > 0 {
			*name = n.Row(0)
		}
		return nil
	}}
}
