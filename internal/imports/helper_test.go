package imports

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// bench is a settings database of its own, with one admin and one operator.
type bench struct {
	*Imports
	t               *testing.T
	ctx             context.Context
	db              *pgxpool.Pool
	store           *settings.Store
	folder          string
	admin, operator audit.Actor
}

// benches is how many tests work at the same time: each has a few connections.
var benches = make(chan struct{}, 6)

func newBench(t *testing.T) *bench {
	t.Helper()
	t.Parallel()
	benches <- struct{}{}
	t.Cleanup(func() { <-benches })
	db := testdb.Postgres(t)
	sealer, opener := testdb.Keys(t)
	b := &bench{t: t, ctx: t.Context(), db: db, folder: t.TempDir()}
	b.store = settings.New(db, settings.Options{Directory: b.folder, Sealer: sealer})
	b.Imports = New(Options{DB: db, Store: b.store, Folder: b.folder, Stop: func() int { return 5 }, Opener: opener})
	_, err := b.store.Finish(b.ctx)
	must(t, err)
	root := audit.Actor{Viewer: model.Viewer{Key: "root", Name: "root", Role: model.Admin}}
	for name, to := range map[string]*audit.Actor{"admin": &b.admin, "operator": &b.operator} {
		role := map[string]apitypes.AccountRole{"admin": model.Admin, "operator": model.Operator}[name]
		a, _, err := b.store.Accounts.Create(b.ctx, root, apitypes.AccountInput{SignIn: "example-" + name, Name: "Example " + name, Role: role, Enabled: true}, false)
		must(t, err)
		*to = audit.Actor{Viewer: model.Viewer{Key: "account:" + name, Account: a.Id, Name: a.Name, Role: role}}
	}
	return b
}

var must = testdb.Must

func codeOf(err error) string {
	if err == nil {
		return ""
	}
	if p, ok := errors.AsType[apitypes.Problem](err); ok {
		return p.Code
	}
	return err.Error()
}

// check brings a file and gives its plan.
func (b *bench) planOf(who audit.Actor, kind, content string, replace bool) *apitypes.Import {
	b.t.Helper()
	i, err := b.Create(b.ctx, who, apitypes.ImportInput{Kind: apitypes.ImportInputKind(kind), Name: kind + ".csv", Content: content, Replace: replace})
	must(b.t, err)
	if i.State != "checking" {
		b.t.Fatalf("a new import is %s", i.State)
	}
	raw, _ := json.Marshal(map[string]int64{"import": i.Id})
	_, err = b.check(b.ctx, raw, func(float64) {})
	must(b.t, err)
	i, err = b.Get(b.ctx, who, i.Id)
	must(b.t, err)
	return i
}

// plansForNothing has PostgreSQL look at the tables of the servers again and again, as it does by itself at any moment. In the middle of an import it
// sees no row of it, and then plans for a table without any. The import must not get slow by that.
func (b *bench) plansForNothing() (stop func()) {
	ctx, stop := context.WithCancel(b.t.Context())
	go func() {
		for ctx.Err() == nil {
			_, _ = b.db.Exec(ctx, "ANALYZE server, server_entry, published_server")
			select {
			case <-time.After(200 * time.Millisecond):
			case <-ctx.Done():
			}
		}
	}()
	return stop
}

func inputOf(kind, content string) apitypes.ImportInput {
	return apitypes.ImportInput{Kind: apitypes.ImportInputKind(kind), Name: kind + ".csv", Content: content}
}

// load imports a file that has to be right.
func (b *bench) load(kind, content string) *apitypes.Import {
	b.t.Helper()
	i := b.planOf(b.admin, kind, content, false)
	if i.State != "planned" {
		b.t.Fatalf("%s: %s %+v", kind, i.State, i.Plan.Mistakes)
	}
	i, err := b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{})
	must(b.t, err)
	return i
}

func (b *bench) count(sql string, args ...any) (n int) {
	b.t.Helper()
	must(b.t, b.db.QueryRow(b.ctx, sql, args...).Scan(&n))
	return n
}

func (b *bench) text(sql string, args ...any) (s string) {
	b.t.Helper()
	must(b.t, b.db.QueryRow(b.ctx, sql, args...).Scan(&s))
	return s
}

func (b *bench) published() *model.Settings {
	b.t.Helper()
	s, err := model.ReadSettings(filepath.Join(b.folder, model.SettingsFile))
	must(b.t, err)
	return s
}

func (b *bench) rangeOf(prefix string) *model.Range {
	b.t.Helper()
	s := b.published()
	for i, r := range s.Ranges {
		if r.Prefix.String() == prefix && r.Ended == nil {
			return &s.Ranges[i]
		}
	}
	return nil
}

// v4 gives a /24 of the networks for tests.
func v4(n int) netip.Prefix {
	return netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 18, byte(n), 0}), 24)
}
