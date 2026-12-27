package settings

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/format"
)

// part is a table that a version goes back to. Each row that was ever there still is, so going back means to give the
// rows their old content, and to delete those that came later.
type part struct {
	table   string
	columns string // what goes back. Keys, revisions and what flo measured stay
	later   bool   // rows that came later go. Without it they stay
}

var parts = []part{
	{"region", "name, code, hirdir_id", true},
	{"site", "code, name, region_id, kind, latitude, longitude, hirdir_id, source", true},
	{"location", "name, site_id", false},
	{"organization", "code, name, parent_id", true},
	{"router", "state, name, address, site_id, location_id, position, interfaces_from, snmp_address, snmp_credential_id, hirdir_id, vakr_id, source, note", true},
	{"circuit", "name, carrier, interface_id, rate_in, rate_out, backup, internet, hirdir_id, source", true},
	{"label", "name, slug, note", true},
	{"traffic_group", "name, slug, note, list_order, includes, excludes", true},
	{"category", "name, slug, note, slot, list_order", true},
	{"tag", "name, slug, note, from_at, to_at", true},
	{"watch_range", "prefix, class, owner, reason, expires, source", true},
	{"provider", "added, left_out", false},
}

// interfaceFields are what a version keeps of an interface. Its name and its index are what the router said.
const interfaceFields = "role, class, description, speed, addresses"

const entryFields = "site, scope, class, organization, function, tags, overrule, expires, owner, reason, origin"

// snapshot packs the rows that a version was made from.
func (tx *Tx) snapshot(ctx context.Context) ([]byte, error) {
	queries := map[string]string{
		"label_range": "SELECT * FROM label_range",
		"interface":   "SELECT id, " + interfaceFields + " FROM interface WHERE deleted_at IS NULL",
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

// Restore goes back to a version: it makes a new one with the old address data, routers, roles of interfaces and
// definitions. What flo learned from routers since then stays, such as the name and the index of an interface. Accounts,
// dashboards, alerts and published servers stay.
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

// watchList reads the watched and threat ranges, for the audit.
func (tx *Tx) watchList(ctx context.Context) (map[int64]map[string]any, error) {
	rows, err := list[map[string]any](ctx, tx, "SELECT to_jsonb(q) FROM (SELECT id, prefix, class, owner, reason, expires, disabled_at IS NULL AS enabled FROM watch_range WHERE deleted_at IS NULL) q")
	all := make(map[int64]map[string]any, len(rows))
	for _, r := range rows {
		id := int64(r["id"].(float64)) // each number in JSON is one
		delete(r, "id")
		all[id] = r
	}
	return all, err
}

// noteWatched writes what the way back does to each watched and threat range: every change of this list is in the audit
// (D-26). It warns of those that go.
func (tx *Tx) noteWatched(ctx context.Context, before map[int64]map[string]any) error {
	after, err := tx.watchList(ctx)
	if err != nil {
		return err
	}
	ids := map[int64]bool{}
	for id := range before {
		ids[id] = true
	}
	for id := range after {
		ids[id] = true
	}
	var lost []string
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		was, is, action := before[id], after[id], audit.Changed
		name := fmt.Sprint(cmp.Or(was["prefix"], is["prefix"]))
		switch {
		case is == nil:
			action, lost = audit.Deleted, append(lost, name)
		case was == nil:
			action = audit.Created
		case reflect.DeepEqual(was, is):
			continue
		}
		b, a := audit.Diff(was, is)
		if err := audit.Write(ctx, tx, audit.Entry{Who: tx.Who, Action: action, Kind: "watch", ObjectID: strconv.FormatInt(id, 10), Name: name, Before: b, After: a}); err != nil {
			return err
		}
	}
	tx.warnNewer(lost, "watched or threat range")
	return nil
}

// warnNewer names what the way back takes away.
func (tx *Tx) warnNewer(names []string, word string) {
	if len(names) > 0 {
		tx.Warn("%s newer than this version: %s.", many(len(names), word+" goes, because it is", word+"s go, because they are"), refsOf(names))
	}
}

// warnGone names all that came later than the version, what matters most first. noteWatched does it for the watch list.
func (tx *Tx) warnGone(ctx context.Context, old map[string]json.RawMessage) error {
	// A sender that somebody hid is a row of the table router, without a name.
	for _, x := range []struct{ table, name, word string }{{"router", "name", "router"}, {"router", "address", "hidden sender"}, {"site", "code", "site"}, {"circuit", "name", "circuit"}, {"organization", "code", "organization"}, {"label", "name", "label"},
		{"tag", "name", "tag"}, {"category", "name", "application"}, {"traffic_group", "name", "group"}, {"region", "name", "region"}} {
		where := ""
		if x.table == "router" {
			where = fmt.Sprintf(" AND (name IS NULL) = %t", x.name != "name")
		}
		names, err := list[string](ctx, tx, "SELECT to_jsonb("+x.name+") FROM "+x.table+" t WHERE deleted_at IS NULL"+where+" AND NOT EXISTS (SELECT FROM jsonb_populate_recordset(NULL::"+x.table+", $1) o WHERE o.id = t.id)", old[x.table])
		if err != nil {
			return err
		}
		if tx.warnNewer(names, x.word); x.word == "router" && len(names) > 0 {
			tx.Warn("flo then takes no flows from %s any more.", many(len(names), "router", "routers"))
		}
	}
	return nil
}

func (tx *Tx) goBack(ctx context.Context, old map[string]json.RawMessage) error {
	watched, err := tx.watchList(ctx)
	if err != nil {
		return err
	}
	if err := tx.warnGone(ctx, old); err != nil {
		return err
	}
	returned, err := tx.returning(ctx, old["router"])
	if err != nil {
		return err
	}
	if err := tx.oneProvider(ctx, old["provider"]); err != nil {
		return err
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
	if err := tx.noteWatched(ctx, watched); err != nil {
		return err
	}
	if err := tx.settlePlaces(ctx); err != nil {
		return err
	}
	return tx.settleInterfaces(ctx, returned, old["interface"])
}

// oneProvider clears the way for a provider list that was deleted since, when a new one has its name: the old one takes
// over what the new one says. The groups and rules of the old version name the old one.
func (tx *Tx) oneProvider(ctx context.Context, old json.RawMessage) error {
	_, err := tx.Exec(ctx, `WITH newer AS (UPDATE provider n SET deleted_at = now(), updated_at = now(), updated_by = $2 FROM provider t JOIN jsonb_populate_recordset(NULL::provider, $1) o ON o.id = t.id
			WHERE n.slug = t.slug AND n.id <> t.id AND n.deleted_at IS NULL AND t.deleted_at IS NOT NULL RETURNING t.id, n.source_id, n.prefixes, n.fetched_at)
		UPDATE provider t SET source_id = newer.source_id, prefixes = newer.prefixes, fetched_at = newer.fetched_at FROM newer WHERE newer.id = t.id`, old, tx.Who.ID())
	return err
}

// returning brings back the interfaces that went with a router which comes back, and gives their IDs. It comes first: the
// row of the router still says when it went.
func (tx *Tx) returning(ctx context.Context, routers json.RawMessage) ([]int64, error) {
	rows, err := tx.Query(ctx, `UPDATE interface i SET deleted_at = NULL, updated_at = now(), updated_by = $2 FROM router r JOIN jsonb_populate_recordset(NULL::router, $1) o ON o.id = r.id
		WHERE i.router_id = r.id AND i.deleted_at = r.deleted_at RETURNING i.id::bigint`, routers, tx.Who.ID())
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, fmt.Errorf("the interfaces cannot go back: %w", err)
	}
	return ids, nil
}

// settlePlaces deals with what came later and stands on a site that is gone now. A location goes with its site, and a
// published server stays, without a site.
func (tx *Tx) settlePlaces(ctx context.Context) error {
	for _, x := range []struct{ kind, action, warning, sql string }{
		{"location", audit.Deleted, "These locations go with their site", "UPDATE location x SET deleted_at = now()"},
		{"published-server", audit.Changed, "These published servers have no site any more", "UPDATE published_server x SET site_id = NULL"},
	} {
		type row struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		}
		found, err := list[row](ctx, tx, x.sql+`, revision = x.revision + 1, updated_at = now(), updated_by = $1 FROM site s
			WHERE x.deleted_at IS NULL AND s.id = x.site_id AND s.deleted_at IS NOT NULL RETURNING jsonb_build_object('id', x.id, 'name', x.name)`, tx.Who.ID())
		if err != nil {
			return err
		}
		var names []string
		for _, r := range found {
			names = append(names, r.Name)
			if err := audit.Write(ctx, tx, audit.Entry{Who: tx.Who, Action: x.action, Kind: x.kind, ObjectID: strconv.FormatInt(r.ID, 10), Name: r.Name}); err != nil {
				return err
			}
		}
		if len(names) > 0 {
			tx.Warn("%s: %s.", x.warning, refsOf(names))
		}
	}
	names := func(field, table string) string {
		return "EXISTS (SELECT FROM " + table + " t WHERE t.deleted_at IS NOT NULL AND a.content->'" + field + "' @> to_jsonb(t.id))"
	}
	rules, err := list[string](ctx, tx, "SELECT to_jsonb(name) FROM alert_rule a WHERE deleted_at IS NULL AND ("+names("ranges", "watch_range")+" OR "+names("routers", "router")+" OR "+names("circuits", "circuit")+")")
	if err == nil && len(rules) > 0 {
		tx.Warn("These alert rules name something that is gone: %s.", refsOf(rules))
	}
	return err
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

// settleInterfaces makes the interfaces fit the routers that are there now, and then writes the history. returned are the
// interfaces that came back with their router.
func (tx *Tx) settleInterfaces(ctx context.Context, returned []int64, old json.RawMessage) error {
	if err := tx.warnRoles(ctx, old); err != nil {
		return err
	}
	// The role and the class are what a person says. The rest is a person's only where no router and no other tool says it.
	_, err := tx.Exec(ctx, `UPDATE interface i SET (`+interfaceFields+`) = ROW(`+prefixed("n", interfaceFields)+`), revision = i.revision + 1, updated_at = now(), updated_by = $2 FROM (
			SELECT x.id AS known, o.role, o.class, CASE WHEN c.csv THEN o.description ELSE x.description END AS description, CASE WHEN c.csv THEN o.speed ELSE x.speed END AS speed,
				CASE WHEN c.csv OR r.interfaces_from = 'router' THEN o.addresses ELSE x.addresses END AS addresses
			FROM jsonb_populate_recordset(NULL::interface, $1) o JOIN interface x ON x.id = o.id JOIN router r ON r.id = x.router_id CROSS JOIN LATERAL (SELECT r.interfaces_from = 'csv') c (csv)) n
		WHERE i.id = n.known AND (`+prefixed("i", interfaceFields)+`) IS DISTINCT FROM (`+prefixed("n", interfaceFields)+`)`, old, tx.Who.ID())
	if err != nil {
		return fmt.Errorf("the roles of the interfaces cannot go back: %w", err)
	}
	for _, sql := range []string{
		// What a router refers to may be gone since.
		"UPDATE router r SET snmp_credential_id = NULL WHERE EXISTS (SELECT FROM snmp_credential c WHERE c.id = r.snmp_credential_id AND c.deleted_at IS NOT NULL)",
		"UPDATE router r SET location_id = NULL WHERE EXISTS (SELECT FROM location l WHERE l.id = r.location_id AND l.deleted_at IS NOT NULL)",
		"UPDATE interface i SET deleted_at = now() WHERE deleted_at IS NULL AND EXISTS (SELECT FROM router r WHERE r.id = i.router_id AND r.deleted_at IS NOT NULL)",
		"UPDATE interface_index p SET valid = tstzrange(lower(p.valid), greatest(now(), lower(p.valid) + interval '1 ms')) FROM interface i WHERE i.id = p.interface_id AND i.deleted_at IS NOT NULL AND upper_inf(p.valid)",
	} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
	}
	// An interface that came back has the index that it had last, unless another one has it now.
	_, err = tx.Exec(ctx, `INSERT INTO interface_index (interface_id, router_id, index, valid)
			SELECT DISTINCT ON (l.router_id, l.index) l.interface_id, l.router_id, l.index, tstzrange(greatest(now(), l.ended), NULL) FROM (
				SELECT DISTINCT ON (p.interface_id) p.interface_id, p.router_id, p.index, upper(p.valid) AS ended, upper_inf(p.valid) AS open
				FROM interface_index p JOIN interface i ON i.id = p.interface_id AND i.deleted_at IS NULL AND i.id = ANY($1) ORDER BY p.interface_id, lower(p.valid) DESC) l
			WHERE NOT l.open AND NOT EXISTS (SELECT FROM interface_index o WHERE o.router_id = l.router_id AND o.index = l.index AND (upper_inf(o.valid) OR upper(o.valid) > greatest(now(), l.ended)))
			ORDER BY l.router_id, l.index, l.ended DESC`, returned)
	if err != nil {
		return err
	}
	for _, do := range tx.later {
		if err := do(ctx); err != nil {
			return err
		}
	}
	return nil
}

// warnRoles names the interfaces that get another role: without one, their traffic is in no total.
func (tx *Tx) warnRoles(ctx context.Context, old json.RawMessage) error {
	for _, x := range []struct{ role, one, more, then string }{
		{"= 'not-set'", "interface loses its role", "interfaces lose their roles", " New flows that come in there are in no total until someone sets a role again."},
		{"<> 'not-set'", "interface gets its older role back", "interfaces get their older roles back", ""},
	} {
		names, err := list[string](ctx, tx, `SELECT to_jsonb(r.name || ' ' || i.name) FROM interface i JOIN router r ON r.id = i.router_id AND r.deleted_at IS NULL
			JOIN jsonb_populate_recordset(NULL::interface, $1) o ON o.id = i.id AND o.role <> i.role AND o.role `+x.role+" WHERE i.deleted_at IS NULL", old)
		if err != nil {
			return err
		}
		if len(names) > 0 {
			tx.Warn("%s: %s.%s", many(len(names), x.one, x.more), refsOf(names), x.then)
		}
	}
	return nil
}

// refsOf turns the ranges of a comparison into words.
func refsOf(prefixes []string) string {
	slices.Sort(prefixes)
	return format.Some(prefixes, 3)
}
