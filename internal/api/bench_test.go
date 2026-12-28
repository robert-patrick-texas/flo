package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/ClickHouse/ch-go/chpool"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/auth"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/secret"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

const password = "four words not together"

// person is somebody at a browser, a program with a token, or nobody.
type person struct {
	cookie, csrf, token string
	id                  int64
}

// bench is a whole flo-api with databases of its own, which listens on 127.0.0.1 and on a socket. Every answer that it gives is
// held against the contract.
type bench struct {
	t      *testing.T
	s      *Server
	db     *pgxpool.Pool
	flows  *chpool.Pool
	store  *settings.Store
	url    string
	socket string
	routes []contract.Route
	config *config.Config
	clock  *model.TestClock // it stands still, so that no minute begins between two questions

	nobody, reader, operator, admin person
}

// benches is how many tests work at the same time: the server allows 100 connections to all projects.
var benches = make(chan struct{}, 4)

var must = testdb.Must

func newBench(t *testing.T, options ...string) *bench {
	t.Helper()
	t.Parallel()
	benches <- struct{}{}
	t.Cleanup(func() { <-benches })
	dir := t.TempDir()
	for _, folder := range []string{"published", "export", "conf.d"} {
		must(t, os.Mkdir(filepath.Join(dir, folder), 0o700))
	}
	private, public, err := secret.NewKey()
	must(t, err)
	must(t, os.WriteFile(filepath.Join(dir, "key"), private, 0o600))
	must(t, os.WriteFile(filepath.Join(dir, "pub"), public, 0o600))
	if !strings.Contains(strings.Join(options, "\n"), "time.zone") {
		options = append([]string{`time.zone = "UTC"`}, options...)
	}
	text := fmt.Sprintf("settings.directory = %q\nquery.export_directory = %q\n%s\n", filepath.Join(dir, "published"), filepath.Join(dir, "export"), strings.Join(options, "\n"))
	must(t, os.WriteFile(filepath.Join(dir, "config.toml"), []byte(text), 0o600))
	c, err := config.Load(dir)
	must(t, err)
	b := &bench{t: t, db: fewConnections(t, testdb.Postgres(t)), flows: testdb.ClickHouse(t), clock: new(model.TestClock)}
	b.clock.Set(time.Now())
	sealer, err := secret.NewSealer(filepath.Join(dir, "pub"))
	must(t, err)
	b.store = settings.New(b.db, settings.Options{Directory: c.Text("settings.directory"), Sealer: sealer})
	_, err = b.store.Finish(t.Context())
	must(t, err)
	must(t, b.store.RenewDashboards(t.Context()))
	b.config = c
	b.s = b.server(b.flows)
	b.routes, err = contract.Routes()
	must(t, err)
	b.serve(dir)
	b.people()
	return b
}

// fewConnections opens a pool as large as that of flo-api (settings.Open), and not one for each core of the host.
func fewConnections(t *testing.T, made *pgxpool.Pool) *pgxpool.Pool {
	t.Helper()
	c := made.Config()
	made.Close() // it would keep its idle ones
	c.MaxConns = 20
	pool, err := pgxpool.NewWithConfig(t.Context(), c)
	must(t, err)
	t.Cleanup(pool.Close)
	return pool
}

// server makes a flo-api over the databases of the bench.
func (b *bench) server(flows *chpool.Pool) *Server {
	b.t.Helper()
	c := b.config
	s, err := New(Options{DB: b.db, Flows: flows, Settings: b.store, Log: slog.New(slog.NewTextHandler(b.t.Output(), nil)), Config: func() *config.Config { return c }, RootID: uint32(os.Getuid()), Now: b.clock.Now,
		Auth:      auth.New(b.db, func() auth.Limits { return auth.LimitsFrom(c) }),
		Questions: query.New(query.Options{Pool: flows, Settings: b.store, Directory: b.store, Clock: b.clock, Limits: func() query.Limits { return query.LimitsFrom(c) }, Zone: c.Zone}),
		Pages: fstest.MapFS{"index.html": {Data: []byte(`<!doctype html><script src="/_app/start.js"></script><script>x = { base: "" }</script><title>flo</title>`)}, "index.html.br": {Data: []byte("made-up brotli")}, "_app/immutable/a.js": {Data: []byte("let a")},
			"csp.json": {Data: []byte(`{"script_hashes": ["sha256-made-up"]}`)}},
		Imports: madeUpImports{}, Alerts: madeUpAlerts(), FullDisks: func() []string { return nil }})
	must(b.t, err)
	return s
}

func (b *bench) serve(dir string) {
	b.t.Helper()
	web, err := net.Listen("tcp", "127.0.0.1:0")
	must(b.t, err)
	b.url, b.socket = "http://"+web.Addr().String(), filepath.Join(dir, "api.sock")
	unix, err := net.Listen("unix", b.socket)
	must(b.t, err)
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan error, 2)
	go func() { ended <- b.s.Serve(ctx, web, unix) }()
	go func() { b.s.Run(ctx); ended <- nil }()
	b.t.Cleanup(func() {
		stop()
		for range 2 {
			if err := <-ended; err != nil {
				b.t.Errorf("the server ended with %v", err)
			}
		}
	})
}

// people makes an account for each role, and signs them in as a browser does.
func (b *bench) people() {
	b.t.Helper()
	root := audit.Actor{Viewer: auth.Root}
	for name, to := range map[string]*person{"admin": &b.admin, "operator": &b.operator, "read-only": &b.reader} {
		a, _, err := b.store.Accounts.Create(b.t.Context(), root, apitypes.AccountInput{SignIn: "example-" + name, Name: "Example " + name, Role: apitypes.AccountRole(name), Enabled: true}, false)
		must(b.t, err)
		must(b.t, b.s.Auth.SetPassword(b.t.Context(), root, a.Id, apitypes.NewPassword{Password: password}))
		*to = b.signIn("example-" + name)
		to.id = a.Id
	}
}

func (b *bench) signIn(name string) person {
	b.t.Helper()
	r := b.send(b.nobody, "POST", "/session", apitypes.SignIn{SignIn: name, Password: password})
	if r.status != 200 {
		b.t.Fatalf("%s cannot sign in: %s", name, r.body)
	}
	return person{cookie: r.cookie(), csrf: into[apitypes.Me](b.t, r).CsrfToken}
}

type reply struct {
	status int
	body   []byte
	header http.Header
}

func (r reply) code() string {
	var p apitypes.Problem
	_ = json.Unmarshal(r.body, &p)
	return p.Code
}

func (r reply) cookie() string {
	for _, c := range (&http.Response{Header: r.header}).Cookies() {
		if c.Name == cookieName {
			return c.Value
		}
	}
	return ""
}

func into[T any](t testing.TB, r reply) T {
	t.Helper()
	var v T
	if err := apitypes.Read(bytes.NewReader(r.body), &v, true); err != nil {
		t.Fatalf("status %d, %s: %v", r.status, r.body, err)
	}
	return v
}

// request makes a request as this person's browser or program would.
func (b *bench) request(who person, method, path string, body any) *http.Request {
	b.t.Helper()
	var raw io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		must(b.t, err)
		raw = bytes.NewReader(data)
	}
	r, err := http.NewRequestWithContext(b.t.Context(), method, b.url+"/api/v1"+path, raw)
	must(b.t, err)
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if who.cookie != "" {
		r.AddCookie(&http.Cookie{Name: cookieName, Value: who.cookie})
		r.Header.Set("X-CSRF-Token", who.csrf)
	}
	if who.token != "" {
		r.Header.Set("Authorization", "Bearer "+who.token)
	}
	return r
}

func (b *bench) send(who person, method, path string, body any) reply {
	b.t.Helper()
	return b.do(http.DefaultClient, b.request(who, method, path, body))
}

// do sends a request, and holds the answer against the contract.
func (b *bench) do(client *http.Client, r *http.Request) reply {
	b.t.Helper()
	resp, err := client.Do(r)
	must(b.t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	must(b.t, err)
	out := reply{resp.StatusCode, body, resp.Header}
	mux := http.NewServeMux()
	for _, route := range b.routes {
		mux.HandleFunc(route.Method+" /api/v1"+route.Path, func(http.ResponseWriter, *http.Request) {
			op, err := b.s.operation(route)
			must(b.t, err)
			in := &openapi3filter.ResponseValidationInput{RequestValidationInput: &openapi3filter.RequestValidationInput{Request: r, Route: op.at}, Status: out.status, Header: out.header,
				Options: &openapi3filter.Options{IncludeResponseStatus: true}}
			in.SetBodyBytes(body)
			if err := openapi3filter.ValidateResponse(context.Background(), in); err != nil && !strings.HasPrefix(out.header.Get("Content-Type"), "text/") && out.header.Get("Content-Type") != "application/octet-stream" {
				b.t.Errorf("%s %s answers %d, and not as the contract says: %v", r.Method, r.URL.Path, out.status, err)
			}
		})
	}
	mux.ServeHTTP(httptest.NewRecorder(), r) // a path that the contract does not have goes to nobody
	return out
}

// made sends a request that must work, and reads its answer.
func made[T any](b *bench, who person, method, path string, body any) T {
	b.t.Helper()
	r := b.send(who, method, path, body)
	if r.status >= 300 {
		b.t.Fatalf("%s %s: %d %s", method, path, r.status, r.body)
	}
	return into[T](b.t, r)
}

// wants sends a request that must be refused with a code.
func (b *bench) wants(who person, method, path string, body any, status int, code string) reply {
	b.t.Helper()
	r := b.send(who, method, path, body)
	if r.status != status || r.code() != code {
		b.t.Errorf("%s %s: %d %s, want %d %s", method, path, r.status, r.body, status, code)
	}
	return r
}

// eventually waits for a state with a deadline.
func eventually(t testing.TB, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if is() {
			return
		}
	}
	t.Fatalf("this did not come about in time: %s", what)
}

// madeUpImports stands for internal/imports.
type madeUpImports struct{ Imports }

var oneImport = apitypes.Import{Id: 1, Kind: "labels", Name: "labels.csv", State: "planned", By: "Example admin", Source: apitypes.Ref{Kind: "source", Id: "100", Name: "CSV"}, At: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC),
	Plan: apitypes.ImportPlan{Rows: []apitypes.ImportRow{}, Mistakes: []apitypes.FieldProblem{}, Questions: []apitypes.Conflict{}, Effect: apitypes.Effect{Warnings: []string{}, UsedBy: []apitypes.Ref{}}}}

func (madeUpImports) Create(context.Context, audit.Actor, apitypes.ImportInput) (*apitypes.Import, error) {
	return &oneImport, nil
}
func (madeUpImports) Get(context.Context, audit.Actor, int64) (*apitypes.Import, error) {
	return &oneImport, nil
}
func (madeUpImports) List(context.Context, audit.Actor, string, string, int) (*apitypes.ImportList, error) {
	return &apitypes.ImportList{Items: []apitypes.Import{oneImport}, Total: 1}, nil
}
func (madeUpImports) Apply(context.Context, audit.Actor, int64, apitypes.ImportChoice) (*apitypes.Import, error) {
	return &oneImport, nil
}
func (madeUpImports) RollBack(context.Context, audit.Actor, int64) (*apitypes.Import, error) {
	return &oneImport, nil
}

func madeUpAlerts() Alerts {
	return Alerts{
		List: func(context.Context, *pgxpool.Pool, model.Viewer, apitypes.ListAlertsParams) (*apitypes.AlertList, error) {
			return &apitypes.AlertList{Items: []apitypes.Alert{}}, nil
		},
		Seen: func(context.Context, *pgxpool.Pool, audit.Actor, int64) error { return nil },
		Test: func(context.Context, *pgxpool.Pool, *settings.Store, audit.Actor) error { return nil },
		Would: func(_ context.Context, in apitypes.AlertRuleInput) (int, string) {
			return int(1000 / in.Content.Contacts), ""
		},
		Dress: func(_ context.Context, _ *pgxpool.Pool, rules ...*apitypes.AlertRule) error {
			for _, r := range rules {
				r.InWords = "When something happens"
			}
			return nil
		},
	}
}

func ip(s string) netip.Addr { return netip.MustParseAddr(s) }

// actor is the person for a call past the API.
func (b *bench) actor(p person) audit.Actor {
	role := map[int64]apitypes.AccountRole{b.reader.id: "read-only", b.operator.id: "operator", b.admin.id: "admin"}[p.id]
	return audit.Actor{Viewer: model.Viewer{Key: fmt.Sprintf("account:%d", p.id), Account: p.id, Name: "Example " + string(role), Role: role}, Address: ip("192.0.2.25")}
}
