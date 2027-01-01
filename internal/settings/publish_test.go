package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

func TestEachChangeIsPublished(t *testing.T) {
	b := newBench(t)
	id := b.site("S01")
	first := b.published()
	if len(first.Sites) != 1 || first.Sites[0].ID != uint32(id) || first.Version == 0 || first.PublishedAt.IsZero() {
		t.Fatalf("the published file has %+v", first)
	}
	b.entry(apitypes.RangeEntryInput{Prefix: "198.18.1.0/24", Site: "s01"})
	second := b.published()
	r := rangeOf(second, "198.18.1.0/24")
	if second.Version <= first.Version || r == nil || r.Site != uint32(id) || r.Number < model.FirstNumber || r.Since.Before(second.PublishedAt) {
		t.Fatalf("version %d after %d, range %+v", second.Version, first.Version, r)
	}
	if got := b.Current(); got.Version != second.Version || len(got.Ranges) != 1 {
		t.Errorf("this program uses version %d with %d ranges", got.Version, len(got.Ranges))
	}
	// A note is no matter of the collector: no new version. And the same content again is no change at all.
	l := b.label("Contractors", "198.18.1.128/26")
	version := b.published().Version
	in := apitypes.LabelInput{Name: l.Name, Ranges: l.Ranges, Note: "a note", Enabled: true}
	l2, p, err := b.Labels.Update(b.ctx, b.operator, l.Id, l.Revision, in, false)
	must(t, err)
	if p.Version != 0 || b.published().Version != version || l2.Revision != l.Revision+1 {
		t.Errorf("a note made version %d, and revision %d after %d", p.Version, l2.Revision, l.Revision)
	}
	l3, _, err := b.Labels.Update(b.ctx, b.operator, l.Id, l2.Revision, in, false)
	must(t, err)
	if l3.Revision != l2.Revision {
		t.Error("the same content made a new revision")
	}
}

// A number in a flow never means anything else than it did.
func TestNumbersOfRanges(t *testing.T) {
	b := newBench(t)
	b.site("S01")
	b.entry(apitypes.RangeEntryInput{Prefix: "198.18.0.0/16", Site: "S01"})
	e := b.entry(apitypes.RangeEntryInput{Prefix: "198.18.1.0/24", Function: "voice"})
	one := rangeOf(b.published(), "198.18.1.0/24").Number
	around := rangeOf(b.published(), "198.18.0.0/16").Number
	if p := rangeOf(b.published(), "198.18.1.0/24").Parent; p != around {
		t.Errorf("the parent is %d, want %d", p, around)
	}
	must(t, b.Entries.Delete(b.ctx, b.admin, e.Id, e.Revision))
	i := slices.IndexFunc(b.published().Ranges, func(r model.Range) bool { return r.Number == one })
	if i < 0 || b.published().Ranges[i].Ended == nil {
		t.Fatal("the range that ended is gone, and stored flows still carry its number")
	}
	b.entry(apitypes.RangeEntryInput{Prefix: "198.18.1.0/24", Function: "data"})
	if again := rangeOf(b.published(), "198.18.1.0/24").Number; again == one {
		t.Error("the prefix came back with its old number")
	}
	// After the longest summary is gone, nobody asks for the old number.
	_, err := b.db.Exec(b.ctx, "UPDATE range_number SET ended_at = now() - interval '101 days' WHERE number = $1", one)
	must(t, err)
	_, err = b.Republish(b.ctx)
	must(t, err)
	if slices.ContainsFunc(b.published().Ranges, func(r model.Range) bool { return r.Number == one }) {
		t.Error("an ended range stays for ever")
	}
}

func TestADryRunKeepsNothing(t *testing.T) {
	b := newBench(t)
	b.site("S01")
	b.site("S02")
	e := b.entry(apitypes.RangeEntryInput{Prefix: "198.18.1.0/24", Site: "S01"})
	version, audits := b.published().Version, b.count("SELECT count(*) FROM audit")
	number := rangeOf(b.published(), "198.18.1.0/24").Number
	_, p, err := b.Entries.Update(b.ctx, b.admin, e.Id, e.Revision, apitypes.RangeEntryInput{Prefix: "198.18.1.0/24", Site: "S02"}, true)
	must(t, err)
	if p.Summary != "The range 198.18.1.0/24 will be changed. 1 range moves to S02." || !slices.Equal(p.Ranges, []uint32{number}) || p.BytesDay != nil {
		t.Errorf("the effect is %q for the ranges %v", p.Summary, p.Ranges)
	}
	if b.published().Version != version || b.count("SELECT count(*) FROM audit") != audits || rangeOf(b.Current(), "198.18.1.0/24").Site != rangeOf(b.published(), "198.18.1.0/24").Site {
		t.Error("a dry run changed something")
	}
}

// Many people save at once: every change is kept, and the file is that of the newest version.
func TestPublishersNeverCross(t *testing.T) {
	b := newBench(t)
	const people = 20
	var all sync.WaitGroup
	for i := range people {
		all.Go(func() {
			_, _, err := b.Sites.Create(b.ctx, b.admin, apitypes.SiteInput{Code: fmt.Sprintf("S%02d", i), Name: "Example", Kind: "field", Enabled: true}, false)
			if err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	s := b.published()
	if len(s.Sites) != people || int(s.Version) != b.count("SELECT max(version) FROM settings_version") || b.Current().Version != s.Version {
		t.Errorf("version %d with %d sites, and this program uses %d", s.Version, len(s.Sites), b.Current().Version)
	}
	must(t, b.putFile(b.ctx, s.Version-1, []byte("{}"))) // the program that saved it was slow
	if b.published().Version != s.Version {
		t.Error("an older version took the place of a newer one")
	}
}

func TestAStopHalfWay(t *testing.T) {
	b := newBench(t)
	did, err := b.Finish(b.ctx)
	must(t, err)
	if did == "" || b.published().Version == 0 {
		t.Fatalf("a new installation has no settings file: %q", did)
	}
	b.site("S01")
	good := b.published()
	if did, err = b.Finish(b.ctx); err != nil || did != "" {
		t.Errorf("nothing to do, and it did %q, %v", did, err)
	}
	// The power went after the file and before the commit: the file has a version that nobody saved, with a site too many.
	half := *good
	half.Version += 3
	half.Sites = append(slices.Clone(good.Sites), model.Site{ID: 999, Code: "S99", Kind: model.FieldSite})
	must(t, model.WriteSettings(b.file(), &half))
	if did, err = b.Finish(b.ctx); err != nil || did == "" {
		t.Fatalf("%q, %v", did, err)
	}
	after := b.published()
	if after.Version <= half.Version || len(after.Sites) != 1 {
		t.Errorf("version %d with %d sites: the collector takes only one above %d", after.Version, len(after.Sites), half.Version)
	}
	// The file is lost, or an old one came back.
	for name, spoil := range map[string]func(){
		"lost": func() { must(t, os.Remove(b.file())) },
		"old":  func() { must(t, model.WriteSettings(b.file(), good)) },
		"cut":  func() { must(t, os.WriteFile(b.file(), []byte(`{"format":1,"ver`), 0o600)) },
	} {
		spoil()
		if did, err = b.Finish(b.ctx); err != nil || did == "" || b.published().Version != after.Version {
			t.Errorf("%s: %q, %v, version %d, want %d", name, did, err, b.published().Version, after.Version)
		}
	}
}

// Nothing is saved when the file cannot be written: else the collector would not know, and the page would say it does.
func TestNoFolderNoChange(t *testing.T) {
	b := newBench(t)
	b.site("S01")
	b.o.Directory += "/none"
	_, _, err := b.Sites.Create(b.ctx, b.admin, apitypes.SiteInput{Code: "S02", Name: "Example", Kind: "field", Enabled: true}, false)
	if err == nil || b.count("SELECT count(*) FROM site") != 1 || len(b.Current().Sites) != 1 {
		t.Errorf("the site was saved: %v", err)
	}
}

func TestAnotherProgramSeesTheNewestVersion(t *testing.T) {
	b := newBench(t)
	other := New(b.db, b.o)
	b.site("S01")
	must(t, other.Refresh(b.ctx))
	if other.Current().Version != b.Current().Version || len(other.Current().Sites) != 1 {
		t.Errorf("it uses version %d", other.Current().Version)
	}
}

func TestTheOldestVersionsLoseTheirContent(t *testing.T) {
	b := newBench(t)
	s, _, err := b.Regions.Create(b.ctx, b.admin, apitypes.RegionInput{Name: "West", Enabled: true}, false)
	must(t, err)
	for i := range versionsWhole + 3 {
		s, _, err = b.Regions.Update(b.ctx, b.admin, s.Id, s.Revision, apitypes.RegionInput{Name: fmt.Sprintf("West %d", i), Enabled: true}, false)
		must(t, err)
	}
	if n := b.count("SELECT count(*) FROM settings_version WHERE file IS NOT NULL AND source IS NOT NULL"); n != versionsWhole {
		t.Errorf("%d versions keep their content, want %d", n, versionsWhole)
	}
	v, err := b.Versions(b.ctx, b.admin, "", 10, b.Current().Version)
	must(t, err)
	if len(v.Items) != 10 || v.Next == "" || v.Total != versionsWhole+4 || !v.Items[0].Loaded || !v.Items[0].CanRestore || v.Items[0].By != b.admin.Name {
		t.Errorf("the list is %+v", v.Items[0])
	}
	_, err = b.Restore(b.ctx, b.admin, 1, false)
	b.wants(err, "not_possible")
	_, err = b.Restore(b.ctx, b.operator, 50, false)
	b.wants(err, "refused")
}

func TestAChangeSeesTheVersionOfAnotherProgram(t *testing.T) {
	b := newBench(t)
	other := New(b.db, b.o)
	b.site("S01")
	p, err := other.Change(b.ctx, audit.System, true, func(_ context.Context, tx *Tx) error { tx.Publish(); return nil })
	must(t, err)
	if len(p.Before.Sites) != 1 || p.Summary != "Nothing changes." {
		t.Errorf("the change began with %d sites: %q", len(p.Before.Sites), p.Summary)
	}
}

func TestExpiredRangesGo(t *testing.T) {
	b := newBench(t)
	day := func(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format(time.DateOnly) }
	b.entry(apitypes.RangeEntryInput{Prefix: "198.18.1.0/24", Function: "today", Expires: day(0)})
	e := b.entry(apitypes.RangeEntryInput{Prefix: "198.18.2.0/24", Function: "tomorrow", Expires: day(1)})
	if rangeOf(b.published(), "198.18.1.0/24") == nil {
		t.Error("a range is gone before its last day is over")
	}
	_, err := b.db.Exec(b.ctx, "UPDATE range_entry SET expires = $2 WHERE id = $1", e.Id, day(-1))
	must(t, err)
	p, err := b.Republish(b.ctx)
	must(t, err)
	if p.Version == 0 || rangeOf(b.published(), "198.18.2.0/24") != nil {
		t.Error("an expired range is still in force")
	}
	if p, err = b.Republish(b.ctx); err != nil || p.Version != 0 {
		t.Errorf("nothing changed, and version %d was made: %v", p.Version, err)
	}
}

// The file must be what model.Settings says it is, without a field that got lost on the way.
func TestTheFileIsTheVersion(t *testing.T) {
	b := newBench(t)
	b.site("S01")
	raw, err := stored(b.ctx, b.db, "file", b.Current().Version)
	must(t, err)
	file, err := os.ReadFile(b.file())
	must(t, err)
	if string(raw) != string(file) || !json.Valid(raw) {
		t.Error("the file differs from the stored version")
	}
}

// The database gives times in the zone of the connection. Two programs with other zones must make the same version.
func TestTheZoneOfTheConnectionDoesNotMatter(t *testing.T) {
	b := newBench(t)
	r := b.router("s01-wan-r01", "192.0.2.1", b.site("S01"))
	b.observe(r.Id, "router", model.ImportedInterface{Name: "Te0/0/0", Index: 1})
	config := b.db.Config()
	config.ConnConfig.RuntimeParams["timezone"] = "Asia/Kolkata"
	db, err := pgxpool.NewWithConfig(b.ctx, config)
	must(t, err)
	defer db.Close()
	far := New(db, b.o)
	p, err := far.Republish(b.ctx)
	must(t, err)
	if p.Version != 0 {
		t.Error("another zone made another version")
	}
	got, err := far.Routers.Get(b.ctx, b.admin, r.Id)
	must(t, err)
	if _, offset := got.CreatedAt.Zone(); offset != 0 || !strings.HasSuffix(text(t, got.CreatedAt), `Z"`) {
		t.Errorf("the answer has the time %v", got.CreatedAt)
	}
	raw, err := os.ReadFile(b.file())
	must(t, err)
	if strings.Contains(string(raw), "+05:30") || strings.Contains(string(raw), "-05:00") {
		t.Error("the published file has a time that is not UTC")
	}
	pool, err := Open(b.ctx, testdb.ReachPostgres(b.db), "flo-test")
	must(t, err)
	pool.Close()
}

// Groups that stand too deep in each other would stop the collector: the change that makes them is refused, also as a dry run.
func TestSettingsThatTheCollectorRefuses(t *testing.T) {
	b := newBench(t)
	inner := apitypes.GroupMembers{Prefixes: []string{"192.0.2.0/24"}}
	for n := 1; ; n++ {
		in := apitypes.GroupInput{Name: fmt.Sprintf("Level %d", n), Enabled: true, Includes: inner}
		if n > model.MaxGroupDepth {
			for _, dry := range []bool{true, false} {
				_, _, err := b.Groups.Create(b.ctx, b.admin, in, dry)
				b.wants(err, "not_possible")
			}
			return
		}
		g, _, err := b.Groups.Create(b.ctx, b.admin, in, false)
		must(t, err)
		inner = apitypes.GroupMembers{Groups: []int64{g.Id}}
	}
}

// A browser goes away after the file was written: the collector may have it, so the change is saved too.
func TestABrowserGoesAwayBeforeTheCommit(t *testing.T) {
	b := newBench(t)
	ctx, gone := context.WithCancel(b.ctx)
	p, err := b.Change(ctx, b.admin, false, func(ctx context.Context, tx *Tx) error {
		tx.published = func(context.Context, uint32) error { gone(); return nil }
		_, _, err := b.Regions.CreateIn(ctx, tx, apitypes.RegionInput{Name: "West", Enabled: true})
		return err
	})
	if err != nil || b.published().Version != p.Version || b.count("SELECT max(version) FROM settings_version") != int(p.Version) {
		t.Errorf("the file has version %d, and the change says %v", b.published().Version, err)
	}
}

// The last day of a range ends at midnight in the zone of flo. The two zones here are 26 hours apart, so at any time the day
// that has begun in the west is over in the east.
func TestTheLastDayEndsInTheZoneOfFlo(t *testing.T) {
	b := newBench(t)
	in := func(zone string) *Store {
		at, err := time.LoadLocation(zone)
		must(t, err)
		o := b.o
		o.Zone = at
		return New(b.db, o)
	}
	west, east := in("Etc/GMT+12"), in("Pacific/Kiritimati")
	last := west.today()
	entry := apitypes.RangeEntryInput{Prefix: "198.18.1.0/24", Function: "ends", Expires: last}
	watch := threat("203.0.113.7/32")
	watch.Expires = &last
	for s, warnings := range map[*Store]int{west: 0, east: 1} {
		_, p, err := s.Entries.Create(b.ctx, b.admin, entry, true)
		must(t, err)
		if len(p.Warnings) != warnings || warnings == 1 && !strings.Contains(p.Warnings[0], "midnight in Pacific/Kiritimati") {
			t.Errorf("%s: %q", s.o.Zone, p.Warnings)
		}
	}
	b.entry(entry)
	_, _, err := b.Watched.Create(b.ctx, b.operator, watch, false)
	must(t, err)
	for s, want := range map[*Store]int{west: 1, east: 0} {
		for _, address := range []string{"198.18.1.7", "203.0.113.7"} {
			said, err := s.Covering(b.ctx, netip.MustParseAddr(address))
			must(t, err)
			if len(said) != want {
				t.Errorf("%s: %d ranges hold %s, want %d", s.o.Zone, len(said), address, want)
			}
		}
	}
}
