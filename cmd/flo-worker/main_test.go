package main

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/chdb"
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

var must = testdb.Must

func wants(t *testing.T, db *pgxpool.Pool, want, sql string, args ...any) {
	t.Helper()
	got := ""
	for end := time.Now().Add(2 * time.Minute); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		must(t, db.QueryRow(t.Context(), "SELECT coalesce(("+sql+")::text, '')", args...).Scan(&got))
		if got == want {
			return
		}
	}
	t.Fatalf("%s: got %q, want %q", sql, got, want)
}

// options writes a configuration for two test databases, and reads it. address is that of the flow database.
func options(t *testing.T, folder, address string) (*config.Config, *pgxpool.Pool) {
	t.Helper()
	db := testdb.Postgres(t)
	pg := db.Config().ConnConfig
	return optionsWith(t, folder, address, "host="+pg.Host+" dbname="+pg.Database), db
}

func optionsWith(t *testing.T, folder, address, connection string) *config.Config {
	t.Helper()
	flows := testdb.ClickHouse(t)
	text := fmt.Sprintf("[settings]\ndirectory = %q\n[postgres]\nconnection = %q\n[clickhouse]\naddress = %q\ndatabase = %q\nuser = \"default\"\npassword_file = \"\"\n[worker]\nsecret_key_file = %q\nreverse_dns = false\n",
		folder, connection, address, testdb.Reach(t, flows).Database, filepath.Join(folder, "none"))
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "config.toml"), []byte(text), 0o600))
	c, err := config.Load(dir)
	must(t, err)
	return c
}

// start runs the program. stop ends it, and waits for its end.
func start(t *testing.T, c *config.Config) (stop func()) {
	t.Helper()
	return startWith(t, c, &fake.Collector{S: control.Status{Settings: 1 << 30}})
}

func startWith(t *testing.T, c *config.Config, flod *fake.Collector) (stop func()) {
	t.Helper()
	socket := fake.Serve(t, flod)
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() {
		ended <- work(ctx, &service.Env{Config: func() *config.Config { return c }, Log: slog.New(slog.DiscardHandler), Ready: func() {}}, socket)
	}()
	return func() {
		t.Helper()
		cancel()
		select {
		case err := <-ended:
			must(t, err)
		case <-time.After(2 * time.Minute):
			t.Fatal("flo-worker does not stop")
		}
	}
}

// The program as it runs on a server: it publishes the settings, checks a file that flo-api took in, and counts flows again after a role
// came late. Then it stops cleanly.
func TestTheWorkerAtWork(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	c, db := options(t, folder, os.Getenv("FLO_TEST_CLICKHOUSE"))
	stop := start(t, c)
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
	theServers(t, c, db)
	stop()
}

// TestThePageSaysWhatEachKindDoes: a kind of job without a phrase would stand on the page Jobs as a bare name.
func TestThePageSaysWhatEachKindDoes(t *testing.T) {
	t.Parallel()
	c, db := options(t, t.TempDir(), os.Getenv("FLO_TEST_CLICKHOUSE"))
	env := &service.Env{Config: func() *config.Config { return c }, Log: slog.New(slog.DiscardHandler)}
	w := &worker{env: env, db: db, store: settings.New(db, settings.Options{Directory: t.TempDir()}), flows: &flows{env: env}}
	o, _, done, err := w.parts(t.Context())
	must(t, err)
	defer done()
	page, err := os.ReadFile("../../web/src/routes/admin/jobs/kinds.ts")
	must(t, err)
	said := []string{}
	for _, m := range regexp.MustCompile(`(?m)^\t'?([a-z-]+)'?: '.+',?$`).FindAllStringSubmatch(string(page), -1) {
		said = append(said, m[1])
	}
	kinds := append(slices.Collect(maps.Keys(o.Kinds)), "export") // flo-api does this one itself
	if slices.Sort(kinds); !slices.Equal(said, kinds) {
		t.Errorf("the page explains %q, and the kinds are %q", said, kinds)
	}
}

// A flo-worker that was killed during a rebuild left its hold, and no flow is stored until it is gone. The next start ends it, also while
// the settings database is away.
func TestTheHoldOfAKilledWorkerEnds(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	c := optionsWith(t, dir, os.Getenv("FLO_TEST_CLICKHOUSE"), "host="+dir+" dbname=none")
	flod := &fake.Collector{S: control.Status{Spool: control.SpoolStatus{Hold: &control.Hold{ID: "h1", Ends: time.Now().Add(time.Hour)}}}}
	defer startWith(t, c, flod)()
	for end := time.Now().Add(2 * time.Minute); !slices.Contains(flod.Calls(), "release"); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the hold stays")
		}
	}
}

// A server can start without its flow database. A message about an alert needs only the settings database, so it leaves all the same. No rule
// can be judged then, and each one says why.
func TestAMessageLeavesWithoutTheFlowDatabase(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	c, db := options(t, folder, "127.0.0.1:1")
	syslog, err := net.ListenPacket("udp", "127.0.0.1:0")
	must(t, err)
	defer syslog.Close()
	store := settings.New(db, settings.Options{Directory: folder})
	must(t, second(store.Finish(t.Context())))
	must(t, second(store.SetChannels(t.Context(), audit.System, apitypes.AlertChannels{SyslogEnabled: true, SyslogAddress: "udp://" + syslog.LocalAddr().String(), PerHour: 60})))
	must(t, second(db.Exec(t.Context(), `WITH r AS (INSERT INTO alert_rule (name, kind, content) VALUES ('Silent', 'router', '{"silent_minutes": 15}') RETURNING id),
		a AS (INSERT INTO alert (rule_id, cause_key, restricted, severity, opened_at, last_at, title, detail) SELECT id, 'x', false, 'warning', now(), now(), 's01-wan-r01 is silent', '{}' FROM r RETURNING id)
		INSERT INTO alert_message (alert_id, channel, about) SELECT id, 'syslog', 'opened' FROM a`)))
	defer start(t, c)()
	wants(t, db, "1", "SELECT count(*) FROM alert_message WHERE sent_at IS NOT NULL")
	wants(t, db, "true", "SELECT bool_and(c.problem LIKE 'The flow database does not answer.%') FROM alert_rule r LEFT JOIN alert_check c ON c.rule_id = r.id WHERE r.name = 'Silent'")
	must(t, syslog.SetReadDeadline(time.Now().Add(10*time.Second)))
	packet := make([]byte, 4096)
	n, _, err := syslog.ReadFrom(packet)
	must(t, err)
	if !strings.Contains(string(packet[:n]), "s01-wan-r01 is silent") {
		t.Errorf("syslog got %q", packet[:n])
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

// theServers stores a flow. Within a minute flo-worker counts the stored days by the enterprise servers.
func theServers(t *testing.T, c *config.Config, db *pgxpool.Pool) {
	t.Helper()
	o, err := chdb.OptionsFrom(c, false)
	must(t, err)
	flows, err := chdb.Open(t.Context(), o)
	must(t, err)
	defer flows.Close()
	must(t, chdb.Exec(t.Context(), flows, "INSERT INTO flow (time, collector, batch, start, end, stored, mark) SELECT now(), 1, 1, now64(3), now64(3), now(), 1"))
	must(t, chdb.Exec(t.Context(), flows, "INSERT INTO collector_1m (time, collector) SELECT now(), 1"))
	wants(t, db, "done", "SELECT state FROM job WHERE kind = 'count-servers'")
}

func second[T any](_ T, err error) error { return err }
