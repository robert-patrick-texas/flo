package settings

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

func (s *Store) addresses() {
	s.Entries = s.entries()
	s.Watched = s.watch()
	s.EnterpriseServers = s.enterpriseServers()
	s.PublishedServers = s.publishedServers()
	s.Providers = s.providers()
	s.Sources = s.sources()
	s.Conflicts = s.conflicts()
}

// csvSource is the source that people and CSV files write to. It ranks first (D-08).
const csvSource = "(SELECT c.id FROM source c WHERE c.kind = 'csv' ORDER BY c.id LIMIT 1)"

func (s *Store) entries() *Set[apitypes.RangeEntryInput, apitypes.RangeEntry] {
	return &Set[apitypes.RangeEntryInput, apitypes.RangeEntry]{s: s, kind: "range", word: "range", op: "RangeEntry", table: "range_entry", publishes: true, hard: true,
		fields: `x.id, x.revision, x.created_at, x.updated_at, (SELECT a.name FROM account a WHERE a.id = x.updated_by) AS updated_by, x.prefix, x.site, x.scope, x.class, x.organization,
			x.function, x.tags, x.overrule, x.expires, x.reason, x.origin, ` + ref("source", "o.id", "o.name", "o.kind") + " AS source",
		from: "JOIN source o ON o.id = x.source_id", order: byAddress("x.prefix"),
		sorts: map[string]string{"prefix": "x.prefix", "source": natural("o.name"), "expires": "x.expires", "updated_by": natural("(SELECT a.name FROM account a WHERE a.id = x.updated_by)")},
		find:  "concat_ws(' ', x.prefix::text, x.site, x.organization, x.function, x.reason, x.tags::text)", around: "x.prefix && @range",
		filters: map[string]string{"source": "x.source_id = @source", "overrule": "(x.overrule IS NOT NULL) = @overrule",
			"site": "upper(x.site) = upper(@site)", "organization": "lower(x.organization) = lower(@organization)"},
		taken:   map[string]string{"range_entry_source_id_prefix_key": "prefix"},
		check:   checkEntry,
		columns: entryColumns,
		asked:   map[string]string{"source_id": csvSource},
		// A first and a last address can become several prefixes: this makes the others.
		after: func(ctx context.Context, tx *Tx, _ int64, old *apitypes.RangeEntry, in *apitypes.RangeEntryInput) error {
			_, rest, several := strings.Cut(in.Prefix, " ")
			if !several {
				return nil
			}
			if old != nil {
				return apitypes.NotPossible("This range becomes several prefixes.", "Give one prefix, and add the others.")
			}
			pieces := strings.Fields(in.Prefix)
			tx.sayFirst("%d ranges %s created, from %s to %s.", len(pieces), tx.tense("were"), pieces[0], pieces[len(pieces)-1])
			more := *in
			more.Prefix = rest
			_, _, err := s.Entries.add(ctx, tx, more, nil)
			return err
		},
		removes: func(_ context.Context, _ *Tx, _ int64, old *apitypes.RangeEntry) error { return ownEntry(old) },
	}
}

func ownEntry(old *apitypes.RangeEntry) error {
	if old.Source.Detail != "csv" {
		return conflict("supplied", "This range comes from "+old.Source.Name+".", "Change it there, or add an entry of your own for the same range: it wins.")
	}
	return nil
}

var scopes = []string{"", "none", "private", "registered-internal", "registered-no-nat", "firewall-nat", "internet"}

func checkEntry(ctx context.Context, tx *Tx, old *apitypes.RangeEntry, in *apitypes.RangeEntryInput) error {
	if old != nil {
		if err := ownEntry(old); err != nil {
			return err
		}
	}
	var m mistakes
	// The rest of a range that was cut comes back here as prefixes with a space between them.
	if parts := strings.Fields(in.Prefix); len(parts) > 1 && !strings.Contains(in.Prefix, "-") {
		in.Prefix = strings.Join(m.ranges("prefix", parts, maxPieces), " ")
	} else if p, err := ParseRange(in.Prefix); err != nil {
		m.add("prefix", "%s", err)
	} else {
		texts := make([]string, len(p))
		for i := range p {
			texts[i] = p[i].String()
		}
		in.Prefix = strings.Join(texts, " ")
	}
	if !slices.Contains(scopes, in.Scope) {
		m.add("scope", "%q is not one of %s", in.Scope, strings.Join(scopes[1:], ", "))
	}
	in.Class = m.class(in.Class)
	m.said(in)
	if in.Overrule == "no" {
		in.Overrule = ""
	}
	tx.warnExpired(in.Expires)
	if err := m.codes(ctx, tx, in); err != nil {
		return err
	}
	if err := m.problem(); err != nil || old != nil || !strings.Contains(in.Prefix, " ") {
		return err
	}
	return tx.freePieces(ctx, strings.Fields(in.Prefix))
}

// said checks what an entry says in words of its own.
func (m *mistakes) said(in *apitypes.RangeEntryInput) {
	m.line("function", &in.Function, 0)
	m.text("reason", &in.Reason, 0)
	m.date("expires", in.Expires)
	if len(in.Tags) > maxTags {
		m.add("tags", "has %d keys: %d at most", len(in.Tags), maxTags)
	}
	for _, k := range slices.Sorted(maps.Keys(in.Tags)) {
		if v := in.Tags[k]; strings.ContainsAny(k, ";=") || strings.Contains(v, ";") {
			m.add("tags", "has %q: a key holds no \";\" and no \"=\", and a value no \";\". In a CSV file they stand between the tags", k)
			break
		} else if strings.TrimSpace(k) == "" || len(k) > 64 || len(v) > 200 || !plain(k+v) {
			m.add("tags", "%.80q=%.80q: a key has 1 to 64 characters, a value 200 at most, and neither has control characters", k, v)
		}
	}
}

// WrongWords gives the mistakes in the words of an entry, for an import: PutEntries does not look at them.
func WrongWords(in apitypes.RangeEntryInput) ([]apitypes.FieldProblem, error) {
	var m mistakes
	if err := m.within(&in); err != nil && len(m) == 0 {
		return nil, err
	}
	if len(m) == 0 {
		m.said(&in)
	}
	return m, nil
}

// warnExpired says that a range has no effect any more.
func (tx *Tx) warnExpired(expires string) {
	if day, err := time.Parse(time.DateOnly, expires); err == nil && tx.s.Expired(day) {
		tx.Warn("A range whose last day is over has no effect. Look at the day in expires: it ends at midnight in %s.", tx.s.o.Zone)
	}
}

// freePieces refuses a range of addresses when one of its prefixes has an entry already, and says which one.
func (tx *Tx) freePieces(ctx context.Context, pieces []string) error {
	held, err := list[string](ctx, tx, "SELECT to_jsonb(prefix) FROM range_entry WHERE prefix = ANY($1::cidr[]) AND source_id = "+csvSource+" ORDER BY prefix", ranges.Prefixes(pieces...))
	if err != nil || len(held) == 0 {
		return err
	}
	return apitypes.Problem{Code: "taken", Status: http.StatusConflict, Title: "A part of this range has an entry already: " + refsOf(held) + ".", Next: "Change that entry, or give the other prefixes one by one.",
		Fields: []apitypes.FieldProblem{{Field: "prefix", Message: "is taken in part"}}}
}

const maxTags = 50

// codes checks the site and the organization, and writes them as they are stored.
func (m *mistakes) codes(ctx context.Context, tx *Tx, in *apitypes.RangeEntryInput) error {
	for _, x := range []struct {
		field, sql string
		code       *string
	}{
		{"site", "SELECT code FROM site WHERE upper(code) = upper($1) AND deleted_at IS NULL", &in.Site},
		{"organization", "SELECT code FROM organization WHERE lower(code) = lower($1) AND deleted_at IS NULL", &in.Organization},
	} {
		if *x.code == "" || *x.code == "none" {
			continue
		}
		err := tx.QueryRow(ctx, x.sql, *x.code).Scan(x.code)
		if errors.Is(err, pgx.ErrNoRows) {
			m.add(x.field, "%q is not the code of one", *x.code)
		} else if err != nil {
			return err
		}
	}
	return nil
}

// class checks the class of an entry. Watched and threat ranges have a list of their own, which read-only accounts do not see.
func (m *mistakes) class(text string) string {
	if text == "" || text == "none" {
		return text
	}
	var c model.Class
	if err := c.UnmarshalText([]byte(text)); err != nil {
		m.add("class", "%s", err)
	}
	if c.Restricted() {
		m.add("class", "watched and threat belong to the list of the page Security")
	}
	return c.String()
}

func entryColumns(in *apitypes.RangeEntryInput) map[string]any {
	first, _, _ := strings.Cut(in.Prefix, " ")
	var tags any
	if len(in.Tags) > 0 {
		tags = in.Tags
	}
	return map[string]any{"prefix": ranges.Prefixes(first)[0], "site": model.OrNil(in.Site), "scope": model.OrNil(in.Scope), "class": model.OrNil(in.Class),
		"organization": model.OrNil(in.Organization), "function": model.OrNil(in.Function), "tags": tags, "overrule": model.OrNil(string(in.Overrule)),
		"expires": model.OrNil(in.Expires), "reason": model.OrNil(in.Reason),
		"origin": nil} // a person changed it: see Entry.Origin
}

// EditEntry changes one field of the CSV entry of a prefix, and makes the entry when there is none. It is how an edit of
// one value counts as a CSV entry. edit gets the entry as it is.
func (tx *Tx) EditEntry(ctx context.Context, prefix string, edit func(*apitypes.RangeEntryInput)) error {
	var id int64
	var valid bool
	err := tx.QueryRow(ctx, "SELECT id, "+tx.s.notExpired()+" FROM range_entry WHERE prefix = $1::cidr AND source_id = "+csvSource, prefix).Scan(&id, &valid)
	if errors.Is(err, pgx.ErrNoRows) {
		in := apitypes.RangeEntryInput{Prefix: prefix}
		edit(&in)
		_, _, err = tx.s.Entries.CreateIn(ctx, tx, in)
		return err
	}
	if err != nil {
		return err
	}
	old, err := tx.s.Entries.one(ctx, tx, tx.Who.Viewer, id)
	if err != nil {
		return err
	}
	if !valid { // it says nothing any more. With its old date the edit would say nothing either
		old = &apitypes.RangeEntry{Prefix: old.Prefix}
	}
	in := apitypes.RangeEntryInput{Prefix: old.Prefix, Site: old.Site, Scope: old.Scope, Class: old.Class, Organization: old.Organization, Function: old.Function,
		Tags: old.Tags, Overrule: apitypes.RangeEntryInputOverrule(old.Overrule), Expires: old.Expires, Reason: old.Reason}
	edit(&in)
	_, err = tx.s.Entries.UpdateIn(ctx, tx, id, Newest, in)
	return err
}

// Assign gives ranges to an organization, or to none. It counts as a CSV entry.
func (s *Store) Assign(ctx context.Context, who audit.Actor, in apitypes.Assign, dry bool) (*Preview, error) {
	if err := Check(who.Viewer, "assignRanges"); err != nil {
		return nil, err
	}
	return s.Change(ctx, who, dry, func(ctx context.Context, tx *Tx) error {
		code, name := "none", "no organization"
		if in.OrganizationId != nil {
			err := tx.QueryRow(ctx, "SELECT code, name FROM organization WHERE id = $1 AND deleted_at IS NULL", *in.OrganizationId).Scan(&code, &name)
			if err != nil {
				return explain(err, "organization", nil)
			}
		}
		var m mistakes
		list := m.ranges("ranges", in.Ranges, 1000)
		if err := m.problem(); err != nil {
			return err
		}
		tx.Say("%s to %s.", many(len(list), "range goes", "ranges go"), name)
		for _, p := range list {
			if err := tx.EditEntry(ctx, p, func(e *apitypes.RangeEntryInput) { e.Organization = code }); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) conflicts() *Set[apitypes.ConflictChoice, apitypes.Conflict] {
	return &Set[apitypes.ConflictChoice, apitypes.Conflict]{s: s, kind: "conflict", op: "Conflict", table: "conflict", hard: true,
		fields: `x.id, x.kind, x.object, x.field, x.winner_source AS winner, x.winner_value, x.loser_source AS loser, x.loser_value, x.first_at, x.accepted_at IS NOT NULL AS accepted`, // only admins see them, so also what an overruling row masks
		order:  "concat_ws(' ', x.kind, x.object, x.field)", find: "concat_ws(' ', x.object, x.field, x.winner_value)",
		sorts: map[string]string{"object": natural("x.object"), "winner_value": natural("left(coalesce(x.winner_value, ''), " + longest + ")"),
			"loser_value": natural("left(coalesce(x.loser_value, ''), " + longest + ")"), "first_at": "x.first_at"},
		filters: map[string]string{"accepted": "(x.accepted_at IS NOT NULL) = @accepted"}}
}

// Settle keeps the value that won, or writes the other one as a CSV entry.
func (s *Store) Settle(ctx context.Context, who audit.Actor, id int64, use apitypes.ConflictChoiceUse) error {
	if err := Check(who.Viewer, "settleConflict"); err != nil {
		return err
	}
	_, err := s.Change(ctx, who, false, func(ctx context.Context, tx *Tx) error {
		c, err := s.Conflicts.one(ctx, tx, who.Viewer, id)
		if err != nil {
			return err
		}
		if use == "winner" {
			if _, err := tx.Exec(ctx, "UPDATE conflict SET accepted_at = now(), accepted_by = $2 WHERE id = $1", id, who.ID()); err != nil {
				return err
			}
			return audit.Write(ctx, tx, audit.Entry{Who: who, Action: audit.Changed, Kind: "conflict", ObjectID: c.Object, Name: c.Object + " " + c.Field, After: map[string]any{"kept": c.WinnerValue}})
		}
		if c.Kind != "range" {
			return apitypes.NotPossible("flo cannot change this value for you.", fmt.Sprintf("Change the %s %s on its own page.", c.Kind, c.Object))
		}
		return tx.EditEntry(ctx, c.Object, func(e *apitypes.RangeEntryInput) { setField(e, c.Field, c.LoserValue) })
	})
	return err
}

// tagField begins the name that a conflict has for an address tag, as internal/ranges writes it: "tag:owner".
const tagField = "tag:"

// setField writes one value of an entry by the name that a conflict has for it. "" was cleared on purpose.
func setField(e *apitypes.RangeEntryInput, field, value string) {
	if value == "" {
		value = "none"
	}
	switch key, tag := strings.CutPrefix(field, tagField); {
	case tag:
		e.Tags = maps.Clone(e.Tags)
		if e.Tags == nil {
			e.Tags = map[string]string{}
		}
		e.Tags[key] = value
	case field == "site":
		e.Site = value
	case field == "scope":
		e.Scope = value
	case field == "class":
		e.Class = value
	case field == "organization":
		e.Organization = value
	case field == "function":
		e.Function = value
	}
}
