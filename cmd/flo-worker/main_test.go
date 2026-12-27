package main

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/connect"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/imports"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/service"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wants(t *testing.T, db *pgxpool.Pool, want, sql string, args ...any) {
	t.Helper()
	got := ""
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		must(t, db.QueryRow(t.Context(), "SELECT coalesce(("+sql+")::text, '')", args...).Scan(&got))
		if got == want {
			return
		}
	}
	t.Fatalf("%s: got %q, want %q", sql, got, want)
}

// options writes a configuration for two test databases, and reads it.
func options(t *testing.T, folder string) (*config.Config, *pgxpool.Pool) {
	t.Helper()
	db, flows := testdb.Postgres(t), testdb.ClickHouse(t)
	var name proto.ColStr
	must(t, flows.Do(t.Context(), ch.Query{Body: "SELECT currentDatabase() AS n", Result: proto.Results{{Name: "n", Data: &name}}, OnResult: func(context.Context, proto.Block) error { return nil }}))
	pg := db.Config().ConnConfig
	text := fmt.Sprintf("[settings]\ndirectory = %q\n[postgres]\nconnection = \"host=%s dbname=%s\"\n[clickhouse]\naddress = %q\ndatabase = %q\nuser = \"default\"\npassword_file = \"\"\n[worker]\nsecret_key_file = %q\nreverse_dns = false\n",
		folder, pg.Host, pg.Database, os.Getenv("FLO_TEST_CLICKHOUSE"), name.Row(0), filepath.Join(folder, "none"))
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "config.toml"), []byte(text), 0o600))
	c, err := config.Load(dir)
	must(t, err)
	return c, db
}

// The program as it runs on a server: it publishes the settings, checks a file that flo-api took in, and counts flows again after a role
// came late. Then it stops cleanly.
func TestTheWorkerAtWork(t *testing.T) {
	folder := t.TempDir()
	c, db := options(t, folder)
	socket := filepath.Join(t.TempDir(), "control.sock")
	at, err := net.Listen("unix", socket)
	must(t, err)
	flod := &http.Server{Handler: control.Handler(&fake.Collector{S: control.Status{Settings: 1 << 30}})}
	go func() { _ = flod.Serve(at) }()
	t.Cleanup(func() { _ = flod.Close() })
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ended := make(chan error, 1)
	go func() {
		ended <- work(ctx, &service.Env{Config: func() *config.Config { return c }, Log: slog.New(slog.DiscardHandler), Ready: func() {}}, socket)
	}()
	wants(t, db, "1", "SELECT max(version) FROM settings_version")
	wants(t, db, "done", "SELECT state FROM job WHERE kind = 'clean'")

	store := settings.New(db, settings.Options{Directory: folder}) // as flo-api has it
	api := imports.New(imports.Options{DB: db, Store: store, Folder: folder, Stop: func() int { return 5 }, Files: connect.Files})
	bring := func(kind, content string) {
		t.Helper()
		i, err := api.Create(t.Context(), audit.System, apitypes.ImportInput{Kind: apitypes.ImportInputKind(kind), Name: kind + ".csv", Content: content})
		must(t, err)
		wants(t, db, "planned", "SELECT state FROM import WHERE id = $1", i.Id)
		if i, err = api.Apply(t.Context(), audit.System, i.Id, apitypes.ImportChoice{}); err != nil || i.State != "applied" {
			t.Fatalf("%s: %+v %v", kind, i, err)
		}
	}
	bring("sites", "code\nS01\n")
	bring("routers", "name,address,site\ns01-wan-r01,192.0.2.1,S01\n")
	bring("interfaces", "router,name,index,role\ns01-wan-r01,Te0/0/1,2,hosts\n")
	must(t, second(db.Exec(t.Context(), "UPDATE job SET run_at = now() WHERE kind = 'rebuild'")))
	wants(t, db, "done", "SELECT state FROM job WHERE kind = 'rebuild'")
	s, err := model.ReadSettings(filepath.Join(folder, model.SettingsFile))
	must(t, err)
	if len(s.Interfaces) != 1 || s.Interfaces[0].Role != model.RoleHosts {
		t.Errorf("%+v", s.Interfaces)
	}
	theFirewall(t, api, db)
	stop()
	select {
	case err := <-ended:
		must(t, err)
	case <-time.After(20 * time.Second):
		t.Fatal("flo-worker does not stop")
	}
}

// theFirewall takes the file that flo firewall extract writes on the computer of the firewall's people. Whoever approves the plan sees
// what flo left out, and why.
func theFirewall(t *testing.T, api *imports.Imports, db *pgxpool.Pool) {
	t.Helper()
	config, err := os.Open("../../internal/connect/testdata/firewall.xml")
	must(t, err)
	defer config.Close()
	x, err := connect.ExtractPaloAlto(config, time.Now())
	must(t, err)
	content, err := json.Marshal(x)
	must(t, err)
	_, notes, err := x.Suggest(t.Context())
	must(t, err)
	i, err := api.Create(t.Context(), audit.System, apitypes.ImportInput{Kind: "palo-alto", Name: "firewall.json", Content: string(content)})
	must(t, err)
	wants(t, db, "planned", "SELECT state FROM import WHERE id = $1", i.Id)
	i, err = api.Get(t.Context(), audit.System, i.Id)
	must(t, err)
	if len(notes) == 0 || i.Plan.Added == 0 || !slices.Contains(i.Plan.Effect.Warnings, notes[0]) {
		t.Errorf("the plan adds %d, and warns of %q. The file has the notes %q", i.Plan.Added, i.Plan.Effect.Warnings, notes)
	}
}

func second[T any](_ T, err error) error { return err }
