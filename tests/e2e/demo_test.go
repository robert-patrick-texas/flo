//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/api"
	"github.com/robert-patrick-texas/flo/internal/auth"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/demo"
	"github.com/robert-patrick-texas/flo/internal/testdb"
	"github.com/robert-patrick-texas/flo/tests/rig"
)

// demoFlo is a flo-api that shows the demo network, and the programs that ask it.
type demoFlo struct {
	dir  string
	web  *http.Client
	zone *time.Location
	now  time.Time
	ids  map[string]string
}

func showDemo(t *testing.T) *demoFlo {
	t.Helper()
	db, flows := testdb.EmptyPostgres(t), testdb.EmptyClickHouse(t)
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	f := &demoFlo{dir: t.TempDir(), zone: zone, now: time.Now(), ids: map[string]string{}}
	where := os.Getenv("FLO_TEST_POSTGRES")
	if where == "" {
		where = "host=/var/run/postgresql"
	}
	place := demo.Place{Postgres: where + " dbname=" + db.Config().ConnConfig.Database, Folder: filepath.Join(f.dir, "demo"), Zone: zone, Fullest: 99,
		Flows: chdb.Options{Address: os.Getenv("FLO_TEST_CLICKHOUSE"), Database: rig.Database(t, flows), User: "default"}}
	if err := demo.Fill(t.Context(), place, demo.Usual(func(line string) { t.Log(line) })); err != nil {
		t.Fatal(err)
	}
	world, err := demo.Open(t.Context(), place)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(world.Close)
	socket := filepath.Join(f.dir, "api.sock")
	if err := os.WriteFile(filepath.Join(f.dir, "config.toml"), fmt.Appendf(nil, "api.socket = %q\nsettings.directory = %q\nquery.export_directory = %q\ntime.zone = %q\n", socket, place.Folder, f.dir, zone), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	options := func() *config.Config { return c }
	server, err := api.New(api.Options{DB: world.DB, Flows: world.Flows, Settings: world.Store, Questions: world.Questions(options), Config: options, RootID: uint32(os.Getuid()), FullDisks: func() []string { return nil },
		Auth: auth.New(world.DB, func() auth.Limits { return auth.LimitsFrom(c) }), Log: slog.New(slog.NewTextHandler(t.Output(), &slog.HandlerOptions{Level: slog.LevelWarn}))})
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- server.Serve(ctx, listener) }()
	t.Cleanup(func() {
		stop()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	})
	f.web = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", socket)
	}}}
	return f
}

// period gives yesterday, the last seven whole days, or the hours in which the main circuit of S03 was fullest: see busyHost in package demo.
func (f *demoFlo) period(when string) (from, to time.Time) {
	y, m, d := f.now.In(f.zone).Date()
	to = time.Date(y, m, d, 0, 0, 0, 0, f.zone)
	switch when {
	case "week":
		return to.AddDate(0, 0, -7), to
	case "busy":
		for from = to.AddDate(0, 0, -1); from.YearDay()%3 != 0; from = from.AddDate(0, 0, -1) {
		}
		return from.Add(13 * time.Hour), from.Add(17 * time.Hour)
	}
	return to.AddDate(0, 0, -1), to
}

// named puts the IDs in the place of the names: a page has them from its pickers.
func (f *demoFlo) named(t *testing.T, body string) string {
	t.Helper()
	return regexp.MustCompile(`\{[A-Za-z][^{}":]*\}`).ReplaceAllStringFunc(body, func(name string) string {
		if f.ids[name] == "" {
			answer := f.ask(t, "/search/parse", fmt.Sprintf(`{"text":%q}`, wordFor(strings.Trim(name, "{}"))), time.Time{}, time.Time{})
			id, _ := at(answer, "terms.0.values.0").(string)
			if id == "" {
				t.Fatalf("the demo has no %s: %v", name, answer)
			}
			f.ids[name] = id
		}
		return f.ids[name]
	})
}

func wordFor(name string) string {
	switch {
	case strings.Contains(name, " "):
		return `circuit:"` + name + `"`
	case strings.Contains(name, "-"):
		return "router:" + name
	}
	return "site:" + name
}

// ask sends a question as a page does.
func (f *demoFlo) ask(t *testing.T, path, body string, from, to time.Time) map[string]any {
	t.Helper()
	if !from.IsZero() {
		body = strings.TrimSuffix(body, "}") + fmt.Sprintf(`,"time":{"from":%q,"to":%q}}`, from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339))
		body = strings.Replace(body, "{,", "{", 1)
	}
	r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://flo/api/v1"+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	resp, err := f.web.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	text, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(text, &out); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST %s %s: %s %s", path, body, resp.Status, text)
	}
	return out
}

// flo runs the command, and gives the lines of its CSV by the name of each column.
func (f *demoFlo) flo(t *testing.T, typed string, from, to time.Time) (out []map[string]string) {
	t.Helper()
	var args []string
	for i, part := range strings.Split(typed, "'") { // each second part stood in quotes
		if i%2 == 1 {
			args = append(args, part)
		} else {
			args = append(args, strings.Fields(part)...)
		}
	}
	args = append(args, "--config", f.dir, "--from", from.UTC().Format(time.RFC3339), "--to", to.UTC().Format(time.RFC3339), "-o", "csv")
	c := exec.CommandContext(t.Context(), filepath.Join(bin, "flo"), args...)
	var stdout, stderr bytes.Buffer
	c.Stdout, c.Stderr = &stdout, &stderr
	if err := c.Run(); err != nil {
		t.Fatalf("flo %s: %v\n%s", typed, err, &stderr)
	}
	lines, err := csv.NewReader(&stdout).ReadAll()
	if err != nil || len(lines) == 0 {
		t.Fatalf("flo %s prints no table: %v\n%s", typed, err, &stderr)
	}
	for _, line := range lines[1:] {
		row := map[string]string{}
		for i, name := range lines[0] {
			row[name] = line[i]
		}
		out = append(out, row)
	}
	return out
}
