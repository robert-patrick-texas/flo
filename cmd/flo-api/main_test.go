package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/client"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/service"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// freePort asks the system for one. Another program could take it before flo-api does, and then the test says so.
func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	defer l.Close()
	return l.Addr().String()
}

// start runs flo-api as systemd does, with the options in a folder.
func start(t *testing.T, options string) (c *config.Config, stop func() error) {
	t.Helper()
	dir := t.TempDir()
	for _, folder := range []string{"published", "export"} {
		must(t, os.Mkdir(filepath.Join(dir, folder), 0o700))
	}
	must(t, os.WriteFile(filepath.Join(dir, "config.toml"), fmt.Appendf(nil, "settings.directory = %q\nquery.export_directory = %q\napi.socket = %q\napi.listen = %q\n%s\n",
		filepath.Join(dir, "published"), filepath.Join(dir, "export"), filepath.Join(dir, "api.sock"), freePort(t), options), 0o600))
	c, err := config.Load(dir)
	must(t, err)
	ctx, end := context.WithCancel(t.Context())
	ready, ended := make(chan struct{}), make(chan error, 1)
	env := &service.Env{Config: func() *config.Config { return c }, Log: slog.New(slog.NewTextHandler(t.Output(), nil)), Ready: func() { close(ready) }}
	go func() { ended <- run(ctx, env) }()
	select {
	case <-ready:
	case err := <-ended:
		t.Fatalf("flo-api did not start: %v", err)
	case <-time.After(time.Minute):
		t.Fatal("flo-api is not ready after a minute")
	}
	return c, func() error { end(); return <-ended }
}

// TestFloAPI starts the program with the user of the flow database who may only read, asks it over both ways, and stops it.
func TestFloAPI(t *testing.T) {
	db, flows := testdb.Postgres(t), testdb.ClickHouse(t)
	var name proto.ColStr
	must(t, flows.Do(t.Context(), ch.Query{Body: "SELECT currentDatabase() AS n", Result: proto.Results{{Name: "n", Data: &name}}}))
	database := name.Row(0)
	user, secret := database+"_read", filepath.Join(t.TempDir(), "password")
	must(t, os.WriteFile(secret, []byte("made-up\n"), 0o600))
	for _, sql := range []string{"CREATE USER " + user + " IDENTIFIED BY 'made-up' SETTINGS readonly = 2", "GRANT SELECT ON " + database + ".* TO " + user} {
		must(t, chdb.Exec(t.Context(), flows, sql))
	}
	t.Cleanup(func() {
		_ = chdb.Exec(context.Background(), flows, "DROP USER flo_test_"+strings.TrimPrefix(user, "flo_test_"))
	})
	where := db.Config().ConnConfig
	c, stop := start(t, fmt.Sprintf("postgres.connection = \"host=%s dbname=%s\"\nclickhouse.address = %q\nclickhouse.database = %q\nclickhouse.read_user = %q\nclickhouse.read_password_file = %q",
		where.Host, where.Database, os.Getenv("FLO_TEST_CLICKHOUSE"), database, user, secret))
	ask := client.Socket(c.Text("api.socket"))
	var st apitypes.Status
	must(t, ask.Do(t.Context(), http.MethodGet, "/version", nil, nil))
	if err := ask.Do(t.Context(), http.MethodGet, "/status", nil, &st); os.Getuid() == 0 && err != nil {
		t.Error(err)
	} else if os.Getuid() != 0 && (err == nil || !strings.Contains(err.Error(), "not signed in")) {
		t.Errorf("a plain user of the server is root: %v", err)
	}
	resp, err := http.Get("http://" + c.Text("api.listen") + "/api/v1/metrics")
	must(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	must(t, err)
	if !strings.Contains(string(body), "flo_flow_database_up 1") {
		t.Errorf("the user who may only read cannot: %s", body)
	}
	var boards int
	must(t, db.QueryRow(t.Context(), "SELECT count(*) FROM dashboard WHERE key IS NOT NULL").Scan(&boards))
	if boards == 0 {
		t.Error("the built-in dashboards are not there")
	}
	if _, err := listenSocket(c.Text("api.socket")); err == nil || !strings.Contains(err.Error(), "another flo-api") {
		t.Errorf("a second flo-api takes the socket: %v", err)
	}
	must(t, stop())
}

// TestWithoutTheFlowDatabase: settings and sign-in go on, and what needs flows says why it does not.
func TestWithoutTheFlowDatabase(t *testing.T) {
	db := testdb.Postgres(t)
	where := db.Config().ConnConfig
	c, stop := start(t, fmt.Sprintf("postgres.connection = \"host=%s dbname=%s\"\nclickhouse.address = %q\nclickhouse.read_password_file = \"\"", where.Host, where.Database, freePort(t)))
	get := func(path string) (int, map[string]any) {
		resp, err := http.Get("http://" + c.Text("api.listen") + path)
		must(t, err)
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	if status, out := get("/api/v1/health"); status != 200 || out["status"] != "degraded" {
		t.Errorf("%d %v", status, out)
	}
	if status, _ := get("/api/v1/version"); status != 200 {
		t.Errorf("the version: %d", status)
	}
	must(t, stop())
}

func TestAFileInPlaceOfTheSocket(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.sock")
	must(t, os.WriteFile(path, []byte("somebody's file"), 0o600))
	if _, err := listenSocket(path); err == nil {
		t.Error("the file was taken away")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "somebody's file" {
		t.Errorf("%s %v", data, err)
	}
}
