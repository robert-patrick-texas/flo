//go:build load

package load

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/alerts"
	"github.com/robert-patrick-texas/flo/internal/api"
	"github.com/robert-patrick-texas/flo/internal/auth"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/demo"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// network is the made-up network of the history, in a settings database of its own.
type network struct {
	db                  *pgxpool.Pool
	store               *settings.Store
	published, scenario string
}

func newNetwork(t *testing.T) *network {
	t.Helper()
	n := &network{db: testdb.Postgres(t), published: t.TempDir()}
	// The hour comes back three times in each hour of the history, as a mean. A small history needs a small hour.
	a := min(400, max(1, records(t)/(days(t)*24*3600*3)))
	n.scenario = scenario(t, t.TempDir(), "history", map[string]string{"records_per_second = .*": fmt.Sprintf("records_per_second = %d", a)})
	n.store = settings.New(n.db, settings.Options{Directory: n.published})
	s, err := flogen.Load(n.scenario)
	if err != nil {
		t.Fatal(err)
	}
	r := &flogen.Run{Scenario: s, Loopback: true}
	if err := r.Prepare(); err != nil {
		t.Fatal(err)
	}
	if err := demo.Define(t.Context(), n.db, n.store, n.published, r.Network); err != nil {
		t.Fatal(err)
	}
	return n
}

// options are the usual ones of flo, so its limits are in force.
func options(t *testing.T, more string) *config.Config {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(more), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// ends is a clock that stands still where the history ends, so that a history of last week looks like one of today.
func (h *history) ends() *model.TestClock {
	clock := new(model.TestClock)
	clock.Set(h.to.Add(2 * time.Minute)) // a period that ends now ends two minutes ago
	return clock
}

// questions is the query layer over the history, with the usual limits.
func (h *history) questions(n *network, c *config.Config) *query.Querier {
	return query.New(query.Options{Pool: h.flows, Settings: n.store, Directory: n.store, Clock: h.ends(), Zone: c.Zone, Limits: func() query.Limits { return query.LimitsFrom(c) }})
}

// flo is a flo-api over the history.
type flo struct {
	address string       // for browsers
	root    *http.Client // on the server itself
}

func (h *history) serve(t *testing.T, n *network) *flo {
	t.Helper()
	dir := t.TempDir()
	c := options(t, fmt.Sprintf("settings.directory = %q\nquery.export_directory = %q\n", n.published, dir))
	use := func() *config.Config { return c }
	server, err := api.New(api.Options{DB: n.db, Flows: h.flows, Settings: n.store, Questions: h.questions(n, c), Config: use, RootID: uint32(os.Getuid()), Now: h.ends().Now,
		Auth: auth.New(n.db, func() auth.Limits { return auth.LimitsFrom(c) }), Log: slog.New(slog.NewTextHandler(t.Output(), &slog.HandlerOptions{Level: slog.LevelWarn})),
		Alerts: api.Alerts{List: alerts.List, Seen: alerts.Seen, Dress: alerts.Dress, Test: alerts.RequestTest}, FullDisks: func() []string { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	web, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	socket, err := net.Listen("unix", filepath.Join(dir, "api.sock"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- server.Serve(ctx, web, socket) }()
	t.Cleanup(func() {
		stop()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	})
	return &flo{address: "http://" + web.Addr().String(), root: &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", socket.Addr().String())
	}}}}
}

// person is a browser that somebody signed in with.
type person struct {
	web     *http.Client
	address string
	csrf    string
}

const password = "an example password 42"

// person makes an account, and signs in with it.
func (f *flo) person(t *testing.T, i int) *person {
	t.Helper()
	name := fmt.Sprintf("example-%d", i)
	made := struct {
		ID int64 `json:"id"`
	}{}
	f.must(t, http.MethodPost, "/accounts", map[string]any{"sign_in": name, "name": "Example Person", "role": "admin", "enabled": true}, &made)
	f.must(t, http.MethodPut, fmt.Sprintf("/accounts/%d/password", made.ID), map[string]any{"password": password, "must_change": false}, nil)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	// A browser has six connections to one server.
	p := &person{address: f.address, web: &http.Client{Jar: jar, Transport: &http.Transport{MaxConnsPerHost: 6, MaxIdleConnsPerHost: 6}}}
	me := struct {
		CSRF string `json:"csrf_token"`
	}{}
	if status, text, err := p.ask(t.Context(), http.MethodPost, "/session", map[string]any{"sign_in": name, "password": password}); err != nil || status != http.StatusOK {
		t.Fatalf("%s cannot sign in: %d %s %v", name, status, text, err)
	} else if err := json.Unmarshal(text, &me); err != nil {
		t.Fatal(err)
	}
	p.csrf = me.CSRF
	return p
}

// must asks as root, and wants an answer without a fault.
func (f *flo) must(t *testing.T, method, path string, body, into any) {
	t.Helper()
	status, text, err := do(t.Context(), f.root, method, "http://flo/api/v1"+path, "", body)
	if err == nil && status < 300 && into != nil {
		err = json.Unmarshal(text, into)
	}
	if err != nil || status >= 300 {
		t.Fatalf("%s %s: %d %s %v", method, path, status, text, err)
	}
}

func (p *person) ask(ctx context.Context, method, path string, body any) (int, []byte, error) {
	return do(ctx, p.web, method, p.address+"/api/v1"+path, p.csrf, body)
}

func do(ctx context.Context, web *http.Client, method, url, csrf string, body any) (int, []byte, error) {
	var in io.Reader
	if body != nil {
		text, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		in = bytes.NewReader(text)
	}
	r, err := http.NewRequestWithContext(ctx, method, url, in)
	if err != nil {
		return 0, nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-CSRF-Token", csrf)
	resp, err := web.Do(r)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	text, err := io.ReadAll(resp.Body)
	return resp.StatusCode, text, err
}
