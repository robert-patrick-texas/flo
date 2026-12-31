package settings

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// ServerWrite is all of a server as it shall be. Its entries are in their normal form.
type ServerWrite struct {
	ID             int64 // 0: a new one
	Name           string
	From, To       time.Time
	WasFrom, WasTo time.Time
	Source         string // of the server from now on, for PutServers
	Entries        []apitypes.ServerEntryInput
}

// ServerClash says that a server has the same as another one, in words.
type ServerClash struct {
	Server int64
	Text   string
}

// columns of ServerWrite for unnest.
type serverColumns struct {
	ids                                []int64
	from, to, wasFrom, wasTo           []*time.Time
	ofOwn, ofPublic                    []int64
	ownRange, inside, public           []string
	ownProtocol, protocol, port, outer []int64
	ports                              []string
	same                               []bool
	name                               []string
}

func columnsOf(list []ServerWrite) *serverColumns {
	c := new(serverColumns)
	for _, w := range list {
		c.ids = append(c.ids, w.ID)
		c.from, c.to = append(c.from, orNever(w.From)), append(c.to, orNever(w.To))
		c.wasFrom, c.wasTo = append(c.wasFrom, orNever(w.WasFrom)), append(c.wasTo, orNever(w.WasTo))
		for _, e := range w.Entries {
			if e.Public != "other" {
				c.ofOwn, c.ownRange, c.ownProtocol = append(c.ofOwn, w.ID), append(c.ownRange, serverRange(e.Range).String()), append(c.ownProtocol, e.Protocol)
				c.ports, c.same = append(c.ports, multirange(e.Ports)), append(c.same, e.Public == "same")
				continue
			}
			port := int64(0)
			if len(e.Ports) > 0 {
				port = e.Ports[0].From
			}
			c.ofPublic, c.name, c.protocol = append(c.ofPublic, w.ID), append(c.name, w.Name), append(c.protocol, e.Protocol)
			c.public, c.outer = append(c.public, e.PublicAddress), append(c.outer, e.PublicPort)
			c.inside, c.port = append(c.inside, e.Range), append(c.port, port)
		}
	}
	return c
}

// multirange writes ports as PostgreSQL reads them.
func multirange(ports []apitypes.PortSpan) string {
	var parts []string
	for _, p := range ports {
		parts = append(parts, fmt.Sprintf("[%d,%d]", p.From, p.To))
	}
	return "{" + strings.Join(parts, ",") + "}"
}

const (
	// theseServers are the ones that are written, w, with their old and new times. wanted are their entries with another address outside.
	theseServers = "unnest(@ids::integer[], @from::timestamptz[], @to::timestamptz[], @was_from::timestamptz[], @was_to::timestamptz[]) w (id, from_at, to_at, was_from, was_to)"
	wanted       = "unnest(@of_public::integer[], @name::text[], @protocol::smallint[], @public::inet[], @outer::integer[], @inside::inet[], @port::integer[]) n (server_id, name, protocol, public_address, public_port, server_address, server_port)"

	isWanted = "(n.server_id, n.protocol, n.public_address, n.public_port, n.server_address, n.server_port) = (p.server_id, p.protocol, p.public_address, p.public_port, p.server_address, p.server_port)"
	// inForm is server_part.shown, with the end that the server had.
	inForm = "p.deleted_at IS NULL AND (upper_inf(p.valid) OR upper(p.valid) > now() OR upper(p.valid) = w.was_to)"
	// samePublic says that o has a public port of the row before it.
	samePublic = "o.deleted_at IS NULL AND o.protocol = %[1]s.protocol AND o.public_address = %[1]s.public_address AND (o.public_port = %[1]s.public_port OR o.public_port = 0 OR %[1]s.public_port = 0)"
	touched    = "revision = p.revision + 1, updated_at = now(), updated_by = @who"
)

// writeServers writes the entries of servers whose rows are there. When it gives a clash, the change must be taken back.
func (tx *Tx) writeServers(ctx context.Context, list []ServerWrite) ([]ServerClash, error) {
	c := columnsOf(list)
	many := len(c.ofOwn)+len(c.ofPublic) > manyParts
	if err := tx.counted(ctx, many); err != nil {
		return nil, err
	}
	had, err := tx.typedParts(ctx)
	if err != nil {
		return nil, err
	}
	args := pgx.NamedArgs{"ids": c.ids, "from": c.from, "to": c.to, "was_from": c.wasFrom, "was_to": c.wasTo, "of_own": c.ofOwn, "range": c.ownRange, "own_protocol": c.ownProtocol, "ports": c.ports, "same": c.same,
		"of_public": c.ofPublic, "name": c.name, "protocol": c.protocol, "public": c.public, "outer": c.outer, "inside": c.inside, "port": c.port, "who": tx.Who.ID(), "source": tx.source()}
	for _, sql := range []string{
		"DELETE FROM server_entry WHERE server_id = ANY(@ids)",
		`INSERT INTO server_entry (server_id, range, protocol, ports, public) SELECT id, range, protocol, ports::int4multirange, same
			FROM unnest(@of_own::integer[], @range::cidr[], @own_protocol::smallint[], @ports::text[], @same::boolean[]) e (id, range, protocol, ports, same)`,
		// A public address that is not wanted any more ends now, and older flows keep it. One that ended with its server ends a moment before it: so it leaves
		// the form. One that has not begun yet goes.
		`UPDATE published_server p SET ` + touched + `, deleted_at = CASE WHEN lower(p.valid) >= now() THEN now() END,
				valid = CASE WHEN lower(p.valid) >= now() THEN p.valid WHEN upper(p.valid) <= now() THEN p.valid * tstzrange(NULL, upper(p.valid) - interval '1 microsecond') ELSE p.valid * tstzrange(NULL, now()) END
			FROM ` + theseServers + ` WHERE p.server_id = w.id AND ` + inForm + ` AND NOT EXISTS (SELECT FROM ` + wanted + ` WHERE ` + isWanted + `)`,
		// When the server has another begin or end now, its public addresses follow. One with a time of its own only gets shorter.
		`UPDATE published_server p SET ` + touched + `, deleted_at = CASE WHEN t.since >= t.until THEN now() END, valid = CASE WHEN t.since >= t.until THEN p.valid ELSE tstzrange(t.since, t.until) END
			FROM (SELECT p.id, CASE WHEN lower(p.valid) IS NOT DISTINCT FROM w.was_from THEN w.from_at ELSE greatest(lower(p.valid), w.from_at) END AS since,
					CASE WHEN upper(p.valid) IS NOT DISTINCT FROM w.was_to THEN w.to_at ELSE least(upper(p.valid), w.to_at) END AS until
				FROM published_server p JOIN ` + theseServers + ` ON p.server_id = w.id WHERE ` + inForm + ` AND (w.from_at, w.to_at) IS DISTINCT FROM (w.was_from, w.was_to)) t WHERE p.id = t.id`,
		// A server that goes on after its end can have the same public address twice: an import brought it again in between.
		`UPDATE published_server p SET ` + touched + `, deleted_at = now() FROM published_server n WHERE p.server_id = ANY(@ids) AND ` + isWanted + ` AND n.id < p.id AND n.valid && p.valid AND n.deleted_at IS NULL AND p.deleted_at IS NULL`,
		// A new one holds as long as its server, but it begins only where another server had that public address before.
		`INSERT INTO published_server (server_id, name, protocol, public_address, public_port, server_address, server_port, valid, source, created_by, updated_by)
			SELECT n.server_id, n.name, n.protocol, n.public_address, n.public_port, n.server_address, n.server_port,
				tstzrange(CASE WHEN o.ended < coalesce(w.to_at, 'infinity') THEN greatest(w.from_at, o.ended) ELSE w.from_at END, w.to_at), @source, @who, @who
			FROM ` + wanted + ` JOIN ` + theseServers + ` ON w.id = n.server_id CROSS JOIN LATERAL (SELECT max(upper(o.valid)) FROM published_server o WHERE ` + fmt.Sprintf(samePublic, "n") + ` AND upper(o.valid) <= now()) o (ended)
			WHERE NOT EXISTS (SELECT FROM published_server p WHERE ` + isWanted + ` AND p.deleted_at IS NULL AND (upper_inf(p.valid) OR upper(p.valid) > now() OR upper(p.valid) = w.to_at))`,
		// The name of a public address that a person typed is that of its server. An import knows its own by the name that it brought.
		"UPDATE published_server p SET name = s.name FROM server s WHERE s.id = p.server_id AND s.id = ANY(@ids) AND p.source = 'flo' AND p.name <> s.name AND p.deleted_at IS NULL",
	} {
		if _, err := tx.Exec(ctx, sql, args); err != nil {
			return nil, err
		}
	}
	if err := tx.counted(ctx, many); err != nil {
		return nil, err
	}
	if err := tx.tooManyServers(ctx, had); err != nil {
		return nil, err
	}
	return tx.serverClashes(ctx, c.ids)
}

// manyParts is from how many addresses on a change has PostgreSQL count the rows.
const manyParts = 200

// counted has PostgreSQL count the rows of the servers as they are in this change. It does so by itself too, at any moment, but then it does not see
// what this change has written: it takes the tables for empty, and compares each row with each other one. An import of 20,000 rows took more than 5
// minutes then, in place of a second. After this nobody else counts them before the change is done.
func (tx *Tx) counted(ctx context.Context, many bool) error {
	if !many {
		return nil
	}
	_, err := tx.Exec(ctx, "ANALYZE server, server_entry, published_server")
	return err
}

// serverClashes looks for what only one server can have: an address with its ports, and a public address with its port. Where the smaller range or
// the closer entry wins, there is no clash. An address that only an import publishes is none either, and neither is one that has ended: of older flows
// the rule decides. Else nobody could take an address from one of two servers, and nobody could have it afterward.
func (tx *Tx) serverClashes(ctx context.Context, ids []int64) ([]ServerClash, error) {
	type row struct {
		Server   int64               `json:"server"`
		Other    string              `json:"other"`
		Range    string              `json:"range"`
		Protocol int64               `json:"protocol"`
		Ports    []apitypes.PortSpan `json:"ports"`
		Public   string              `json:"public"`
		Self     bool                `json:"self"`
	}
	const ports = "(SELECT jsonb_agg(jsonb_build_object('from', lower(x), 'to', upper(x) - 1)) FROM unnest(%s) x)"
	rows, err := list[row](ctx, tx, `SELECT jsonb_build_object('server', p.server_id, 'other', s.name, 'range', e.range::text, 'protocol', p.protocol, 'ports', `+fmt.Sprintf(ports, "p.ports * e.ports")+`)
			FROM server_part p JOIN server_part e ON e.range = p.range AND e.protocol = p.protocol AND (e.ports && p.ports OR isempty(e.ports) AND isempty(p.ports)) AND NOT isempty(e.valid * p.valid * tstzrange(now(), NULL)) AND e.server_id <> p.server_id AND e.held
			JOIN server s ON s.id = e.server_id WHERE p.server_id = ANY($1) AND p.held LIMIT $2`, ids, maxMistakes)
	if err != nil {
		return nil, err
	}
	outside, err := list[row](ctx, tx, `SELECT jsonb_build_object('server', n.server_id, 'other', o.name, 'public', host(n.public_address), 'protocol', n.protocol, 'self', o.server_id IS NOT DISTINCT FROM n.server_id, 'ports', `+
		fmt.Sprintf(ports, "CASE WHEN greatest(n.public_port, o.public_port) = 0 THEN '{}' ELSE int4multirange(int4range(greatest(n.public_port, o.public_port), greatest(n.public_port, o.public_port), '[]')) END")+`)
			FROM published_server n JOIN published_server o ON `+fmt.Sprintf(samePublic, "n")+` AND o.valid && n.valid AND o.id <> n.id
			WHERE n.server_id = ANY($1) AND n.deleted_at IS NULL LIMIT $2`, ids, maxMistakes)
	var out []ServerClash
	for _, r := range append(rows, outside...) {
		text := "The server " + r.Other + " has the address " + PartText(apitypes.ServerEntryInput{Range: rangeText(serverRange(r.Range)), Protocol: r.Protocol, Ports: r.Ports}) + " at the same time."
		if r.Public != "" {
			at := "the public address " + PartText(apitypes.ServerEntryInput{Range: r.Public, Protocol: r.Protocol, Ports: r.Ports})
			if text = "The server " + r.Other + " has " + at + " at the same time."; r.Self {
				text = "Two entries have " + at + "."
			}
		}
		out = append(out, ServerClash{r.Server, text})
	}
	return out, err
}

// typed finds what people and files brought, in server and in server_part. What a firewall publishes is so, and nobody can refuse it.
const typed = "source IN ('flo', 'csv')"

func (tx *Tx) typedParts(ctx context.Context) (n int, err error) {
	err = tx.QueryRow(ctx, "SELECT count(*) FROM server_part WHERE shown AND "+typed).Scan(&n)
	return n, err
}

// tooManyServers refuses a change that brings more than flo takes. had is the number of entries before it. An update and a file of published servers can
// bring more than that: then a change that adds none is still right, or nobody could end a server any more.
func (tx *Tx) tooManyServers(ctx context.Context, had int) error {
	var servers, fresh int
	if err := tx.QueryRow(ctx, "SELECT count(*), count(*) FILTER (WHERE created_at = now()) FROM server WHERE "+typed).Scan(&servers, &fresh); err != nil {
		return err
	}
	parts, err := tx.typedParts(ctx)
	if err != nil || (servers <= maxServers || fresh == 0) && (parts <= maxServerParts || parts <= had) {
		return err
	}
	return apitypes.NotPossible(fmt.Sprintf("flo would have %s with %s addresses and ranges.", format.Plural(servers, "server"), format.Count(float64(parts))),
		fmt.Sprintf("It takes %s servers with %s addresses and ranges in all. Delete old ones, or name a range in place of single addresses.", format.Count(maxServers), format.Count(maxServerParts)))
}

// joinServer gives a public address to the server with its name, and makes that server when there is none. When it takes the place of one with the same
// name, it stays with the server of that one: somebody may have renamed it. The values of the address come with the question, and not from its row: an
// import asks this for thousands of rows, and PostgreSQL can take the table for empty in that time. It then joined each row with each other one.
func (tx *Tx) joinServer(ctx context.Context, published int64, in *apitypes.PublishedServerInput) error {
	var made *int64
	var id int64
	err := tx.QueryRow(ctx, `WITH before AS (SELECT server_id AS id FROM published_server WHERE upper(valid) = $6::timestamptz
				AND (protocol, public_address, public_port, name) = ($7::smallint, $8::inet, $9::integer, $2::text) AND server_id IS NOT NULL AND deleted_at IS NULL LIMIT 1),
			made AS (INSERT INTO server (name, slug, source, updated_by) SELECT $2::text, $3::text, $4::text, $5::bigint WHERE NOT EXISTS (SELECT FROM before) ON CONFLICT (slug) DO NOTHING RETURNING id),
			joined AS (UPDATE published_server SET server_id = coalesce((SELECT id FROM before), (SELECT id FROM made), (SELECT id FROM server WHERE slug = $3)) WHERE id = $1 RETURNING server_id)
			SELECT (SELECT id FROM made), server_id FROM joined`,
		published, in.Name, model.Slug(in.Name), tx.source(), tx.Who.ID(), orNever(in.From), in.Protocol, in.PublicAddress, in.PublicPort).Scan(&made, &id)
	if err != nil {
		return err
	}
	if tx.servers[id] = true; made == nil {
		return nil
	}
	return audit.Write(ctx, tx, audit.Entry{Who: tx.Who, Action: audit.Created, Kind: serverKind, ObjectID: strconv.FormatInt(id, 10), Name: in.Name})
}

// changesServer notes the server that a public address belongs to.
func (tx *Tx) changesServer(ctx context.Context, published int64) error {
	var id *int64
	err := tx.QueryRow(ctx, "SELECT server_id FROM published_server WHERE id = $1", published).Scan(&id)
	if id != nil {
		tx.servers[*id] = true
	}
	return err
}

// changedServers ends an import that changed public addresses. It makes each open form of their servers old: else somebody would save it, and end what
// the import brought. It does so once for each server, because an import can change thousands of addresses of one.
func (tx *Tx) changedServers(ctx context.Context) error {
	_, err := tx.Exec(ctx, "UPDATE server SET revision = revision + 1 WHERE id = ANY($1) AND created_at < now()", slices.Collect(maps.Keys(tx.servers)))
	if err != nil {
		return err
	}
	if err := tx.counted(ctx, len(tx.servers) > manyParts); err != nil {
		return err
	}
	return tx.bareServers(ctx)
}

// bareServers takes away each server that only a public address made, when it has none any more. One that something still uses stays, such as
// a server that a dashboard names, and so does one that a person made or changed, and one that a file of servers had and ended.
func (tx *Tx) bareServers(ctx context.Context) error {
	type row struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	t := tx.s.EnterpriseServers
	// An address that ended in this change ended after now(), which is when the change began. What uses a server takes long to find, so it comes last.
	bare, err := list[row](ctx, tx, `WITH s AS MATERIALIZED (SELECT id, name FROM server s WHERE source <> 'flo' AND to_at IS NULL AND NOT EXISTS (SELECT FROM server_entry e WHERE e.server_id = s.id)
			AND NOT EXISTS (SELECT FROM published_server p WHERE p.server_id = s.id AND p.deleted_at IS NULL AND (upper_inf(p.valid) OR upper(p.valid) > clock_timestamp())))
		SELECT jsonb_build_object('id', id, 'name', name) FROM s WHERE NOT EXISTS (`+strings.ReplaceAll(t.uses, "{id}", "s.id")+`) ORDER BY id`, t.args(tx.Who.Viewer))
	if err != nil {
		return err
	}
	for _, r := range bare {
		if _, err := tx.Exec(ctx, "DELETE FROM server WHERE id = $1", r.ID); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{Who: tx.Who, Action: audit.Deleted, Kind: serverKind, ObjectID: strconv.FormatInt(r.ID, 10), Name: r.Name}); err != nil {
			return err
		}
	}
	return nil
}

// PutServers writes the servers of a file in one go. The caller has put the entries into their normal form, each name once, and shown what changes. One
// that the file leaves out ends, at its new To: it keeps its number and its public addresses, so older flows keep its name. When PutServers gives a
// clash, the caller must take the change back.
func (tx *Tx) PutServers(ctx context.Context, file string, list []ServerWrite) ([]ServerClash, error) {
	var ids []int64
	var ends []*time.Time
	var sources, names, slugs []string
	ended := 0
	for _, w := range list {
		if w.ID == 0 {
			names, slugs = append(names, w.Name), append(slugs, model.Slug(w.Name))
			continue
		}
		ids, sources, ends = append(ids, w.ID), append(sources, w.Source), append(ends, orNever(w.To))
		if !w.To.IsZero() && !w.To.Equal(w.WasTo) {
			ended++
		}
	}
	_, err := tx.Exec(ctx, `UPDATE server s SET source = n.source, to_at = n.to_at, revision = revision + 1, updated_at = now(), updated_by = $4
		FROM unnest($1::bigint[], $2::text[], $3::timestamptz[]) n (id, source, to_at) WHERE s.id = n.id`, ids, sources, ends, tx.Who.ID())
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, "INSERT INTO server (name, slug, source, updated_by) SELECT n, s, $3, $4 FROM unnest($1::text[], $2::text[]) q (n, s) RETURNING slug, id::bigint", names, slugs, tx.source(), tx.Who.ID())
	if err != nil {
		return nil, err
	}
	made := map[string]int64{}
	var slug string
	var id int64
	if _, err := pgx.ForEachRow(rows, []any{&slug, &id}, func() error { made[slug] = id; return nil }); err != nil {
		return nil, explain(err, serverKind, map[string]string{"server_slug_key": "name"})
	}
	for i := range list {
		if list[i].ID == 0 {
			list[i].ID = made[model.Slug(list[i].Name)]
		}
	}
	clashes, err := tx.writeServers(ctx, list)
	if err != nil || len(clashes) > 0 {
		return clashes, err
	}
	tx.sayFirst("Servers: %s.", format.Changes(len(names), len(ids)-ended, ended))
	return nil, audit.Write(ctx, tx, audit.Entry{Who: tx.Who, Action: audit.Changed, Kind: serverKind, Name: file,
		After: map[string]any{"servers_added": len(names), "servers_changed": len(ids) - ended, "servers_removed": ended}})
}
