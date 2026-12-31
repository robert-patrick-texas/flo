package settings

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func (b *bench) nameIndexes(router int64, indexes ...uint32) (o *Observed) {
	b.t.Helper()
	_, err := b.Change(b.ctx, audit.System, false, func(ctx context.Context, tx *Tx) (err error) {
		o, err = tx.NameIndexes(ctx, router, indexes)
		return err
	})
	must(b.t, err)
	return o
}

func (b *bench) backTo(version uint32) *Preview {
	b.t.Helper()
	p, err := b.Restore(b.ctx, b.admin, version, false)
	must(b.t, err)
	return p
}

func interfaceOf(s *model.Settings, name string) *model.Interface {
	for i := range s.Interfaces {
		if s.Interfaces[i].Name == name {
			return &s.Interfaces[i]
		}
	}
	return nil
}

// The router named the interface since. That stays, and only what a person chose goes back.
func TestTheWayBackKeepsWhatARouterSaid(t *testing.T) {
	b := newBench(t)
	r := b.router("s01-wan-r01", "192.0.2.1", b.site("S01"))
	b.nameIndexes(r.Id, 3)
	b.setRole("ifIndex3", "hosts")
	good := b.published().Version
	b.setRole("ifIndex3", "wan")
	b.observe(r.Id, "snmp", model.ImportedInterface{Name: "Gi0/3", Index: 3, Speed: 1e9, Description: "LAN users"})
	b.backTo(good)
	i := interfaceOf(b.published(), "Gi0/3")
	if i == nil || i.Speed != 1e9 || i.Description != "LAN users" || i.Role != model.RoleHosts || len(b.published().Interfaces) != 1 {
		t.Errorf("the interfaces are %+v", b.published().Interfaces)
	}
	// The interface got another index, and flows name the old one again: a new stand-in has the old name.
	b.observe(r.Id, "snmp", model.ImportedInterface{Name: "Gi0/3", Index: 9})
	b.nameIndexes(r.Id, 3)
	b.backTo(good)
	s := b.published()
	if meant(s, r.Id, 9, time.Now()) != "Gi0/3" || meant(s, r.Id, 3, time.Now()) != "ifIndex3" {
		t.Errorf("the interfaces are %+v", s.Interfaces)
	}
}

// Where a CSV describes the interfaces, a person said all of it.
func TestTheWayBackForACSV(t *testing.T) {
	b := newBench(t)
	r, _, err := b.Routers.Create(b.ctx, b.admin, apitypes.RouterInput{Name: "s01-wan-r01", Address: "192.0.2.1", SiteId: b.site("S01"), InterfacesFrom: "csv", Enabled: true}, false)
	must(t, err)
	b.observe(r.Id, "csv", model.ImportedInterface{Name: "Gi0/1", Index: 1, Speed: 1e9, Description: "Users", Addresses: addresses([]string{"192.0.2.129"})})
	good := b.published()
	b.observe(r.Id, "csv", model.ImportedInterface{Name: "Gi0/1", Index: 1, Speed: 1e8, Description: "Wrong", Addresses: addresses([]string{"192.0.2.1"})})
	b.backTo(good.Version)
	if was, is := text(t, good.Interfaces), text(t, b.published().Interfaces); was != is {
		t.Errorf("before %s\nafter  %s", was, is)
	}
}

// No router says that the interface has an index now, so the way back gives it none.
func TestTheWayBackGivesNoOldIndex(t *testing.T) {
	b := newBench(t)
	r := b.router("s01-wan-r01", "192.0.2.1", b.site("S01"))
	b.observe(r.Id, "router", model.ImportedInterface{Name: "Gi0/1", Index: 1})
	b.setRole("Gi0/1", "hosts")
	b.observe(r.Id, "router", model.ImportedInterface{Name: "Gi0/2", Index: 1})
	b.observe(r.Id, "router", model.ImportedInterface{Name: "Gi0/2", Index: 5})
	good := b.published().Version
	b.label("Contractors", "198.18.1.0/24")
	b.backTo(good)
	if got := meant(b.published(), r.Id, 1, time.Now().Add(time.Second)); got != "" {
		t.Errorf("index 1 means %s, and no router said so", got)
	}
}

// Every change of the watch list is in the audit (D-26), and the warning names what goes.
func TestTheWayBackAndTheWatchList(t *testing.T) {
	b := newBench(t)
	stays, _, err := b.Watched.Create(b.ctx, b.operator, threat("203.0.113.7/32"), false)
	must(t, err)
	good := b.published().Version
	in := threat("203.0.113.7/32")
	in.Reason = "Ticket 9"
	_, _, err = b.Watched.Update(b.ctx, b.operator, stays.Id, 1, in, false)
	must(t, err)
	later, _, err := b.Watched.Create(b.ctx, b.operator, threat("203.0.113.9/32"), false)
	must(t, err)
	_, _, err = b.AlertRules.Create(b.ctx, b.operator, apitypes.AlertRuleInput{Name: "Contact", Kind: "contact", Severity: "critical", Content: apitypes.RuleContent{Ranges: []int64{later.Id}}, Enabled: true}, false)
	must(t, err)
	p := b.backTo(good)
	if text := strings.Join(p.Warnings, " "); !strings.Contains(text, "203.0.113.9/32") || !strings.Contains(text, "alert rules name something that is gone: Contact") {
		t.Errorf("the warning is %q", text)
	}
	for _, x := range []struct{ action, name string }{{"deleted", "203.0.113.9/32"}, {"changed", "203.0.113.7/32"}} {
		if n := b.count("SELECT count(*) FROM audit WHERE kind = 'watch' AND action = $1 AND name = $2 AND actor = $3", x.action, x.name, b.admin.Name); n != 1 {
			t.Errorf("%d lines say that %s was %s by the way back", n, x.name, x.action)
		}
	}
	if b.count("SELECT count(*) FROM watch_range WHERE deleted_at IS NULL AND reason = 'Ticket 1234'") != 1 {
		t.Error("the old reason did not come back")
	}
}

// The source was deleted and added again, so the list with this name is another one now.
func TestTheWayBackToAProviderList(t *testing.T) {
	b := newBench(t)
	first := b.source("provider", "Example cloud")
	id := b.putProvider(first.Id, "Example cloud", "198.51.100.0/24")
	l, _, err := b.Tags.Create(b.ctx, b.operator, apitypes.TagInput{Name: "Cloud", Enabled: true, Rules: []apitypes.RuleTests{{Providers: []int64{id}}}}, false)
	must(t, err)
	good := b.published().Version
	must(t, b.Tags.Delete(b.ctx, b.admin, l.Id, 1))
	_, _, err = b.Sources.Update(b.ctx, b.admin, first.Id, 1, apitypes.SourceInput{Kind: "provider", Name: first.Name, Address: first.Address, EveryMinutes: 60}, false)
	must(t, err)
	must(t, b.Sources.Delete(b.ctx, b.admin, first.Id, 2))
	b.putProvider(b.source("provider", "Example cloud").Id, "Example cloud", "203.0.113.0/24")
	b.backTo(good)
	s := b.published()
	var now []string
	for _, p := range s.Providers {
		if len(p.Prefixes) > 0 {
			now = append(now, text(t, p.Prefixes))
			if len(s.Tags) != 1 || len(s.Tags[0].Rules) != 1 || s.Tags[0].Rules[0].Providers[0] != p.Number {
				t.Errorf("the rule names %+v, and the list is %d", s.Tags, p.Number)
			}
		}
	}
	if len(now) != 1 || now[0] != `["203.0.113.0/24"]` {
		t.Errorf("the lists are %q", now)
	}
}

// A site that goes takes its locations with it. A published server stays, and no longer names the site.
func TestTheWayBackAndLaterPlaces(t *testing.T) {
	b := newBench(t)
	b.site("S01")
	good := b.published().Version
	two := b.site("S02")
	l, _, err := b.Locations.Create(b.ctx, b.admin, apitypes.LocationInput{Name: "Room", SiteId: two, Enabled: true}, false)
	must(t, err)
	in := apitypes.PublishedServerInput{Name: "web", Protocol: 6, PublicAddress: "198.51.100.80", PublicPort: 443, ServerAddress: "192.0.2.215", ServerPort: 8443, SiteId: &two}
	v, _, err := b.PublishedServers.Create(b.ctx, b.admin, in, false)
	must(t, err)
	later := b.label("Contractors", "198.18.1.0/24")
	p := b.backTo(good)
	if text := strings.Join(p.Warnings, " "); !strings.Contains(text, "Room") || !strings.Contains(text, "web") {
		t.Errorf("the warnings are %q", p.Warnings)
	}
	_, err = b.Locations.Get(b.ctx, b.admin, l.Id)
	b.wants(err, "not_found")
	v, err = b.PublishedServers.Get(b.ctx, b.admin, v.Id)
	must(t, err)
	in.SiteId, in.Name = v.SiteId, "web 2"
	_, _, err = b.PublishedServers.Update(b.ctx, b.admin, v.Id, v.Revision, in, false)
	b.wants(err, "")
	// And forward again: the location comes back with its site.
	b.backTo(uint32(b.count("SELECT max(version) FROM settings_version WHERE summary LIKE '%Contractors%'")))
	if l, err = b.Locations.Get(b.ctx, b.admin, l.Id); err != nil || l.SiteId != two {
		t.Errorf("the location is %+v, %v", l, err)
	}
	if _, err = b.Labels.Get(b.ctx, b.admin, later.Id); err != nil {
		t.Error(err)
	}
}

// A new database stands beside the file of an old one. The collector takes only a version above the one it has.
func TestANewDatabaseBesideAnOldFile(t *testing.T) {
	b := newBench(t)
	must(t, model.WriteSettings(b.file(), &model.Settings{Format: model.SettingsFormat, Version: 57}))
	did, err := b.Finish(b.ctx)
	must(t, err)
	if v := b.published().Version; v <= 57 || did == "" {
		t.Errorf("version %d, %q", v, did)
	}
}

// Flows that come before the collector has the new roles have the old ones, so the rebuild ends after that moment.
func TestTheRebuildCoversTheGap(t *testing.T) {
	b := newBench(t)
	r := b.router("s01-wan-r01", "192.0.2.1", b.site("S01"))
	b.observe(r.Id, "router", model.ImportedInterface{Name: "Gi0/1", Index: 1})
	page, err := b.Interfaces.List(b.ctx, b.admin, Filter{})
	must(t, err)
	p, err := b.SetRoles(b.ctx, b.admin, apitypes.RoleChange{Interfaces: []int64{page.Items[0].Id}, Role: "hosts", RebuildFrom: time.Now().Add(-time.Hour)}, false)
	must(t, err)
	if p.Summary != "1 interface gets the role hosts." {
		t.Errorf("the summary is %q", p.Summary)
	}
	if b.count(`SELECT count(*) FROM job j, settings_version v WHERE j.kind = 'rebuild' AND v.version = $1 AND (j.input->>'to')::timestamptz >= v.at + interval '5 seconds'
		AND j.run_at >= (j.input->>'to')::timestamptz - interval '1 ms'`, p.Version) != 1 {
		t.Error("the rebuild ends, or begins, before the collector has the new roles")
	}
}

// A new tunnel has no role, so no stored flow gets another mark.
func TestANewInterfaceNeedsNoRebuild(t *testing.T) {
	b := newBench(t)
	r := b.router("s01-wan-r01", "192.0.2.1", b.site("S01"))
	_, err := b.db.Exec(b.ctx, "UPDATE router SET created_at = now() - interval '200 days'")
	must(t, err)
	if o := b.observe(r.Id, "router", model.ImportedInterface{Name: "Tu50", Index: 50}); !o.RebuildFrom.IsZero() {
		t.Errorf("a new interface without a role asks for a rebuild from %v", o.RebuildFrom)
	}
	if o := b.observe(r.Id, "csv", model.ImportedInterface{Name: "Gi0/1", Index: 1, Role: model.RoleHosts}); o.RebuildFrom.IsZero() {
		t.Error("an interface that comes with a role changes the marks since the router is known")
	}
	// It moves to an index that nothing had before, and whoever says so knows no role: flows since then have none.
	moved := time.Now().Add(-time.Hour).Truncate(time.Microsecond).UTC()
	if o := b.observe(r.Id, "snmp", model.ImportedInterface{Name: "Gi0/1", Index: 9, Since: moved}); !o.RebuildFrom.Equal(moved) {
		t.Errorf("an interface with a role moved at %v, and the rebuild begins at %v", moved, o.RebuildFrom)
	}
	b.observe(r.Id, "router", model.ImportedInterface{Name: "Tu50", Index: 50})
	if b.count("SELECT count(*) FROM interface WHERE seen_at IS NOT NULL") != 2 {
		t.Error("flo does not say when it saw an interface")
	}
}

// An index comes from a packet that anybody can send, so a router gets only so many rows for them.
func TestTooManyInterfaces(t *testing.T) {
	b := newBench(t)
	r := b.router("s01-wan-r01", "192.0.2.1", b.site("S01"))
	_, err := b.db.Exec(b.ctx, "INSERT INTO interface (router_id, name) SELECT $1, 'ifIndex' || n FROM generate_series(1001, 1000 + $2::integer) n", r.Id, maxStandIns-2)
	must(t, err)
	if o := b.nameIndexes(r.Id, 1, 2, 3, 4); o.Added != 2 || o.Refused != 2 {
		t.Errorf("%+v", o)
	}
	if o := b.nameIndexes(r.Id, 5); o.Added != 0 || o.Refused != 1 {
		t.Errorf("%+v", o)
	}
	seen := make([]model.ImportedInterface, maxInterfaces-maxStandIns+1)
	for i := range seen {
		seen[i].Name = fmt.Sprintf("Gi0/%d", i)
	}
	_, err = b.Change(b.ctx, audit.System, false, func(ctx context.Context, tx *Tx) error {
		_, err := tx.Observe(ctx, r.Id, "csv", seen)
		return err
	})
	b.wants(err, "not_possible")
}

// An entry that has expired says nothing. An edit of it begins anew, and is in force.
func TestAnEditOfAnExpiredEntry(t *testing.T) {
	b := newBench(t)
	b.site("S01")
	o, _, err := b.Organizations.Create(b.ctx, b.admin, apitypes.OrganizationInput{Code: "ops", Name: "Operations", Enabled: true}, false)
	must(t, err)
	b.entry(apitypes.RangeEntryInput{Prefix: "198.18.1.0/24", Site: "S01", Expires: time.Now().UTC().AddDate(0, 0, -3).Format(time.DateOnly)})
	p, err := b.Assign(b.ctx, b.admin, apitypes.Assign{Ranges: []string{"198.18.1.0/24"}, OrganizationId: &o.Id}, false)
	must(t, err)
	r := rangeOf(b.published(), "198.18.1.0/24")
	if r == nil || int64(r.Organization) != o.Id || r.Site != model.SiteUnknown || p.Summary != "1 range goes to Operations." {
		t.Errorf("%q, and the range is %+v", p.Summary, r)
	}
}

func TestAPartOfARangeIsTaken(t *testing.T) {
	b := newBench(t)
	b.entry(apitypes.RangeEntryInput{Prefix: "192.0.2.128/26"})
	_, _, err := b.Entries.Create(b.ctx, b.admin, apitypes.RangeEntryInput{Prefix: "192.0.2.0-192.0.2.199"}, false)
	b.wants(err, "taken")
	if !strings.Contains(err.Error(), "192.0.2.128/26") {
		t.Errorf("which part is taken? %v", err)
	}
}
