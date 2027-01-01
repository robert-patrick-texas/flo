package settings

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
	"github.com/robert-patrick-texas/flo/internal/tunnels"
)

// A connection is a VPN, a zero trust service or a partner (docs/DECISIONS.md, D-81): a row of connection, with its tunnels in the table tunnel. Both
// are gone when somebody deletes it. Nothing that flo counts for the enterprise depends on them.

const connectionKind = "connection"

// MaxConnections is how many there are at most. POST /connections/compare answers for all of them, with up to three questions for each one. Those that it
// cannot ask in time are not measured.
const MaxConnections = 200

// usedByConnections gives the connections in which a condition on the row o, or on one of its tunnels t, names the thing {id}.
func usedByConnections(where string) string {
	return "SELECT DISTINCT " + ref(connectionKind, "o.id", "o.name", "NULL") + " FROM connection o LEFT JOIN tunnel t ON t.connection_id = o.id WHERE " + where
}

// ofSite are the ranges of the site s, each once.
const ofSite = `coalesce((SELECT jsonb_agg(r.prefix ORDER BY r.prefix) FROM (SELECT DISTINCT prefix FROM range_entry e WHERE upper(e.site) = upper(s.code) ORDER BY prefix LIMIT 50) r), '[]')`

var tunnelFields = `coalesce((SELECT jsonb_agg(jsonb_build_object('id', t.id, 'outside', (SELECT jsonb_agg(host(a) ORDER BY n) FROM unnest(t.outside) WITH ORDINALITY u (a, n)), 'other_end', to_jsonb(t.other_end), 'provider_id', t.provider_id,
	'provider', ` + ref("provider", "p.id", "p.name", "NULL") + `, 'ends_at_id', t.ends_at_id, 'ends_at', ` + ref("site", "e.id", "e.code", "e.name") + `, 'use', t.use, 'ports', to_jsonb(t.ports)) ORDER BY t.place)
	FROM tunnel t LEFT JOIN provider p ON p.id = t.provider_id LEFT JOIN site e ON e.id = t.ends_at_id WHERE t.connection_id = x.id), '[]')`

func (s *Store) connections() *Set[apitypes.ConnectionInput, apitypes.Connection] {
	return &Set[apitypes.ConnectionInput, apitypes.Connection]{s: s, kind: connectionKind, op: "Connection", table: "connection", publishes: true, hard: true, sourced: true,
		fields: `x.id, x.revision, x.name, x.kind, x.site_id, ` + refSite + ` AS site, to_jsonb(x.ranges) AS ranges, CASE WHEN x.site_id IS NULL THEN to_jsonb(x.ranges) ELSE ` + ofSite + ` END AS inside, x.hides,
			` + tunnelFields + ` AS tunnels, x.source, x.created_at, x.updated_at, (SELECT a.name FROM account a WHERE a.id = x.updated_by) AS updated_by`,
		from: joinSite, order: "x.name",
		find: `concat_ws(' ', x.name, s.code, s.name, array_to_string(x.ranges, ' '), (SELECT string_agg(concat_ws(' ', (SELECT string_agg(host(a), ' ') FROM unnest(t.outside) a), array_to_string(t.other_end, ' '), e.code), ' ')
			FROM tunnel t LEFT JOIN site e ON e.id = t.ends_at_id WHERE t.connection_id = x.id))`,
		filters: map[string]string{"kind": "x.kind = @kind"},
		taken:   map[string]string{"connection_name_key": "name"},
		check: func(ctx context.Context, tx *Tx, _ *apitypes.Connection, in *apitypes.ConnectionInput) error {
			var m mistakes
			m.connection(in)
			if len(m) == 0 {
				if err := m.connectionFits(ctx, tx, in); err != nil {
					return err
				}
			}
			return m.problem()
		},
		columns: func(in *apitypes.ConnectionInput) map[string]any {
			return map[string]any{"name": in.Name, "kind": string(in.Kind), "site_id": in.SiteId, "ranges": ranges.Prefixes(in.Ranges...), "hides": in.Hides}
		},
		after: func(ctx context.Context, tx *Tx, id int64, _ *apitypes.Connection, in *apitypes.ConnectionInput) error {
			if err := tx.putTunnels(ctx, id, in.Tunnels); err != nil {
				return err
			}
			clash, err := tx.connectionClash(ctx, []int64{id})
			if err != nil || clash == nil {
				return err
			}
			return apitypes.Problem{Code: "taken", Status: 409, Title: clash.Text, Next: clash.Next, Fields: []apitypes.FieldProblem{{Field: clash.Field, Message: clash.Text}}}
		},
	}
}

// ConnectionInput brings a connection into its normal form, for an import, and says what is wrong with it by itself. ConnectionFits says the rest.
func ConnectionInput(in *apitypes.ConnectionInput) []apitypes.FieldProblem {
	var m mistakes
	if m.connection(in); len(m) == 0 {
		_ = m.within(in) // m has what it finds
	}
	return m
}

// ConnectionFits says what is wrong with a connection beside the settings that are there: a site that does not exist, or an address that is inside.
func (tx *Tx) ConnectionFits(ctx context.Context, in *apitypes.ConnectionInput) ([]apitypes.FieldProblem, error) {
	var m mistakes
	err := m.connectionFits(ctx, tx, in)
	return m, err
}

func (m *mistakes) connection(in *apitypes.ConnectionInput) {
	m.line("name", &in.Name, 1)
	in.Ranges = m.ranges("ranges", in.Ranges, 50)
	switch {
	case in.SiteId != nil && len(in.Ranges) > 0:
		m.add("ranges", "and a site do not go together: give one of the two")
	case in.SiteId == nil && len(in.Ranges) == 0:
		m.add("site_id", "is missing: say what comes out inside, with a site or with ranges")
	case in.Kind == model.ConnectionPartner && in.SiteId != nil:
		m.add("site_id", "is for people of ours. Give the addresses of the partner as ranges")
	}
	if len(in.Tunnels) == 0 {
		m.add("tunnels", "is missing: give one tunnel at least")
	}
	seen := map[int64]bool{}
	for i := range in.Tunnels {
		t := &in.Tunnels[i]
		if t.Id != 0 && seen[t.Id] {
			m.add(fmt.Sprintf("tunnels.%d.id", i), "is there twice")
		}
		seen[t.Id] = true
		m.tunnel(fmt.Sprintf("tunnels.%d.", i), t)
	}
}

func (m *mistakes) tunnel(at string, t *apitypes.TunnelInput) {
	var addresses []string
	for i, text := range t.Outside {
		a, err := netip.ParseAddr(strings.TrimSpace(text))
		if err != nil || a.Zone() != "" {
			m.add(fmt.Sprintf("%soutside.%d", at, i), "%q is not an address, such as 203.0.113.90", text)
			continue
		}
		addresses = append(addresses, a.Unmap().String())
	}
	if t.Outside = once(addresses); len(t.Outside) == 0 {
		m.add(at+"outside", "is missing: give the address of the gateway, as the Internet sees it")
	}
	if t.OtherEnd = m.ranges(at+"other_end", t.OtherEnd, 50); len(t.OtherEnd) == 0 {
		t.OtherEnd = nil
	}
	var ports []string
	for i, text := range t.Ports {
		var p tunnels.Port
		if err := p.UnmarshalText([]byte(strings.TrimSpace(text))); err != nil {
			m.add(fmt.Sprintf("%sports.%d", at, i), "%s", err)
		} else {
			ports = append(ports, p.String())
		}
	}
	t.Ports = once(ports)
}

func (m *mistakes) connectionFits(ctx context.Context, tx *Tx, in *apitypes.ConnectionInput) error {
	if err := m.exists(ctx, tx, "site_id", "site", "site", in.SiteId); err != nil {
		return err
	}
	for i, t := range in.Tunnels {
		at := fmt.Sprintf("tunnels.%d.", i)
		if err := errors.Join(m.exists(ctx, tx, at+"ends_at_id", "site", "site", t.EndsAtId), m.exists(ctx, tx, at+"provider_id", "provider", "provider list", t.ProviderId)); err != nil {
			return err
		}
	}
	if len(*m) > 0 {
		return nil
	}
	if in.SiteId != nil {
		var code string
		var behind bool
		if err := tx.QueryRow(ctx, "SELECT code, EXISTS (SELECT FROM site_gateway g WHERE g.site_id = site.id) FROM site WHERE id = $1", *in.SiteId).Scan(&code, &behind); err != nil {
			return err
		}
		if !behind {
			m.add("site_id", "names %s, which lies behind no firewall. Say at that site by which firewall its people come in", code)
		}
	}
	m.sides(tx.s.Current(), in)
	return nil
}

// sides holds the outside of a connection to be outside, and the inside of a partner to be none of ours.
func (m *mistakes) sides(now *model.Settings, in *apitypes.ConnectionInput) {
	table := ranges.TableOf(now)
	inside := ranges.Prefixes(in.Ranges...)
	for i, t := range in.Tunnels {
		for j, text := range t.Outside {
			a := netip.MustParseAddr(text) // in its normal form
			// A registered address that passes the firewall as it is can be a gateway: the Internet sees it.
			if scope := table.Find(a).Scope; scope.Enterprise() && scope != model.ScopeRegisteredRaw || slices.ContainsFunc(inside, func(p netip.Prefix) bool { return p.Contains(a) }) {
				m.add(fmt.Sprintf("tunnels.%d.outside.%d", i, j), "%s is an address inside. Give the one that the Internet sees", a)
			}
		}
	}
	if in.Kind != model.ConnectionPartner {
		if in.Kind == model.ConnectionVPN {
			m.pool(now, table, inside)
		}
		return
	}
	for i, p := range inside {
		own := ""
		for _, r := range now.Ranges {
			if r.Ended == nil && r.Scope.Enterprise() && ranges.Holds(p, r.Prefix) {
				own = r.Prefix.String()
				break
			}
		}
		switch {
		case own != "":
			m.add(fmt.Sprintf("ranges.%d", i), "%s holds %s, which is ours. A partner has addresses that nobody here has", p, own)
		case table.Find(p.Addr()).Scope.Enterprise():
			m.add(fmt.Sprintf("ranges.%d", i), "%s counts as ours. Is it the partner's? Then first give that range the class extranet and the scope internet", p)
		}
	}
}

// pool holds the ranges of people on a VPN to be at a site behind a firewall. What a range of ours sends counts nowhere else as it comes in there, so the
// inside would be nothing.
func (m *mistakes) pool(now *model.Settings, table *ranges.Table, inside []netip.Prefix) {
	for i, p := range inside {
		facts, at := table.Find(p.Addr()), fmt.Sprintf("ranges.%d", i)
		home := slices.IndexFunc(now.Sites, func(s model.Site) bool { return s.ID == facts.Site })
		switch {
		case !facts.Scope.Enterprise():
		case home < 0:
			m.add(at, "%s belongs to no site, so it counts nowhere. Give it a site that lies behind the firewall", rangeText(p))
		case len(now.Sites[home].Gateways) == 0:
			m.add(at, "%s is at %s, which lies behind no firewall. Say at that site by which firewall its people come in", rangeText(p), now.Sites[home].Code)
		}
	}
}

// tunnelColumns are the tunnels of one connection for unnest. PostgreSQL has no array of arrays with different lengths, so those are text.
func tunnelColumns(id int64, list []apitypes.TunnelInput) pgx.NamedArgs {
	var ids, places []int64
	var ends, providers []*int64
	var outside, other, uses, ports []string
	for i, t := range list {
		ids, places = append(ids, t.Id), append(places, int64(i+1))
		ends, providers, uses = append(ends, t.EndsAtId), append(providers, t.ProviderId), append(uses, string(t.Use))
		outside, other, ports = append(outside, array(t.Outside)), append(other, array(t.OtherEnd)), append(ports, array(t.Ports))
	}
	return pgx.NamedArgs{"connection": id, "ids": ids, "places": places, "ends": ends, "providers": providers, "outside": outside, "other": other, "uses": uses, "ports": ports}
}

// array writes addresses, ranges and ports as PostgreSQL reads them: none of them has a character that needs quotes.
func array(list []string) string { return "{" + strings.Join(list, ",") + "}" }

const theseTunnels = `unnest(@ids::integer[], @places::integer[], @outside::text[], @other::text[], @providers::integer[], @ends::integer[], @uses::text[], @ports::text[]) n (id, place, outside, other_end, provider_id, ends_at_id, use, ports)`

// putTunnels makes the tunnels of a connection those of the list. One with its number stays that one, so its past stays its own.
func (tx *Tx) putTunnels(ctx context.Context, id int64, list []apitypes.TunnelInput) error {
	args := tunnelColumns(id, list)
	if _, err := tx.Exec(ctx, "DELETE FROM tunnel WHERE connection_id = @connection AND id <> ALL(@ids)", args); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE tunnel t SET place = n.place, outside = n.outside::inet[], other_end = n.other_end::cidr[], provider_id = n.provider_id, ends_at_id = n.ends_at_id, use = n.use, ports = n.ports::text[]
		FROM `+theseTunnels+` WHERE t.id = n.id AND t.connection_id = @connection`, args)
	if err != nil {
		return err
	}
	known := 0
	for _, t := range list {
		if t.Id != 0 {
			known++
		}
	}
	if int(tag.RowsAffected()) != known {
		return apitypes.NotPossible("The connection has no tunnel with one of these numbers.", "Open the connection again and repeat your change.")
	}
	_, err = tx.Exec(ctx, `INSERT INTO tunnel (connection_id, place, outside, other_end, provider_id, ends_at_id, use, ports)
		SELECT @connection, place, outside::inet[], other_end::cidr[], provider_id, ends_at_id, use, ports::text[] FROM `+theseTunnels+` WHERE id = 0 ORDER BY place`, args)
	return err
}

// ConnectionClash says in words that a connection would take what another one has. Connection is one that somebody changes, and Field is where it does so.
type ConnectionClash struct {
	Connection        int64
	Field, Text, Next string
}

// sameInside looks for two connections with the same inside. Each would show all of it, beside its own part of the outside, and seem to miss the rest.
func sameInside(all []model.Connection, of []int64) *ConnectionClash {
	for i := range all {
		for j := range i {
			mine, other := &all[i], &all[j]
			if !slices.Contains(of, int64(mine.ID)) {
				mine, other = other, mine
			}
			field := "site_id"
			if mine.Site == 0 {
				field = "ranges"
			}
			overlaps := slices.ContainsFunc(mine.Ranges, func(p netip.Prefix) bool { return slices.ContainsFunc(other.Ranges, p.Overlaps) })
			if slices.Contains(of, int64(mine.ID)) && (mine.Site != 0 && mine.Site == other.Site || overlaps) {
				return &ConnectionClash{int64(mine.ID), field, other.Name + " already has the same inside.", "Add the gateway to " + other.Name + ", as one more tunnel."}
			}
		}
	}
	return nil
}

// connectionClash looks for two connections with the same inside, and for two tunnels that would take the same flow records. nil: there are none. of are the
// connections that somebody changes.
func (tx *Tx) connectionClash(ctx context.Context, of []int64) (*ConnectionClash, error) {
	n := &model.Settings{Providers: tx.s.Current().Providers}
	if err := tx.connected(ctx, n); err != nil {
		return nil, err
	}
	if len(n.Connections) > MaxConnections {
		return nil, apitypes.NotPossible(fmt.Sprintf("flo would have %d VPNs and partners.", len(n.Connections)), fmt.Sprintf("It takes %s in all. Delete old ones first.", format.Count(MaxConnections)))
	}
	if same := sameInside(n.Connections, of); same != nil {
		return same, nil
	}
	_, err := n.Tunnels()
	clash, ok := errors.AsType[*tunnels.Conflict](err)
	if !ok {
		return nil, err
	}
	owner := func(tunnel uint32) *model.Connection {
		i := slices.IndexFunc(n.Connections, func(c model.Connection) bool {
			return slices.ContainsFunc(c.Tunnels, func(t model.Tunnel) bool { return t.ID == tunnel })
		})
		return &n.Connections[i]
	}
	first, second := owner(clash.First), owner(clash.Second)
	if !slices.Contains(of, int64(second.ID)) {
		first, second = second, first
	}
	what := "takes anybody at " + clash.Outside.String()
	if clash.Other.IsValid() {
		what = "takes what goes between " + clash.Outside.String() + " and " + rangeText(clash.Other)
	}
	text := "A tunnel of " + first.Name + " already " + what + "."
	if first == second {
		text = "Two tunnels of " + first.Name + " are the same: each " + what + "."
	}
	return &ConnectionClash{int64(second.ID), "tunnels", text, "Give one of the two another address, or type the other end of each. The smaller range wins."}, nil
}

// connected reads the connections with their tunnels. n has the provider lists already.
func (tx *Tx) connected(ctx context.Context, n *model.Settings) (err error) {
	n.Connections, err = list[model.Connection](ctx, tx, `SELECT jsonb_strip_nulls(jsonb_build_object('id', x.id, 'name', x.name, 'kind', x.kind, 'site', x.site_id, 'ranges', to_jsonb(x.ranges), 'hides', x.hides, 'changed', x.updated_at, 'tunnels', (SELECT jsonb_agg(jsonb_build_object(
			'id', t.id, 'outside', (SELECT jsonb_agg(host(a) ORDER BY n) FROM unnest(t.outside) WITH ORDINALITY u (a, n)), 'other', to_jsonb(t.other_end), 'provider', r.number, 'ends_at', t.ends_at_id, 'use', t.use, 'ports', to_jsonb(t.ports)) ORDER BY t.place)
			FROM tunnel t LEFT JOIN range_number r ON r.provider_id = t.provider_id AND r.ended_at IS NULL WHERE t.connection_id = x.id)))
		FROM connection x ORDER BY x.id`)
	return err
}

// ConnectionWrite is all of a connection as it shall be, in its normal form.
type ConnectionWrite struct {
	ID     int64 // 0: a new one
	Source string
	In     apitypes.ConnectionInput
}

// PutConnections writes the connections of a file in one go, and takes away those of the list remove. The caller has checked each one with
// ConnectionInput and ConnectionFits, and shown what changes. A new one gets its number in the list. When it gives a clash, the caller must take the
// change back.
func (tx *Tx) PutConnections(ctx context.Context, file string, list []ConnectionWrite, remove []int64) (*ConnectionClash, error) {
	if err := Check(tx.Who.Viewer, "updateConnection"); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM connection WHERE id = ANY($1::integer[])", remove); err != nil {
		return nil, err
	}
	added, ids := 0, []int64{}
	for i, w := range list {
		args := pgx.NamedArgs(tx.s.Connections.columns(&w.In))
		args["id"], args["who"], args["source"] = w.ID, tx.Who.ID(), w.Source
		sql := "UPDATE connection SET name = @name, kind = @kind, site_id = @site_id, ranges = @ranges, hides = @hides, source = @source, revision = revision + 1, updated_at = now(), updated_by = @who WHERE id = @id RETURNING id"
		if w.ID == 0 {
			added++
			sql = "INSERT INTO connection (name, kind, site_id, ranges, hides, source, updated_by) VALUES (@name, @kind, @site_id, @ranges, @hides, @source, @who) RETURNING id"
		}
		var id int64
		if err := tx.QueryRow(ctx, sql, args).Scan(&id); err != nil {
			return nil, explain(err, connectionKind, tx.s.Connections.taken)
		}
		if err := tx.putTunnels(ctx, id, w.In.Tunnels); err != nil {
			return nil, explain(err, connectionKind, nil)
		}
		list[i].ID, ids = id, append(ids, id)
	}
	clash, err := tx.connectionClash(ctx, ids)
	if err != nil || clash != nil {
		return clash, err
	}
	tx.publish = true
	tx.sayFirst("VPNs and partners: %s.", format.Changes(added, len(list)-added, len(remove)))
	return nil, audit.Write(ctx, tx, audit.Entry{Who: tx.Who, Action: audit.Changed, Kind: connectionKind, Name: file,
		After: map[string]any{"connections_added": added, "connections_changed": len(list) - added, "connections_removed": len(remove)}})
}

// EveryConnection gives all connections in the order of their names, for an import.
func (tx *Tx) EveryConnection(ctx context.Context) ([]apitypes.Connection, error) {
	t := tx.s.Connections
	return list[apitypes.Connection](ctx, tx, "SELECT to_jsonb(q) FROM (SELECT "+t.fields+" FROM "+t.table+" x "+t.from+" ORDER BY x.name) q")
}
