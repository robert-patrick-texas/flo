package settings

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/secret"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// bench is a store with a database and a folder of its own, and one account for each role.
type bench struct {
	*Store
	t                         *testing.T
	ctx                       context.Context
	admin, operator, readOnly audit.Actor
	opener                    *secret.Opener
}

func newBench(t *testing.T) *bench {
	t.Helper()
	t.Parallel()
	benches <- struct{}{}
	t.Cleanup(func() { <-benches })
	db := testdb.Postgres(t)
	private, public, err := secret.NewKey()
	must(t, err)
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "key"), private, 0o600))
	must(t, os.WriteFile(filepath.Join(dir, "pub"), public, 0o600))
	sealer, err := secret.NewSealer(filepath.Join(dir, "pub"))
	must(t, err)
	opener, err := secret.NewOpener(filepath.Join(dir, "key"))
	must(t, err)
	b := &bench{t: t, ctx: t.Context(), opener: opener,
		Store: New(db, Options{Directory: t.TempDir(), Merge: mergeRanges, Finish: finishRanges, Sealer: sealer, Keep: func() time.Duration { return 100 * 24 * time.Hour }})}
	root := audit.Actor{Viewer: model.Viewer{Key: "root", Name: "root", Role: model.Admin}}
	for name, role := range map[string]apitypes.AccountRole{"admin": model.Admin, "operator": model.Operator, "read-only": model.ReadOnly} {
		a, _, err := b.Accounts.Create(b.ctx, root, apitypes.AccountInput{SignIn: "example-" + name, Name: "Example " + name, Role: role, Enabled: true}, false)
		must(t, err)
		_, err = db.Exec(b.ctx, "UPDATE account SET password_hash = 'made-up' WHERE id = $1", a.Id)
		must(t, err)
		who := audit.Actor{Viewer: model.Viewer{Key: "account:" + name, Account: a.Id, Name: a.Name, Role: role}, Address: netip.MustParseAddr("192.0.2.25")}
		*map[string]*audit.Actor{"admin": &b.admin, "operator": &b.operator, "read-only": &b.readOnly}[name] = who
	}
	return b
}

// benches is how many tests work at the same time. Each has a few connections, and the server allows 100 to all projects.
var benches = make(chan struct{}, 8)

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// code gives the word of a Problem, "" for no error, and the text of any other error.
func codeOf(err error) string {
	if err == nil {
		return ""
	}
	if p, ok := errors.AsType[apitypes.Problem](err); ok {
		return p.Code
	}
	return err.Error()
}

func (b *bench) wants(err error, code string) {
	b.t.Helper()
	if got := codeOf(err); got != code {
		b.t.Errorf("got %q, want %q: %v", got, code, err)
	}
}

// file reads what the collector would load.
func (b *bench) published() *model.Settings {
	b.t.Helper()
	s, err := model.ReadSettings(b.file())
	must(b.t, err)
	return s
}

func (b *bench) site(code string) int64 {
	b.t.Helper()
	s, _, err := b.Sites.Create(b.ctx, b.admin, apitypes.SiteInput{Code: code, Name: "Example " + code, Kind: "field", Enabled: true}, false)
	must(b.t, err)
	return s.Id
}

func (b *bench) router(name, address string, site int64) *apitypes.Router {
	b.t.Helper()
	r, _, err := b.Routers.Create(b.ctx, b.admin, apitypes.RouterInput{Name: name, Address: address, SiteId: site, InterfacesFrom: "router", Enabled: true}, false)
	must(b.t, err)
	return r
}

func (b *bench) entry(in apitypes.RangeEntryInput) *apitypes.RangeEntry {
	b.t.Helper()
	e, _, err := b.Entries.Create(b.ctx, b.admin, in, false)
	must(b.t, err)
	return e
}

func (b *bench) label(name string, ranges ...string) *apitypes.Label {
	b.t.Helper()
	l, _, err := b.Labels.Create(b.ctx, b.operator, apitypes.LabelInput{Name: name, Ranges: ranges, Enabled: true}, false)
	must(b.t, err)
	return l
}

// observe gives a router the interfaces of the list.
func (b *bench) observe(router int64, source string, seen ...model.ImportedInterface) *Observed {
	b.t.Helper()
	var o *Observed
	_, err := b.Change(b.ctx, audit.System, false, func(ctx context.Context, tx *Tx) (err error) {
		o, err = tx.Observe(ctx, router, source, seen)
		return err
	})
	must(b.t, err)
	return o
}

func (b *bench) count(sql string, args ...any) (n int) {
	b.t.Helper()
	must(b.t, b.db.QueryRow(b.ctx, sql, args...).Scan(&n))
	return n
}

func rangeOf(s *model.Settings, prefix string) *model.Range {
	for i, r := range s.Ranges {
		if r.Prefix.String() == prefix && r.Ended == nil {
			return &s.Ranges[i]
		}
	}
	return nil
}
