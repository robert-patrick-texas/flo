package settings

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func (b *bench) put(source int64, rows []Entry, remove ...string) (added, changed, removed int, err error) {
	_, err = b.Change(b.ctx, audit.System, false, func(ctx context.Context, tx *Tx) (err error) {
		tx.Say("Import of ranges.csv.")
		added, changed, removed, err = tx.PutEntries(ctx, source, rows, prefixes(remove))
		return err
	})
	return added, changed, removed, err
}

func TestManyEntriesAtOnce(t *testing.T) {
	b := newBench(t)
	b.site("S01")
	src := b.source("infoblox", "Infoblox")
	site, none, class, scope := "S01", "", model.ClassExtranet, model.ScopePrivate
	row := func(prefix string) Entry {
		return Entry{SourceRange: model.SourceRange{Prefix: netip.MustParsePrefix(prefix), Site: &site, Organization: &none, Class: &class, Scope: &scope, Tags: map[string]string{"region": "west", "old": ""},
			Expires: time.Now().UTC().AddDate(1, 0, 0)}, Reason: "a reason", Origin: "ranges.csv"}
	}
	rows := []Entry{row("198.18.1.0/24"), row("198.18.2.0/24"), {SourceRange: model.SourceRange{Prefix: netip.MustParsePrefix("198.18.3.0/24")}}}
	if a, c, r, err := b.put(src.Id, rows); err != nil || a != 3 || c+r != 0 {
		t.Fatalf("%d added, %d changed, %d removed, %v", a, c, r, err)
	}
	version := b.published().Version
	if a, c, r, err := b.put(src.Id, rows); err != nil || a+c+r != 0 || b.published().Version != version {
		t.Errorf("the same file again: %d added, %d changed, %d removed, %v", a, c, r, err)
	}
	class = model.ClassInternal
	if a, c, r, err := b.put(src.Id, rows[:1], "198.18.3.0/24"); err != nil || a != 0 || c != 1 || r != 1 {
		t.Errorf("a change: %d added, %d changed, %d removed, %v", a, c, r, err)
	}
	back, err := b.Covering(b.ctx, netip.MustParseAddr("198.18.1.1"))
	must(t, err)
	if len(back) != 1 || *back[0].Site != "S01" || *back[0].Organization != "" || *back[0].Class != model.ClassInternal || back[0].Tags["old"] != "" || back[0].Tags["region"] != "west" || back[0].Function != nil || back[0].Rank != 1 {
		t.Errorf("it comes back as %+v", back)
	}
	_, _, _, err = b.put(src.Id, []Entry{rows[0], rows[0]})
	b.wants(err, "not_possible")
	_, _, _, err = b.put(999, rows)
	b.wants(err, "not_found")
	_, _, _, err = b.put(src.Id, make([]Entry, maxEntries+1))
	b.wants(err, "not_possible")
}

// An import asks before it replaces what a person changed. So flo must know which rows those are.
func TestWhoWroteARow(t *testing.T) {
	b := newBench(t)
	var csv int64
	must(t, b.db.QueryRow(b.ctx, "SELECT "+csvSource).Scan(&csv))
	_, _, _, err := b.put(csv, []Entry{{SourceRange: model.SourceRange{Prefix: netip.MustParsePrefix("198.18.1.0/24")}, Origin: "ranges.csv"}})
	must(t, err)
	origins := func() int { return b.count("SELECT count(*) FROM range_entry WHERE origin = 'ranges.csv'") }
	if origins() != 1 {
		t.Error("the entry does not say which file it came from")
	}
	page, err := b.Entries.List(b.ctx, b.admin, Filter{})
	must(t, err)
	_, _, err = b.Entries.Update(b.ctx, b.admin, page.Items[0].Id, 1, apitypes.RangeEntryInput{Prefix: "198.18.1.0/24", Function: "voice"}, false)
	must(t, err)
	if origins() != 0 {
		t.Error("a person changed the entry, and it still looks like that of the file")
	}
	in := apitypes.SiteInput{Code: "S01", Name: "Example", Kind: "field", Enabled: true}
	var id int64
	for i, source := range []string{"csv", "hirdir"} {
		_, err = b.Change(b.ctx, audit.System, false, func(ctx context.Context, tx *Tx) (err error) {
			tx.Source = source
			if i == 0 {
				id, _, err = b.Sites.CreateIn(ctx, tx, in)
				return err
			}
			in.Name = "From hirdir"
			if _, err = b.Sites.UpdateIn(ctx, tx, id, Newest, in); err != nil {
				return err
			}
			return tx.SetKey(ctx, "site", "hirdir", id, "0190d9a2-0000-7000-8000-000000000001")
		})
		must(t, err)
		s, err := b.Sites.Get(b.ctx, b.readOnly, id)
		must(t, err)
		if s.Source != source {
			t.Errorf("the site comes from %s, want %s", s.Source, source)
		}
		in.Name = "By hand"
		s, _, err = b.Sites.Update(b.ctx, b.admin, id, s.Revision, in, false)
		if source == "hirdir" {
			b.wants(err, "supplied")
		} else if err != nil || s.Source != "flo" {
			t.Errorf("after a change by hand: %+v, %v", s, err)
		}
	}
}

func TestShares(t *testing.T) {
	b := newBench(t)
	l := b.label("Contractors", "198.18.1.0/24")
	focus := apitypes.Focus{Search: "group:enterprise app:backup", Selection: []apitypes.Term{{Field: "near.label", Values: []string{"100"}}, {Field: "far.class", Values: []string{"threat"}}}, Time: apitypes.TimeRange{Last: "1h"}}
	made, err := b.CreateShare(b.ctx, b.operator, 0, apitypes.ShareInput{Page: "/explore", Focus: focus, Exact: false})
	must(t, err)
	if len(made.Code) != shareCode || made.Url != "/s/"+made.Code || len(made.Changed) != 0 || made.Hidden || made.By != b.operator.Name {
		t.Errorf("the link is %+v", made)
	}
	_, _, err = b.Labels.Update(b.ctx, b.operator, l.Id, 1, apitypes.LabelInput{Name: "Contractors", Enabled: true}, false)
	must(t, err)
	_, _, err = b.Groups.Update(b.ctx, b.operator, 100, 1, apitypes.GroupInput{Name: "Enterprise", Includes: apitypes.GroupMembers{Enterprise: true}, Note: "a note", Enabled: true}, false)
	must(t, err)
	got, err := b.OpenShare(b.ctx, b.operator, made.Code)
	must(t, err)
	if len(got.Changed) != 2 || got.Changed[0].Name != "Enterprise" || got.Changed[1].Name != "Contractors" {
		t.Errorf("what changed is %+v", got.Changed)
	}
	got, err = b.OpenShare(b.ctx, b.readOnly, made.Code)
	must(t, err)
	if !got.Hidden || len(got.Focus.Selection) != 0 {
		t.Errorf("a reader learns what is watched: %+v", got.Focus)
	}
	for search, want := range map[string]int{"group:internet-business": 1, `far.group:"Internet business"`: 1, "-group:enterprise,internet-business": 2, `"group:x"`: 0} {
		s, err := b.CreateShare(b.ctx, b.readOnly, 0, apitypes.ShareInput{Page: "/explore", Focus: apitypes.Focus{Search: search}})
		must(t, err)
		if n := b.count("SELECT count(*) FROM share, jsonb_object_keys(content->'versions') WHERE code = $1", s.Code); n != want {
			t.Errorf("%s names %d groups, want %d", search, n, want)
		}
	}
	_, err = b.CreateShare(b.ctx, b.readOnly, 0, apitypes.ShareInput{Page: "/explore", Options: map[string]any{"a": strings.Repeat("x", maxShare)}})
	b.wants(err, "invalid")
	_, err = b.OpenShare(b.ctx, b.readOnly, "nothing")
	b.wants(err, "not_found")
	for _, page := range []string{"https://example.com", "//example.com", "/x?y", "javascript:1", ""} {
		_, err = b.CreateShare(b.ctx, b.operator, 0, apitypes.ShareInput{Page: page, Focus: focus})
		b.wants(err, "invalid")
	}
}

func TestRebuiltRanges(t *testing.T) {
	b := newBench(t)
	b.entry(apitypes.RangeEntryInput{Prefix: "198.18.1.0/24"})
	n, at := rangeOf(b.published(), "198.18.1.0/24").Number, time.Now().UTC().Truncate(time.Second)
	must(t, b.NoteRebuilt(b.ctx, n, at))
	if m, err := b.RebuiltFrom(b.ctx); err != nil || !m[n].Equal(at) {
		t.Errorf("%v, %v", m, err)
	}
}

// PostgreSQL refuses at the very end, after the file is in its place. The person is told that nothing was saved, and the
// collector gets the right settings with a higher number.
func TestTheCommitFails(t *testing.T) {
	b := newBench(t)
	b.site("S01")
	_, err := b.db.Exec(b.ctx, `CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'made-up fault'; END $$;
		CREATE CONSTRAINT TRIGGER late AFTER INSERT ON site DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION refuse()`)
	must(t, err)
	_, _, err = b.Sites.Create(b.ctx, b.admin, apitypes.SiteInput{Code: "S02", Name: "Example", Kind: "field", Enabled: true}, false)
	if err == nil || len(b.Current().Sites) != 1 {
		t.Fatalf("the change that was not saved is in force: %v", err)
	}
	half := b.published()
	if len(half.Sites) != 2 {
		t.Fatal("this test no longer stops between the file and the commit")
	}
	_, err = b.Finish(b.ctx)
	must(t, err)
	if s := b.published(); len(s.Sites) != 1 || s.Version <= half.Version || b.Current().Version != s.Version {
		t.Errorf("version %d after %d, with %d sites", s.Version, half.Version, len(s.Sites))
	}
}
