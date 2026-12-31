package settings

import (
	"context"
	"net/netip"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// SearchBackward is the kind of the job that looks for earlier contact when a watched or threat range comes into force.
// Its input is {"watch_range": ID, "prefix": "203.0.113.9/32"}, and its key has both: a job for the prefix that the range
// had before says nothing of the new one.
const SearchBackward = "backward-search"

func (s *Store) watch() *Set[apitypes.WatchRangeInput, apitypes.WatchRange] {
	return &Set[apitypes.WatchRangeInput, apitypes.WatchRange]{s: s, kind: "watch", word: "watched or threat range", op: "WatchRange", table: "watch_range",
		publishes: true, history: true, watched: true, sourced: true,
		fields: storedFields + `, x.prefix, x.class, x.owner, x.reason, x.expires, x.source,
			coalesce((SELECT n.number FROM range_number n WHERE n.prefix = x.prefix AND n.ended_at IS NULL), 0) AS number,
			(SELECT jsonb_build_object('state', CASE j.state WHEN 'cancelled' THEN 'failed' ELSE j.state END, 'progress', j.progress) FROM job j
				WHERE j.kind = '` + SearchBackward + `' AND j.unique_key = ` + searchKey + ` ORDER BY j.id DESC LIMIT 1) AS search`,
		order: byAddress("x.prefix") + " || x.class", find: "concat_ws(' ', x.prefix::text, x.owner, x.reason, x.class)", around: "x.prefix && @range",
		sorts:   map[string]string{"prefix": "x.prefix", "reason": natural("x.reason"), "expires": "x.expires"},
		filters: map[string]string{"class": "x.class = @class"},
		uses:    used("alert_rule", "alert_rule", "name", "o.content->'ranges' @> to_jsonb({id})"),
		taken:   map[string]string{"watch_range_prefix_key": "prefix"},
		check: func(_ context.Context, tx *Tx, old *apitypes.WatchRange, in *apitypes.WatchRangeInput) error {
			var m mistakes
			m.text("owner", &in.Owner, 1)
			m.text("reason", &in.Reason, 1)
			if in.Class != "watched" && in.Class != "threat" {
				m.add("class", "is watched or threat")
			}
			if in.Expires != nil {
				m.date("expires", *in.Expires)
				tx.warnExpired(*in.Expires)
			}
			p, err := ParseRange(in.Prefix)
			switch {
			case err != nil:
				m.add("prefix", "%s", err)
			case len(p) > 1:
				m.add("prefix", "becomes %d prefixes: add each one by itself", len(p))
			default:
				in.Prefix = p[0].String()
			}
			if err := m.problem(); err != nil {
				return err
			}
			if within := enterprise(tx.s.Current(), p[0]); within != "" && !in.Confirm && (old == nil || old.Prefix != in.Prefix || old.Class != apitypes.WatchRangeClass(in.Class)) {
				tx.NeedsApproval(within)
				if !tx.dry {
					return apitypes.Problem{Code: "needs_confirm", Status: 422, Title: within, Next: "This is almost always a mistake. To add it all the same, send confirm: true."}
				}
			}
			in.Confirm = false // it is asked for each time, and never stored
			return nil
		},
		columns: func(in *apitypes.WatchRangeInput) map[string]any {
			return map[string]any{"prefix": ranges.Prefixes(in.Prefix)[0], "class": string(in.Class), "owner": in.Owner, "reason": in.Reason, "expires": in.Expires}
		},
		after: func(ctx context.Context, tx *Tx, id int64, old *apitypes.WatchRange, in *apitypes.WatchRangeInput) error {
			if !in.Enabled || old != nil && old.Enabled && old.Prefix == in.Prefix {
				return nil
			}
			var key string
			if err := tx.QueryRow(ctx, "SELECT "+searchKey+" FROM watch_range x WHERE id = $1", id).Scan(&key); err != nil {
				return err
			}
			_, err := tx.Enqueue(ctx, SearchBackward, map[string]any{"watch_range": id, "prefix": in.Prefix}, key)
			return err
		}}
}

// searchKey is the key of the job that searches for the range x.
const searchKey = "concat_ws(' ', x.id, x.prefix)"

// enterprise says why a range belongs to the enterprise, or "".
func enterprise(now *model.Settings, p netip.Prefix) string {
	if ranges.OverlapsPrivate(p) {
		return p.String() + " holds private addresses."
	}
	for _, r := range now.Ranges {
		if r.Ended == nil && !r.Scope.Outside() && r.Class&model.ClassInternal != 0 && r.Prefix.Overlaps(p) {
			return p.String() + " overlaps the enterprise range " + r.Prefix.String() + "."
		}
	}
	return ""
}

func (s *Store) publishedServers() *Set[apitypes.PublishedServerInput, apitypes.PublishedServer] {
	return &Set[apitypes.PublishedServerInput, apitypes.PublishedServer]{s: s, kind: "published-server", word: "published server", op: "PublishedServer", by: "EnterpriseServer", table: "published_server", sourced: true,
		fields: storedFields + ", x.name, x.protocol, x.public_address, x.public_port, x.server_address, x.server_port, x.site_id, x.source, lower(x.valid) AS from, upper(x.valid) AS to, " + refSite + " AS site, " + ref("server", "v.id", "v.name", "NULL") + " AS server",
		from:   joinSite + " LEFT JOIN server v ON v.id = x.server_id", order: "x.name", find: "concat_ws(' ', x.name, host(x.public_address), host(x.server_address), s.code)",
		sorts: map[string]string{"name": natural("x.name"), "public_address": "x.public_address", "server_address": "x.server_address", "site": natural("s.code"),
			"from": "lower(x.valid)", "source": natural("x.source")},
		check: func(ctx context.Context, tx *Tx, old *apitypes.PublishedServer, in *apitypes.PublishedServerInput) error {
			var m mistakes
			if m.line("name", &in.Name, 1); old == nil || old.Name != in.Name {
				m.typeable("name", in.Name) // it is the name of a server
			}
			m.address("public_address", &in.PublicAddress)
			m.address("server_address", &in.ServerAddress)
			m.mapping(in)
			m.moment("from", in.From)
			m.moment("to", in.To)
			if in.From.IsZero() {
				if in.From = time.Now().UTC().Truncate(time.Microsecond); old != nil {
					in.From = old.From
				}
			}
			if !in.To.IsZero() && !in.To.After(in.From) {
				m.add("to", "comes before from")
			}
			if err := m.exists(ctx, tx, "site_id", "site", "site", in.SiteId); err != nil {
				return err
			}
			if err := m.problem(); err != nil {
				return err
			}
			return tx.oneServer(ctx, old, in)
		},
		columns: func(in *apitypes.PublishedServerInput) map[string]any {
			return map[string]any{"name": in.Name, "protocol": in.Protocol, "public_address": in.PublicAddress, "public_port": in.PublicPort,
				"server_address": in.ServerAddress, "server_port": in.ServerPort, "site_id": in.SiteId, "valid": period(in.From, in.To)}
		},
		after: func(ctx context.Context, tx *Tx, id int64, old *apitypes.PublishedServer, in *apitypes.PublishedServerInput) error {
			if old != nil {
				if err := tx.changesServer(ctx, id); err != nil || model.Slug(old.Name) == model.Slug(in.Name) {
					return err
				}
			}
			return tx.joinServer(ctx, id, in)
		},
		removes: func(ctx context.Context, tx *Tx, id int64, _ *apitypes.PublishedServer) error {
			return tx.changesServer(ctx, id)
		}}
}

// mapping refuses a server that no flow can reach. The addresses have their normal form already, where they have one.
func (m *mistakes) mapping(in *apitypes.PublishedServerInput) {
	switch ports := in.Protocol == 6 || in.Protocol == 17 || in.Protocol == 132; { // TCP, UDP and SCTP
	case in.Protocol == 0:
		m.add("protocol", "needs one, such as TCP (6) or UDP (17): an address with another one outside cannot have any protocol")
	case (in.PublicPort == 0) != (in.ServerPort == 0):
		m.add("public_port", "0 means all ports, so both ports are 0, or none is")
	case !ports && in.PublicPort != 0:
		m.add("public_port", "protocol %d has no ports: give 0 for both", in.Protocol)
	}
	public, err := netip.ParseAddr(in.PublicAddress)
	server, bad := netip.ParseAddr(in.ServerAddress)
	if err != nil || bad != nil {
		return
	}
	if public.IsUnspecified() {
		m.add("public_address", "%s is no address that anybody can reach", public)
	}
	if public.Is4() != server.Is4() {
		m.add("server_address", "is of another IP version than the public one")
	}
	switch {
	case in.Protocol == 1 && !public.Is4():
		m.add("protocol", "1 is ICMP, which only IPv4 has: for an IPv6 address give 58, ICMPv6")
	case in.Protocol == 58 && public.Is4():
		m.add("protocol", "58 is ICMPv6, which only IPv6 has: for an IPv4 address give 1, ICMP")
	}
}

// period is a time without a begin or an end where one is the zero time.
func period(from, to time.Time) pgtype.Range[pgtype.Timestamptz] {
	r := pgtype.Range[pgtype.Timestamptz]{LowerType: pgtype.Unbounded, UpperType: pgtype.Unbounded, Valid: true}
	if !from.IsZero() {
		r.Lower, r.LowerType = pgtype.Timestamptz{Time: from, Valid: true}, pgtype.Inclusive
	}
	if !to.IsZero() {
		r.Upper, r.UpperType = pgtype.Timestamptz{Time: to, Valid: true}, pgtype.Exclusive
	}
	return r
}

// oneServer refuses a second server behind one public port at one time: then nobody could say which one a flow reached.
func (tx *Tx) oneServer(ctx context.Context, old *apitypes.PublishedServer, in *apitypes.PublishedServerInput) error {
	var self int64
	if old != nil {
		self = old.Id
	}
	names, err := list[string](ctx, tx, `SELECT to_jsonb(name) FROM published_server WHERE deleted_at IS NULL AND id <> $1 AND protocol = $2 AND public_address = $3
		AND (public_port = $4 OR public_port = 0 OR $4 = 0) AND valid && $5 LIMIT 1`, self, in.Protocol, in.PublicAddress, in.PublicPort, period(in.From, in.To))
	if err != nil || len(names) == 0 {
		return err
	}
	return conflict("taken", "The server "+names[0]+" has this public address and port at the same time.", "End it first: give it a time in to.")
}
