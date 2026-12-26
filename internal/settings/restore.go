package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/audit"
)

// part is a table that a version goes back to. Each row that was ever there still is, so going back means to give the
// rows their old content, and to delete those that came later.
type part struct {
	table   string
	columns string // what goes back. Keys, revisions and what flo measured stay
	later   bool   // rows that came later go. Without it they stay: an interface that a router named since is a fact
}

var parts = []part{
	{"region", "name, code, hirdir_id", true},
	{"site", "code, name, region_id, kind, latitude, longitude, hirdir_id, source", true},
	{"organization", "code, name, parent_id", true},
	{"router", "state, name, address, site_id, location_id, position, interfaces_from, snmp_address, snmp_credential_id, hirdir_id, vakr_id, source, note", true},
	{"interface", "name, description, speed, role, class, addresses, source", false},
	{"circuit", "name, carrier, interface_id, rate_in, rate_out, backup, internet, hirdir_id, source", true},
	{"label", "name, slug, note", true},
	{"traffic_group", "name, slug, note, list_order, includes, excludes", true},
	{"category", "name, slug, note, slot, list_order", true},
	{"tag", "name, slug, note, from_at, to_at", true},
	{"watch_range", "prefix, class, owner, reason, expires, source", true},
	{"provider", "added, left_out", false},
}

const entryFields = "site, scope, class, organization, function, tags, overrule, expires, owner, reason, origin"

// snapshot packs the rows that a version was made from.
func (tx *Tx) snapshot(ctx context.Context) ([]byte, error) {
	queries := map[string]string{
		"label_range": "SELECT * FROM label_range",
		"range_entry": "SELECT source_id, prefix, " + entryFields + " FROM range_entry",
		"rule":        "SELECT number, place FROM rule WHERE ended_at IS NULL",
		"setting":     "SELECT name, value FROM setting WHERE name = '" + rankingName + "'",
	}
	for _, p := range parts {
		queries[p.table] = "SELECT id, disabled_at, disabled_by, " + p.columns + " FROM " + p.table + " WHERE deleted_at IS NULL"
	}
	all := map[string]json.RawMessage{}
	for table, sql := range queries {
		var raw []byte
		if err := tx.QueryRow(ctx, "SELECT coalesce(json_agg(json_strip_nulls(row_to_json(q))), '[]')::text FROM ("+sql+") q").Scan(&raw); err != nil {
			return nil, fmt.Errorf("the rows of %s cannot be kept: %w", table, err)
		}
		all[table] = raw
	}
	return json.Marshal(all)
}

// Restore goes back to a version: it makes a new one with the old address data, routers, interfaces and definitions. What
// flo learned from routers since then stays, such as the index of an interface. Accounts, dashboards and alerts stay.
func (s *Store) Restore(ctx context.Context, who audit.Actor, version uint32, dry bool) (*Preview, error) {
	if err := Check(who.Viewer, "restoreSettings"); err != nil {
		return nil, err
	}
	return s.Change(ctx, who, dry, func(ctx context.Context, tx *Tx) error {
		raw, err := stored(ctx, tx, "source", version)
		if err != nil {
			return err
		}
		var old map[string]json.RawMessage
		if err := json.Unmarshal(raw, &old); err != nil {
			return fmt.Errorf("the content of version %d is damaged: %w", version, err)
		}
		tx.Say("Back to version %d.", version)
		if err := tx.goBack(ctx, old); err != nil {
			return explain(err, "version", nil)
		}
		tx.publish, tx.restores = true, &version
		return audit.Write(ctx, tx, audit.Entry{Who: who, Action: audit.Changed, Kind: "settings", ObjectID: fmt.Sprint(version), Name: fmt.Sprintf("back to version %d", version)})
	})
}

func (tx *Tx) goBack(ctx context.Context, old map[string]json.RawMessage) error {
	var lost int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM watch_range w WHERE deleted_at IS NULL AND NOT EXISTS (SELECT FROM jsonb_populate_recordset(NULL::watch_range, $1) o WHERE o.id = w.id)", old["watch_range"]).Scan(&lost); err != nil {
		return err
	}
	if lost > 0 {
		tx.Warn("%d watched or threat ranges are newer than this version, and they go.", lost)
	}
	// First take away all that differs, so that two things can change names. Then write the old content.
	for _, p := range parts {
		if err := tx.takeAway(ctx, p, old[p.table]); err != nil {
			return err
		}
	}
	for _, p := range parts {
		if err := tx.bringBack(ctx, p, old[p.table]); err != nil {
			return err
		}
	}
	for _, x := range []struct{ table, sql string }{
		{"rule", `UPDATE rule r SET ended_at = CASE WHEN o.number IS NULL THEN now() END, place = coalesce(o.place, r.place)
			FROM rule r2 LEFT JOIN jsonb_populate_recordset(NULL::rule, $1) o ON o.number = r2.number WHERE r2.number = r.number AND (o.number IS NOT NULL OR r.ended_at IS NULL)`},
		{"label_range", "DELETE FROM label_range l WHERE NOT EXISTS (SELECT FROM jsonb_populate_recordset(NULL::label_range, $1) o WHERE (o.prefix, o.label_id) = (l.prefix, l.label_id))"},
		{"label_range", "INSERT INTO label_range (prefix, label_id) SELECT prefix, label_id FROM jsonb_populate_recordset(NULL::label_range, $1) ON CONFLICT DO NOTHING"},
		{"range_entry", "DELETE FROM range_entry e WHERE NOT EXISTS (SELECT FROM jsonb_populate_recordset(NULL::range_entry, $1) o WHERE (o.source_id, o.prefix) = (e.source_id, e.prefix))"},
		{"range_entry", `INSERT INTO range_entry (source_id, prefix, ` + entryFields + `) SELECT o.source_id, o.prefix, ` + prefixed("o", entryFields) + `
			FROM jsonb_populate_recordset(NULL::range_entry, $1) o JOIN source s ON s.id = o.source_id AND s.deleted_at IS NULL
			ON CONFLICT (source_id, prefix) DO UPDATE SET (` + entryFields + `) = ROW(` + prefixed("EXCLUDED", entryFields) + `), revision = range_entry.revision + 1, updated_at = now()
			WHERE (` + prefixed("range_entry", entryFields) + `) IS DISTINCT FROM (` + prefixed("EXCLUDED", entryFields) + `)`},
		{"setting", "DELETE FROM setting WHERE name = '" + rankingName + "' AND jsonb_array_length($1::jsonb) = 0"},
		{"setting", `INSERT INTO setting (name, value) SELECT name, value FROM jsonb_populate_recordset(NULL::setting, $1)
			ON CONFLICT (name) DO UPDATE SET value = EXCLUDED.value, revision = setting.revision + 1, updated_at = now() WHERE setting.value <> EXCLUDED.value`},
	} {
		if _, err := tx.Exec(ctx, x.sql, old[x.table]); err != nil {
			return fmt.Errorf("the rows of %s cannot go back: %w", x.table, err)
		}
	}
	return tx.settleInterfaces(ctx)
}

func prefixed(table, columns string) string {
	list := strings.Split(columns, ", ")
	for i := range list {
		list[i] = table + "." + list[i]
	}
	return strings.Join(list, ", ")
}

func (tx *Tx) takeAway(ctx context.Context, p part, old json.RawMessage) error {
	columns := "disabled_at, " + p.columns
	where := "NOT EXISTS (SELECT FROM jsonb_populate_recordset(NULL::" + p.table + ", $1) o WHERE o.id = t.id AND (" + prefixed("o", columns) + ") IS NOT DISTINCT FROM (" + prefixed("t", columns) + "))"
	if !p.later {
		where += " AND t.id IN (SELECT id FROM jsonb_populate_recordset(NULL::" + p.table + ", $1))"
	}
	_, err := tx.Exec(ctx, "UPDATE "+p.table+" t SET deleted_at = now(), revision = t.revision + 1, updated_at = now(), updated_by = $2 WHERE t.deleted_at IS NULL AND "+where, old, tx.Who.ID())
	if err != nil {
		return fmt.Errorf("the rows of %s cannot be taken away: %w", p.table, err)
	}
	return nil
}

func (tx *Tx) bringBack(ctx context.Context, p part, old json.RawMessage) error {
	columns := "disabled_at, disabled_by, " + p.columns
	rows, err := tx.Query(ctx, "UPDATE "+p.table+" t SET ("+columns+") = ROW("+prefixed("o", columns)+"), deleted_at = NULL, updated_at = now(), updated_by = $2 FROM jsonb_populate_recordset(NULL::"+p.table+", $1) o WHERE o.id = t.id AND t.deleted_at IS NOT NULL RETURNING t.id::bigint", old, tx.Who.ID())
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return fmt.Errorf("the rows of %s cannot go back: %w", p.table, err)
	}
	keep := map[string]func(context.Context, *Tx, int64) error{"organization": tx.s.Organizations.remember, "label": tx.s.Labels.remember, "traffic_group": tx.s.Groups.remember,
		"category": tx.s.Categories.remember, "tag": tx.s.Tags.remember, "watch_range": tx.s.Watched.remember}[p.table]
	if keep == nil {
		return nil
	}
	tx.later = append(tx.later, func(ctx context.Context) error {
		for _, id := range ids {
			if err := keep(ctx, tx, id); err != nil {
				return err
			}
		}
		return nil
	})
	return nil
}

// remember adds what a thing holds now to its history.
func (t *Set[In, Out]) remember(ctx context.Context, tx *Tx, id int64) error {
	out, err := t.one(ctx, tx, tx.Who.Viewer, id)
	if err != nil {
		return err
	}
	content, err := t.content(out)
	if err != nil {
		return err
	}
	return keepVersion(ctx, tx, t.kind, id, revisionOf(out), content)
}

// settleInterfaces makes the interfaces fit the routers that are there now, and then writes the history.
func (tx *Tx) settleInterfaces(ctx context.Context) error {
	for _, sql := range []string{
		// What a router refers to may be gone since.
		"UPDATE router r SET snmp_credential_id = NULL WHERE EXISTS (SELECT FROM snmp_credential c WHERE c.id = r.snmp_credential_id AND c.deleted_at IS NOT NULL)",
		"UPDATE router r SET location_id = NULL WHERE EXISTS (SELECT FROM location l WHERE l.id = r.location_id AND l.deleted_at IS NOT NULL)",
		"UPDATE interface i SET deleted_at = now() WHERE deleted_at IS NULL AND EXISTS (SELECT FROM router r WHERE r.id = i.router_id AND r.deleted_at IS NOT NULL)",
		"UPDATE interface_index p SET valid = tstzrange(lower(p.valid), greatest(now(), lower(p.valid) + interval '1 ms')) FROM interface i WHERE i.id = p.interface_id AND i.deleted_at IS NOT NULL AND upper_inf(p.valid)",
		// An interface that came back has the index that it had last, unless another one has it now.
		`INSERT INTO interface_index (interface_id, router_id, index, valid)
			SELECT DISTINCT ON (l.router_id, l.index) l.interface_id, l.router_id, l.index, tstzrange(greatest(now(), l.ended), NULL) FROM (
				SELECT DISTINCT ON (p.interface_id) p.interface_id, p.router_id, p.index, upper(p.valid) AS ended, upper_inf(p.valid) AS open
				FROM interface_index p JOIN interface i ON i.id = p.interface_id AND i.deleted_at IS NULL ORDER BY p.interface_id, lower(p.valid) DESC) l
			WHERE NOT l.open AND NOT EXISTS (SELECT FROM interface_index o WHERE o.router_id = l.router_id AND o.index = l.index AND (upper_inf(o.valid) OR upper(o.valid) > greatest(now(), l.ended)))
			ORDER BY l.router_id, l.index, l.ended DESC`,
	} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
	}
	for _, do := range tx.later {
		if err := do(ctx); err != nil {
			return err
		}
	}
	return nil
}

// refsOf turns the ranges of a comparison into words.
func refsOf(prefixes []string) string {
	slices.Sort(prefixes)
	if len(prefixes) > 3 {
		return strings.Join(prefixes[:3], ", ") + fmt.Sprintf(" and %d more", len(prefixes)-3)
	}
	return strings.Join(prefixes, ", ")
}
