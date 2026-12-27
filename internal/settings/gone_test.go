package settings

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// putProvider writes a provider list as flo-worker does.
func (b *bench) putProvider(source int64, name string, list ...string) (id int64) {
	b.t.Helper()
	_, err := b.Change(b.ctx, audit.System, false, func(ctx context.Context, tx *Tx) (err error) {
		id, err = tx.PutProvider(ctx, source, name, list)
		return err
	})
	must(b.t, err)
	return id
}

// A rule that lost its provider list would match every address. So the list stays while a rule or a group names it.
func TestASourceGoesOnlyWhenNothingUsesItsLists(t *testing.T) {
	b := newBench(t)
	src := b.source("provider", "Example cloud")
	id := b.putProvider(src.Id, "Example cloud", "198.51.100.0/24")
	c, _, err := b.Categories.Create(b.ctx, b.operator, apitypes.CategoryInput{Name: "Cloud apps", Enabled: true, Rules: []apitypes.RuleTests{{Protocols: []int64{17}, Ports: []string{"3478-3481"}, Providers: []int64{id}}}}, false)
	must(t, err)
	g, _, err := b.Groups.Create(b.ctx, b.operator, apitypes.GroupInput{Name: "Clouds", Includes: apitypes.GroupMembers{Providers: []int64{id}}, Enabled: true}, false)
	must(t, err)
	_, _, err = b.Sources.Update(b.ctx, b.admin, src.Id, src.Revision, apitypes.SourceInput{Kind: "provider", Name: src.Name, Address: src.Address, EveryMinutes: 60}, false)
	must(t, err)
	err = b.Sources.Delete(b.ctx, b.admin, src.Id, 2)
	b.wants(err, "in_use")
	if text := err.Error(); !strings.Contains(text, "Cloud apps") || !strings.Contains(text, "Clouds") {
		t.Errorf("the answer does not name the two: %s", text)
	}
	must(t, b.Groups.Delete(b.ctx, b.admin, g.Id, 1))
	must(t, b.Categories.Delete(b.ctx, b.admin, c.Id, 1))
	b.wants(b.Sources.Delete(b.ctx, b.admin, src.Id, 2), "")
}

// If a list is lost all the same, nothing is published with a test missing.
func TestARuleNeverLosesATest(t *testing.T) {
	b := newBench(t)
	id := b.putProvider(b.source("provider", "Example cloud").Id, "Example cloud", "198.51.100.0/24")
	_, _, err := b.Tags.Create(b.ctx, b.operator, apitypes.TagInput{Name: "Cloud", Enabled: true, Rules: []apitypes.RuleTests{{Protocols: []int64{6}, Providers: []int64{id}}}}, false)
	must(t, err)
	version := b.published().Version
	_, err = b.db.Exec(b.ctx, "UPDATE provider SET deleted_at = now()")
	must(t, err)
	_, _, err = b.Regions.Create(b.ctx, b.admin, apitypes.RegionInput{Name: "West", Enabled: true}, false)
	b.wants(err, "not_possible")
	if b.published().Version != version {
		t.Error("the rule went out without its provider list")
	}
}

func (b *bench) summary() (text string) {
	b.t.Helper()
	must(b.t, b.db.QueryRow(b.ctx, "SELECT summary FROM settings_version ORDER BY version DESC LIMIT 1").Scan(&text))
	return text
}

// What flo-worker writes is in the audit and in the words of the version too.
func TestWhatTheWorkerWritesIsLogged(t *testing.T) {
	b := newBench(t)
	src := b.source("provider", "Example cloud")
	for i, list := range [][]string{{"198.51.100.0/24"}, {"198.51.100.0/24"}, {"198.51.100.0/25"}} {
		b.putProvider(src.Id, "Example cloud", list...)
		if n, want := b.count("SELECT count(*) FROM audit WHERE kind = 'provider'"), []int{1, 1, 2}[i]; n != want {
			t.Errorf("after list %d the audit has %d lines, want %d", i, n, want)
		}
	}
	if got := b.summary(); got != "The provider list Example cloud was changed." {
		t.Errorf("the version says %q", got)
	}
	site := b.site("S01")
	_, err := b.Change(b.ctx, audit.System, false, func(ctx context.Context, tx *Tx) error {
		if err := tx.SetASFile(ctx, "as-1.csv"); err != nil {
			return err
		}
		return tx.SetKey(ctx, "site", "hirdir", site, "example-key")
	})
	must(t, err)
	if b.count("SELECT count(*) FROM audit WHERE kind = 'as-file' OR kind = 'site' AND after ? 'hirdir_id'") != 2 || strings.Contains(b.summary(), "Nothing") {
		t.Errorf("the audit has no line for the AS data or the key, or the version says %q", b.summary())
	}
	var csv int64
	must(t, b.db.QueryRow(b.ctx, "SELECT id FROM source WHERE kind = 'csv'").Scan(&csv))
	_, err = b.Change(b.ctx, audit.System, false, func(ctx context.Context, tx *Tx) error {
		_, _, _, err := tx.PutEntries(ctx, csv, []Entry{{SourceRange: model.SourceRange{Prefix: ranges.Prefixes("198.18.7.0/24")[0]}}}, nil)
		return err
	})
	must(t, err)
	if !strings.Contains(b.summary(), ": 1 added") {
		t.Errorf("the version says %q", b.summary())
	}
}

// One router whose address another one has now must not stop all the rest.
func TestEnableAllDoesWhatItCan(t *testing.T) {
	b := newBench(t)
	site := b.site("S01")
	old := b.router("s01-wan-r01", "192.0.2.1", site)
	_, _, err := b.Routers.Update(b.ctx, b.admin, old.Id, old.Revision, apitypes.RouterInput{Name: old.Name, Address: old.Address, SiteId: site, InterfacesFrom: "router"}, false)
	must(t, err)
	b.router("s01-wan-r02", "192.0.2.1", site)
	l := b.label("Contractors", "198.18.1.0/24")
	_, _, err = b.Labels.Update(b.ctx, b.operator, l.Id, l.Revision, apitypes.LabelInput{Name: l.Name, Ranges: l.Ranges}, false)
	must(t, err)
	for _, dry := range []bool{true, false} {
		r, err := b.ChangeDisabled(b.ctx, b.admin, apitypes.DisabledAction{Action: "enable"}, dry)
		b.wants(err, "")
		if err == nil && (len(r.Done) != 1 || r.Done[0].Id != l.Id || len(r.Kept) != 1 || r.Kept[0].Id != old.Id) {
			t.Errorf("dry %v: %+v", dry, r)
		}
	}
	if got := b.summary(); b.count("SELECT count(*) FROM label WHERE disabled_at IS NULL") != 1 || got != "1 disabled thing was enabled." {
		t.Errorf("the label is still disabled, or the version says %q", got)
	}
}

// The region was disabled before its site, and the site goes in the same run.
func TestDeleteAllTakesUsersFirst(t *testing.T) {
	b := newBench(t)
	r, _, err := b.Regions.Create(b.ctx, b.admin, apitypes.RegionInput{Name: "West", Enabled: true}, false)
	must(t, err)
	s, _, err := b.Sites.Create(b.ctx, b.admin, apitypes.SiteInput{Code: "S09", Name: "Example", Kind: "field", RegionId: &r.Id, Enabled: true}, false)
	must(t, err)
	_, _, err = b.Regions.Update(b.ctx, b.admin, r.Id, 1, apitypes.RegionInput{Name: "West"}, false)
	must(t, err)
	_, _, err = b.Sites.Update(b.ctx, b.admin, s.Id, 1, apitypes.SiteInput{Code: "S09", Name: "Example", Kind: "field", RegionId: &r.Id}, false)
	must(t, err)
	// Whoever saw only the region gets only the region: the site came since.
	seen := apitypes.DisabledAction{Action: "delete"}
	seen.Things = append(seen.Things, struct {
		Id   int64  `json:"id"`
		Kind string `json:"kind"`
	}{r.Id, "region"})
	got, err := b.ChangeDisabled(b.ctx, b.admin, seen, true)
	must(t, err)
	if len(got.Done) != 0 || len(got.Kept) != 1 || got.Kept[0].Kind != "region" {
		t.Errorf("only the region was named: %+v", got)
	}
	got, err = b.ChangeDisabled(b.ctx, b.admin, apitypes.DisabledAction{Action: "delete"}, false)
	must(t, err)
	if len(got.Done) != 2 || len(got.Kept) != 0 {
		t.Errorf("%+v", got)
	}
}

// The report lists every kind that has the field enabled, in UTC, and a look at the watch list is in the audit.
func TestTheReportOfDisabledThings(t *testing.T) {
	b := newBench(t)
	listed := map[string]bool{}
	for _, k := range b.kinds() {
		listed[k.kind] = true
	}
	store := reflect.ValueOf(b.Store).Elem()
	for i := range store.NumField() {
		create, ok := store.Field(i).Type().MethodByName("Create")
		if !ok {
			continue
		}
		if _, has := create.Type.In(3).FieldByName("Enabled"); has && !listed[store.Field(i).Elem().FieldByName("kind").String()] {
			t.Errorf("the report leaves out %s", store.Type().Field(i).Name)
		}
	}
	_, _, err := b.Watched.Create(b.ctx, b.operator, apitypes.WatchRangeInput{Prefix: "203.0.113.7/32", Class: "threat", Owner: "Security desk", Reason: "Ticket 1234"}, false)
	must(t, err)
	list, err := b.Disabled(b.ctx, b.admin, "", 0)
	must(t, err)
	if len(list) != 1 || list[0].At.Location() != time.UTC || b.count("SELECT count(*) FROM audit WHERE kind = 'watch' AND action = 'viewed'") != 1 {
		t.Errorf("%+v, and %d views in the audit", list, b.count("SELECT count(*) FROM audit WHERE kind = 'watch' AND action = 'viewed'"))
	}
	_, err = b.Disabled(b.ctx, b.admin, "labels", 0)
	b.wants(err, "invalid")
}

// The default credential is in use by each router that has none of its own.
func TestTheDefaultCredentialIsInUse(t *testing.T) {
	b := newBench(t)
	in := apitypes.SnmpCredentialInput{Name: "Example", Version: "v2c", Community: "made-up-text", Default: true, Enabled: true}
	c, _, err := b.Credentials.Create(b.ctx, b.admin, in, false)
	must(t, err)
	r, _, err := b.Routers.Create(b.ctx, b.admin, apitypes.RouterInput{Name: "s01-wan-r01", Address: "192.0.2.1", SiteId: b.site("S01"), InterfacesFrom: "snmp", Enabled: true}, false)
	must(t, err)
	b.wants(b.Credentials.Delete(b.ctx, b.admin, c.Id, c.Revision), "in_use")
	in.Enabled, in.Community = false, ""
	_, p, err := b.Credentials.Update(b.ctx, b.admin, c.Id, c.Revision, in, true)
	must(t, err)
	if len(p.Warnings) != 1 {
		t.Errorf("nobody is told that a router loses its credential: %q", p.Warnings)
	}
	must(t, b.Routers.Delete(b.ctx, b.admin, r.Id, r.Revision))
	must(t, b.Credentials.Delete(b.ctx, b.admin, c.Id, c.Revision))
	if b.count("SELECT count(*) FROM setting WHERE name = 'snmp-default' AND value ? 'id'") != 0 {
		t.Error("the default is still the credential that is gone")
	}
}

func TestALocationMovesOnlyWhenItIsEmpty(t *testing.T) {
	b := newBench(t)
	one, two := b.site("S01"), b.site("S02")
	l, _, err := b.Locations.Create(b.ctx, b.admin, apitypes.LocationInput{Name: "Room", SiteId: one, Enabled: true}, false)
	must(t, err)
	_, _, err = b.Routers.Create(b.ctx, b.admin, apitypes.RouterInput{Name: "s01-wan-r01", Address: "192.0.2.1", SiteId: one, LocationId: &l.Id, InterfacesFrom: "router", Enabled: true}, false)
	must(t, err)
	_, _, err = b.Locations.Update(b.ctx, b.admin, l.Id, 1, apitypes.LocationInput{Name: "Room", SiteId: two, Enabled: true}, false)
	b.wants(err, "in_use")
	_, _, err = b.Locations.Update(b.ctx, b.admin, l.Id, 1, apitypes.LocationInput{Name: "Room 2", SiteId: one, Enabled: true}, false)
	b.wants(err, "")
}
