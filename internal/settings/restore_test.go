package settings

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// changeAll changes, adds and deletes something of each kind.
func (b *bench) changeAll(one, two int64, r *apitypes.Router, e, gone *apitypes.RangeEntry, l *apitypes.Label, c *apitypes.Category) {
	b.t.Helper()
	t := b.t
	// The two sites change their names with each other.
	for _, x := range []struct {
		id       int64
		revision int64
		code     string
	}{{one, 1, "S9"}, {two, 1, "S01"}, {one, 2, "S02"}} {
		_, _, err := b.Sites.Update(b.ctx, b.admin, x.id, x.revision, apitypes.SiteInput{Code: x.code, Name: "Changed", Kind: "gateway", Enabled: true}, false)
		must(t, err)
	}
	e, err := b.Entries.Get(b.ctx, b.admin, e.Id)
	must(t, err)
	if e.Site != "S02" {
		t.Errorf("the entry names the site %s, and its code is S02 now", e.Site)
	}
	_, _, err = b.Entries.Update(b.ctx, b.admin, e.Id, e.Revision, apitypes.RangeEntryInput{Prefix: e.Prefix, Site: "none"}, false)
	must(t, err)
	gone, err = b.Entries.Get(b.ctx, b.admin, gone.Id)
	must(t, err)
	must(t, b.Entries.Delete(b.ctx, b.admin, gone.Id, gone.Revision))
	b.entry(apitypes.RangeEntryInput{Prefix: "198.18.3.0/24"})
	b.setRole("Te0/0/0", "wan")
	must(t, b.Labels.Delete(b.ctx, b.admin, l.Id, l.Revision))
	b.label("Contractors", "198.18.9.0/24")
	_, _, err = b.Categories.Update(b.ctx, b.admin, c.Id, c.Revision, apitypes.CategoryInput{Name: c.Name, Slot: c.Slot, Enabled: false, Rules: []apitypes.RuleTests{{Dscp: []int64{8}}}}, false)
	must(t, err)
	_, _, err = b.Watched.Create(b.ctx, b.operator, apitypes.WatchRangeInput{Prefix: "203.0.113.9/32", Class: "threat", Owner: "Security desk", Reason: "Ticket 1234", Enabled: true}, false)
	must(t, err)
	r2 := b.router("s02-wan-r01", "192.0.2.2", two)
	b.observe(r2.Id, "router", model.ImportedInterface{Name: "Te0/0/9", Index: 9})
	b.observe(r.Id, "router", model.ImportedInterface{Name: "Te0/0/1", Index: 2})
}

// Going back gives the settings as they were, but for the numbers of ranges, which are new, and what routers said since.
func TestBackToAVersion(t *testing.T) {
	b := newBench(t)
	one, two := b.site("S01"), b.site("S02")
	r := b.router("s01-wan-r01", "192.0.2.1", one)
	b.observe(r.Id, "router", model.ImportedInterface{Name: "Te0/0/0", Index: 1})
	b.setRole("Te0/0/0", "hosts")
	e := b.entry(apitypes.RangeEntryInput{Prefix: "198.18.1.0/24", Site: "S01"})
	gone := b.entry(apitypes.RangeEntryInput{Prefix: "198.18.2.0/24", Site: "S02"})
	l := b.label("Contractors", "198.18.1.128/26")
	c, err := b.Categories.Get(b.ctx, b.admin, 103)
	must(t, err)
	old := b.published()

	b.changeAll(one, two, r, e, gone, l, c)
	version := b.published().Version

	p, err := b.Restore(b.ctx, b.admin, old.Version, true)
	must(t, err)
	if len(p.Warnings) == 0 || b.published().Version != version {
		t.Errorf("the dry run says %q, and the version is %d", p.Warnings, b.published().Version)
	}
	p, err = b.Restore(b.ctx, b.admin, old.Version, false)
	must(t, err)
	now := b.published()
	if p.Version != now.Version || now.Version <= version {
		t.Errorf("version %d after %d", now.Version, version)
	}
	for name, lists := range map[string][2]any{"sites": {old.Sites, now.Sites}, "labels": {old.Labels, now.Labels}, "categories": {old.Categories, now.Categories},
		"groups": {old.Groups, now.Groups}, "routers": {old.Routers, now.Routers[:1]}, "interfaces": {old.Interfaces, now.Interfaces[:1]}} {
		if was, is := text(t, lists[0]), text(t, lists[1]); was != is {
			t.Errorf("the %s differ:\n%s\n%s", name, was, is)
		}
	}
	for _, want := range old.Ranges {
		got := rangeOf(now, want.Prefix.String())
		if got == nil || got.Site != want.Site || got.Label != want.Label || got.Class != want.Class {
			t.Errorf("%s is %+v, want %+v", want.Prefix, got, want)
		}
	}
	if rangeOf(now, "198.18.3.0/24") != nil || rangeOf(now, "203.0.113.9/32") != nil || rangeOf(now, "198.18.9.0/24") != nil {
		t.Error("a range that came later is still there")
	}
	if len(now.Routers) != 2 || !now.Routers[1].Retired {
		t.Errorf("the later router is %+v", now.Routers)
	}
	if b.roleOf("Te0/0/1") != model.RoleNotSet {
		t.Error("an interface that the router named since is gone")
	}
	saved, err := b.History(b.ctx, b.readOnly, "label", l.Id)
	must(t, err)
	if len(saved) != 2 || saved[0].Content["name"] != "Contractors" {
		t.Errorf("the history of the label is %+v", saved)
	}
	if n := b.count("SELECT restores FROM settings_version WHERE version = $1", now.Version); n != int(old.Version) {
		t.Errorf("the version says that it restores %d", n)
	}
}

func text(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	must(t, err)
	return string(raw)
}

// A router that was deleted by mistake comes back with its interfaces, their roles and their indexes: else its traffic
// would count no more, and nobody would see why.
func TestADeletedRouterComesBack(t *testing.T) {
	b := newBench(t)
	r := b.router("s01-wan-r01", "192.0.2.1", b.site("S01"))
	b.observe(r.Id, "router", model.ImportedInterface{Name: "Te0/0/0", Index: 1}, model.ImportedInterface{Name: "Te0/0/1", Index: 2})
	b.setRole("Te0/0/0", "hosts")
	good := b.published().Version
	must(t, b.Routers.Delete(b.ctx, b.admin, r.Id, r.Revision))
	_, err := b.Restore(b.ctx, b.admin, good, false)
	must(t, err)
	s, now := b.published(), time.Now().Add(time.Second)
	if len(s.Routers) != 1 || s.Routers[0].Retired || s.Routers[0].Name != "s01-wan-r01" || meant(s, r.Id, 1, now) != "Te0/0/0" || meant(s, r.Id, 2, now) != "Te0/0/1" || b.roleOf("Te0/0/0") != model.RoleHosts {
		t.Errorf("after the way back: %+v, %+v", s.Routers, s.Interfaces)
	}
	// And a second time, from a version that is itself a way back.
	r, err = b.Routers.Get(b.ctx, b.admin, r.Id)
	must(t, err)
	must(t, b.Routers.Delete(b.ctx, b.admin, r.Id, r.Revision))
	_, err = b.Restore(b.ctx, b.admin, s.Version, false)
	b.wants(err, "")
	if s = b.published(); meant(s, r.Id, 1, now.Add(time.Second)) != "Te0/0/0" {
		t.Errorf("the second time: %+v", s.Interfaces)
	}
}

// The way back takes roles away, and what comes in on an interface without one is in no total. The check says so.
func TestTheWayBackSaysWhichRolesGo(t *testing.T) {
	b := newBench(t)
	r := b.router("s01-wan-r01", "192.0.2.1", b.site("S01"))
	b.observe(r.Id, "router", model.ImportedInterface{Name: "Te0/0/0", Index: 1}, model.ImportedInterface{Name: "Te0/0/1", Index: 2}, model.ImportedInterface{Name: "Te0/0/2", Index: 3})
	b.setRole("Te0/0/2", "wan")
	old := b.published().Version
	b.setRole("Te0/0/0", "hosts")
	b.setRole("Te0/0/1", "hosts")
	b.setRole("Te0/0/2", "outside")
	want := []string{"2 interfaces lose their roles: s01-wan-r01 Te0/0/0, s01-wan-r01 Te0/0/1. New flows that come in there are in no total until someone sets a role again.",
		"1 interface gets its older role back: s01-wan-r01 Te0/0/2."}
	p, err := b.Restore(b.ctx, b.admin, old, true)
	must(t, err)
	if !slices.Equal(p.Warnings, want) {
		t.Errorf("the check says %q, want %q", p.Warnings, want)
	}
	_, err = b.Restore(b.ctx, b.admin, old, false)
	must(t, err)
	if b.roleOf("Te0/0/0") != model.RoleNotSet || b.roleOf("Te0/0/2") != model.RoleWAN {
		t.Error("the check was wrong")
	}
}

// A sender that somebody hid has no name. It must not close the way back to every version before that.
func TestTheWayBackWithAHiddenSender(t *testing.T) {
	b := newBench(t)
	b.site("S01")
	old := b.published().Version
	must(t, b.IgnoreSender(b.ctx, b.admin, apitypes.SenderAddress{Address: "192.0.2.99", Ignored: true}))
	p, err := b.Restore(b.ctx, b.admin, old, true)
	must(t, err)
	if want := []string{"1 hidden sender goes, because it is newer than this version: 192.0.2.99."}; !slices.Equal(p.Warnings, want) {
		t.Errorf("the check says %q, want %q", p.Warnings, want)
	}
	_, err = b.Restore(b.ctx, b.admin, old, false)
	must(t, err)
	if n := b.count("SELECT count(*) FROM router WHERE deleted_at IS NULL"); n != 0 {
		t.Errorf("%d senders are hidden", n)
	}
}

// The check before the way back names all that goes, and the routers first: without them flo collects nothing.
func TestTheWayBackSaysWhatGoes(t *testing.T) {
	b := newBench(t)
	first := b.site("S01")
	old := b.published().Version
	for _, r := range []string{"1", "2"} {
		b.router("s01-wan-r0"+r, "192.0.2."+r, first)
	}
	b.site("S02")
	b.label("Printers", "198.18.9.0/24")
	_, p, err := b.Tags.Create(b.ctx, b.operator, apitypes.TagInput{Name: "Case 17", Enabled: true, Rules: []apitypes.RuleTests{{Dscp: []int64{8}}}}, true)
	must(t, err)
	if p.Summary != "The tag Case 17 will be created." {
		t.Errorf("nothing is saved yet, and flo says %q", p.Summary)
	}
	_, p, err = b.Tags.Create(b.ctx, b.operator, apitypes.TagInput{Name: "Case 17", Enabled: true, Rules: []apitypes.RuleTests{{Dscp: []int64{8}}}}, false)
	must(t, err)
	if p.Summary != "The tag Case 17 was created." {
		t.Errorf("it is saved, and flo says %q", p.Summary)
	}
	p, err = b.Restore(b.ctx, b.admin, old, true)
	must(t, err)
	want := []string{"2 routers go, because they are newer than this version: s01-wan-r01, s01-wan-r02.", "flo then takes no flows from 2 routers any more.", "1 site goes, because it is newer than this version: S02.",
		"1 label goes, because it is newer than this version: Printers.", "1 tag goes, because it is newer than this version: Case 17."}
	if !slices.Equal(p.Warnings, want) {
		t.Errorf("the check says %q, want %q", p.Warnings, want)
	}
}
