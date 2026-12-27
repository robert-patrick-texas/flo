package discover

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/secret"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/snmp/snmptest"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

const community = "made-up-community"

var root = audit.Actor{Viewer: model.Viewer{Key: "root", Name: "root", Role: model.Admin}}

// logged is a log that a test reads while others write.
type logged struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logged) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logged) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

type bench struct {
	*Service
	t     *testing.T
	ctx   context.Context
	db    *pgxpool.Pool
	store *settings.Store
	sink  *fake.Sink
	log   *logged
	ports map[netip.Addr]uint16
	site  int64
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func options(t testing.TB, text string) func() *config.Config {
	t.Helper()
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "config.toml"), []byte(text), 0o600))
	c, err := config.Load(dir)
	must(t, err)
	return func() *config.Config { return c }
}

// quick has the shortest timeout that the option allows, and more lines for the group snmp.
func quick(t testing.TB, more ...string) func() *config.Config {
	return options(t, "[time]\nzone = \"Etc/UTC\"\n[snmp]\ntimeout = \"1s\"\n"+strings.Join(more, "\n"))
}

// benches is how many tests with a database work at the same time: the server allows 100 connections to all projects.
var benches = make(chan struct{}, 4)

func newBench(t *testing.T) *bench {
	t.Helper()
	t.Parallel()
	benches <- struct{}{}
	t.Cleanup(func() { <-benches })
	b := &bench{t: t, ctx: t.Context(), db: testdb.Postgres(t), sink: &fake.Sink{}, log: &logged{}, ports: map[netip.Addr]uint16{}}
	private, public, err := secret.NewKey()
	must(t, err)
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "key"), private, 0o600))
	must(t, os.WriteFile(filepath.Join(dir, "pub"), public, 0o600))
	sealer, err := secret.NewSealer(filepath.Join(dir, "pub"))
	must(t, err)
	opener, err := secret.NewOpener(filepath.Join(dir, "key"))
	must(t, err)
	b.store = settings.New(b.db, settings.Options{Directory: t.TempDir(), Sealer: sealer})
	// The daily turn is half a day away, whenever the tests run: only a test of the turn itself may meet it.
	turn := time.Now().UTC().Add(12 * time.Hour).Format("15:04")
	b.Service = New(Options{DB: b.db, Settings: b.store, Opener: opener, Counters: b.sink, Log: slog.New(slog.NewTextHandler(b.log, nil)),
		Config: quick(t, `discover_at = "`+turn+`"`), Port: func(a netip.Addr) uint16 { return b.ports[a] }})
	s, _, err := b.store.Sites.Create(b.ctx, root, apitypes.SiteInput{Code: "S01", Name: "Example S01", Kind: "field", Enabled: true}, false)
	must(t, err)
	b.site = s.Id
	return b
}

// router registers an agent as a router that flo has known for ten days.
func (b *bench) router(name, source string, a *snmptest.Agent) int64 {
	b.t.Helper()
	at := a.Address()
	b.ports[at.Addr()] = at.Port()
	r, _, err := b.store.Routers.Create(b.ctx, root, apitypes.RouterInput{Name: name, Address: at.Addr().String(), SiteId: b.site, InterfacesFrom: apitypes.RouterInputInterfacesFrom(source), Enabled: true}, false)
	must(b.t, err)
	b.exec("UPDATE router SET created_at = now() - interval '10 days' WHERE id = $1", r.Id)
	return r.Id
}

func (b *bench) credential(in apitypes.SnmpCredentialInput) *apitypes.SnmpCredential {
	b.t.Helper()
	in.Enabled = true
	c, _, err := b.store.Credentials.Create(b.ctx, root, in, false)
	must(b.t, err)
	return c
}

func (b *bench) v2c() *apitypes.SnmpCredential {
	b.t.Helper()
	return b.credential(apitypes.SnmpCredentialInput{Name: "default", Version: "v2c", Community: community, Default: true})
}

func (b *bench) exec(sql string, args ...any) {
	b.t.Helper()
	_, err := b.db.Exec(b.ctx, sql, args...)
	must(b.t, err)
}

func one[T any](b *bench, sql string, args ...any) (v T) {
	b.t.Helper()
	must(b.t, b.db.QueryRow(b.ctx, sql, args...).Scan(&v))
	return v
}

// ask runs a job as flo-worker does.
func (b *bench) ask(routers ...int64) *Result {
	b.t.Helper()
	input, err := json.Marshal(apitypes.Discover{Routers: routers})
	must(b.t, err)
	last := 0.0
	out, err := b.Kinds()[Kind](b.ctx, input, func(p float64) { last = p })
	must(b.t, err)
	if last != 1 {
		b.t.Errorf("the job ended, and its progress is %v", last)
	}
	return out.(*Result)
}

// due looks at the clock once, and gives the routers of the job that it started, if any. The job is then done.
func (b *bench) due(now time.Time) []int64 {
	b.t.Helper()
	must(b.t, b.tick(b.ctx, now))
	var in apitypes.Discover
	raw := one[[]byte](b, "SELECT coalesce((SELECT input FROM job WHERE kind = 'discover' AND state = 'waiting'), '{}')")
	must(b.t, json.Unmarshal(raw, &in))
	b.exec("UPDATE job SET state = 'done' WHERE kind = 'discover'")
	return in.Routers
}

func (b *bench) find(id int64) *apitypes.Router {
	b.t.Helper()
	r, err := b.store.Routers.Get(b.ctx, root, id)
	must(b.t, err)
	return r
}

func (b *bench) interfaces(router int64) map[string]apitypes.Interface {
	b.t.Helper()
	l, err := b.store.Interfaces.List(b.ctx, root, settings.Filter{By: map[string]any{"router": router}, Limit: 100})
	must(b.t, err)
	out := map[string]apitypes.Interface{}
	for _, i := range l.Items {
		out[i.Name] = i
	}
	return out
}

func has(t *testing.T, text, want string) {
	t.Helper()
	if !strings.Contains(text, want) {
		t.Errorf("got %q, want it to say %q", text, want)
	}
}
