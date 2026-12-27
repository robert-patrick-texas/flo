package settings

import (
	"context"
	"net/netip"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Entry is what a file or a source says of one prefix, with the columns that no ranking needs.
type Entry struct {
	model.SourceRange
	Reason string
	// Origin is the file, or where the value began, such as "Infoblox by way of hirdir". An entry without it was made or
	// changed by a person: an import asks before it replaces one.
	Origin string
}

// MaxEntries is how many rows one import may have, and how many ranges a source (contract/openapi, POST /imports).
const MaxEntries = 200_000

// PutEntries writes the entries of a source in one go, and takes away those of the list remove. An entry that is the same
// stays as it is. The caller has checked the codes, and shown what changes.
func (tx *Tx) PutEntries(ctx context.Context, source int64, rows []Entry, remove []netip.Prefix) (added, changed, removed int, err error) {
	if len(rows) > MaxEntries {
		return 0, 0, 0, apitypes.NotPossible("The source has "+strconv.Itoa(len(rows))+" ranges, and flo takes "+strconv.Itoa(MaxEntries)+".", "Leave out what lies inside a larger range with the same facts.")
	}
	seen := make(map[netip.Prefix]bool, len(rows))
	for _, r := range rows {
		if seen[r.Prefix] {
			return 0, 0, 0, apitypes.NotPossible("The source has "+r.Prefix.String()+" twice.", "Keep one of the two.")
		}
		seen[r.Prefix] = true
	}
	var name string
	if err := tx.QueryRow(ctx, "SELECT name FROM source WHERE id = $1 AND deleted_at IS NULL", source).Scan(&name); err != nil {
		return 0, 0, 0, explain(err, "source", nil)
	}
	if _, err := tx.Exec(ctx, "CREATE TEMP TABLE IF NOT EXISTS incoming (LIKE range_entry) ON COMMIT DROP"); err != nil {
		return 0, 0, 0, err
	}
	for _, sql := range []string{"ALTER TABLE incoming ALTER id DROP NOT NULL, ALTER revision DROP NOT NULL, ALTER created_at DROP NOT NULL, ALTER updated_at DROP NOT NULL", "TRUNCATE incoming"} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return 0, 0, 0, err
		}
	}
	columns := []string{"source_id", "prefix", "site", "scope", "class", "organization", "function", "tags", "overrule", "expires", "reason", "origin"}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"incoming"}, columns, pgx.CopyFromSlice(len(rows), func(i int) ([]any, error) { return rows[i].row(source), nil })); err != nil {
		return 0, 0, 0, explain(err, "range", map[string]string{"range_entry_source_id_prefix_key": "prefix"})
	}
	const facts = "site, scope, class, organization, function, tags, overrule, expires, reason, origin"
	err = tx.QueryRow(ctx, `WITH put AS (INSERT INTO range_entry (source_id, prefix, `+facts+`, updated_by) SELECT source_id, prefix, `+facts+`, $1 FROM incoming
		ON CONFLICT (source_id, prefix) DO UPDATE SET (`+facts+`) = ROW(`+prefixed("EXCLUDED", facts)+`), revision = range_entry.revision + 1, updated_at = now(), updated_by = $1
		WHERE (`+prefixed("range_entry", facts)+`) IS DISTINCT FROM (`+prefixed("EXCLUDED", facts)+`) RETURNING revision = 1 AS fresh)
		SELECT count(*) FILTER (WHERE fresh), count(*) FILTER (WHERE NOT fresh) FROM put`, tx.Who.ID()).Scan(&added, &changed)
	if err != nil {
		return 0, 0, 0, explain(err, "range", nil)
	}
	tag, err := tx.Exec(ctx, "DELETE FROM range_entry WHERE source_id = $1 AND prefix = ANY($2::cidr[])", source, remove)
	if err != nil {
		return 0, 0, 0, err
	}
	removed = int(tag.RowsAffected())
	if added+changed+removed == 0 {
		return 0, 0, 0, nil
	}
	tx.publish = true
	tx.sayFirst("Ranges of %s: %s.", name, format.Changes(added, changed, removed))
	return added, changed, removed, audit.Write(ctx, tx, audit.Entry{Who: tx.Who, Action: audit.Changed, Kind: "source", ObjectID: strconv.FormatInt(source, 10), Name: name,
		After: map[string]any{"ranges_added": added, "ranges_changed": changed, "ranges_removed": removed}})
}

// row gives the values of the columns. nil is "not said", and an empty value the word none.
func (e *Entry) row(source int64) []any {
	word := func(s *string) *string {
		if s != nil && *s == "" {
			none := "none"
			return &none
		}
		return s
	}
	var scope, class *string
	if e.Scope != nil {
		text := "none"
		if *e.Scope != 0 && *e.Scope != model.ScopeNone {
			text = e.Scope.String()
		}
		scope = &text
	}
	if e.Class != nil {
		text := e.Class.ForReader().String() // watched and threat are in watch_range
		if text != "" || *e.Class == 0 {
			class = word(&text)
		}
	}
	var tags map[string]string
	if len(e.Tags) > 0 {
		tags = map[string]string{}
		for k, v := range e.Tags {
			tags[k] = *word(&v)
		}
	}
	var expires *time.Time
	if !e.Expires.IsZero() {
		expires = &e.Expires
	}
	overrule := model.OrNil(e.Overrule)
	return []any{source, e.Prefix, word(e.Site), scope, class, word(e.Organization), word(e.Function), tags, overrule, expires, model.OrNil(e.Reason), model.OrNil(e.Origin)}
}

// NoteRebuilt says from when on the stored summaries know a range by its number. flo-worker calls it after a rebuild.
func (s *Store) NoteRebuilt(ctx context.Context, number uint32, from time.Time) error {
	_, err := s.db.Exec(ctx, "UPDATE range_number SET rebuilt_from = $2 WHERE number = $1", int64(number), from)
	return err
}

// RebuiltFrom gives that time for each range that was rebuilt.
func (s *Store) RebuiltFrom(ctx context.Context) (map[uint32]time.Time, error) {
	rows, err := s.db.Query(ctx, "SELECT number, rebuilt_from FROM range_number WHERE rebuilt_from IS NOT NULL AND ended_at IS NULL")
	if err != nil {
		return nil, err
	}
	out := map[uint32]time.Time{}
	var number uint32
	var from time.Time
	_, err = pgx.ForEachRow(rows, []any{&number, &from}, func() error { out[number] = from.UTC(); return nil })
	return out, err
}
