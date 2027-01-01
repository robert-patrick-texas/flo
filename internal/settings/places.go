package settings

import (
	"cmp"
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// storedFields has the fields that every kind has.
const storedFields = `x.id, x.revision, x.created_at, x.updated_at, (SELECT a.name FROM account a WHERE a.id = x.updated_by) AS updated_by,
	x.disabled_at, (SELECT a.name FROM account a WHERE a.id = x.disabled_by) AS disabled_by, x.disabled_at IS NULL AS enabled`

// ref makes the SQL of a Ref, or NULL where the thing is not there. detail may be NULL.
func ref(kind, id, name, detail string) string {
	return "CASE WHEN " + id + " IS NULL THEN NULL ELSE jsonb_strip_nulls(jsonb_build_object('kind', '" + kind + "', 'id', " + id + "::text, 'name', " + name + ", 'detail', " + detail + ")) END"
}

// used makes one part of Set.uses: the rows of a table that name the thing {id}.
func used(kind, table, name, where string) string {
	return "SELECT " + ref(kind, "o.id", "o."+name, "NULL") + " FROM " + table + " o WHERE o.deleted_at IS NULL AND " + where
}

func union(parts ...string) string { return strings.Join(parts, " UNION ALL ") }

// SameName is a condition: two names are one name, in whatever case. The search and the command line read them so.
func SameName(a, b string) string {
	return "casefold(" + a + " COLLATE pg_c_utf8) = casefold(" + b + " COLLATE pg_c_utf8)"
}

// joinSite brings the site s of the row x.
const joinSite = "LEFT JOIN site s ON s.id = x.site_id"

var refSite = ref("site", "s.id", "s.code", "s.name")

func (s *Store) places() {
	s.Regions = &Set[apitypes.RegionInput, apitypes.Region]{s: s, kind: "region", op: "Region", table: "region", publishes: true,
		fields: storedFields + ", x.name, x.code", order: "x.name", find: "concat_ws(' ', x.name, x.code)",
		sorts: map[string]string{"name": natural("x.name"), "code": natural("x.code"), "updated_at": "x.updated_at"},
		uses:  used("site", "site", "code", "o.region_id = {id}"),
		taken: map[string]string{"region_name_key": "name"},
		check: func(_ context.Context, _ *Tx, _ *apitypes.Region, in *apitypes.RegionInput) error {
			var m mistakes
			m.line("name", &in.Name, 1)
			m.text("code", &in.Code, 0)
			return m.problem()
		},
		columns: func(in *apitypes.RegionInput) map[string]any {
			return map[string]any{"name": in.Name, "code": model.OrNil(in.Code)}
		}}
	s.Sites = s.sites()
	s.Locations = &Set[apitypes.LocationInput, apitypes.Location]{s: s, kind: "location", op: "Location", table: "location",
		fields: storedFields + ", x.name, x.site_id", from: joinSite, order: "x.name", find: "x.name",
		sorts:   map[string]string{"name": natural("x.name"), "site": natural("s.code"), "updated_at": "x.updated_at"},
		filters: map[string]string{"site": "x.site_id = @site"},
		uses:    used("router", "router", "name", "o.location_id = {id}"),
		check: func(ctx context.Context, tx *Tx, old *apitypes.Location, in *apitypes.LocationInput) error {
			if old != nil && old.SiteId != in.SiteId { // a router stands in a location of its own site
				if by, err := s.Locations.users(ctx, tx, tx.Who.Viewer, old.Id); err != nil || len(by) > 0 {
					return cmp.Or(err, inUse("location", old.Name, by))
				}
			}
			var m mistakes
			m.line("name", &in.Name, 1)
			if err := m.exists(ctx, tx, "site_id", "site", "site", &in.SiteId); err != nil {
				return err
			}
			// No index holds this: a restore can bring a location back beside a newer one.
			var self int64
			if old != nil {
				self = old.Id
			}
			var twice bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM location WHERE site_id = $1 AND "+SameName("name", "$2")+" AND id <> $3 AND deleted_at IS NULL)", in.SiteId, in.Name, self).Scan(&twice); err != nil {
				return err
			}
			if err := m.problem(); err != nil || !twice {
				return err
			}
			return isTaken("location", "name")
		},
		columns: func(in *apitypes.LocationInput) map[string]any {
			return map[string]any{"name": in.Name, "site_id": in.SiteId}
		}}
	s.Organizations = s.organizations()
}

// exists checks an ID of another thing. nil means none.
func (m *mistakes) exists(ctx context.Context, tx *Tx, field, table, word string, id *int64) error {
	if id == nil {
		return nil
	}
	var there bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM "+table+" WHERE id = $1 AND deleted_at IS NULL)", *id).Scan(&there); err != nil {
		return err
	}
	if !there {
		m.add(field, "names a %s that does not exist", word)
	}
	return nil
}

var code = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// code checks what a CSV names a thing by. The word none clears a value in a CSV, so nothing can have it as its code.
func (m *mistakes) code(field string, s *string) {
	m.text(field, s, 1)
	if *s != "" && !code.MatchString(*s) {
		m.add(field, "holds more than letters, digits, dot, dash and _")
	}
	if strings.EqualFold(*s, "none") {
		m.add(field, `cannot be "none": that word means no value in a CSV`)
	}
}

// suppliedElsewhere refuses a change of what another tool supplies, unless it comes from there.
func (tx *Tx) suppliedElsewhere(source, word string) error {
	if source == "" || source == "flo" || source == "csv" || tx.Source != "" {
		return nil
	}
	return conflict("supplied", "This "+word+" comes from "+source+".", "Change it there. The next run of the source brings the change here.")
}

const (
	siteRouters = "(SELECT count(*) FROM router o WHERE o.site_id = x.id AND o.deleted_at IS NULL AND o.state = 'accepted')"
	siteRanges  = "(SELECT count(DISTINCT e.prefix) FROM range_entry e WHERE upper(e.site) = upper(x.code))"

	firstGateway = "(SELECT b.code FROM site_gateway g JOIN site b ON b.id = g.gateway_id WHERE g.site_id = x.id AND g.place = 1)"
)

func (s *Store) sites() *Set[apitypes.SiteInput, apitypes.Site] {
	return &Set[apitypes.SiteInput, apitypes.Site]{s: s, kind: "site", op: "Site", table: "site", publishes: true, sourced: true,
		fields: storedFields + `, x.code, x.name, x.kind, x.latitude, x.longitude, x.region_id, x.source, ` + ref("region", "r.id", "r.name", "NULL") + ` AS region,
			(SELECT jsonb_agg(g.gateway_id ORDER BY g.place) FROM site_gateway g WHERE g.site_id = x.id) AS behind_ids,
			(SELECT jsonb_agg(` + ref("site", "b.id", "b.code", "b.name") + ` ORDER BY g.place) FROM site_gateway g JOIN site b ON b.id = g.gateway_id WHERE g.site_id = x.id) AS behind,
			` + siteRouters + ` AS routers, ` + siteRanges + ` AS ranges`,
		from: "LEFT JOIN region r ON r.id = x.region_id", order: "x.code", find: "concat_ws(' ', x.code, x.name)",
		sorts: map[string]string{"code": natural("x.code"), "kind": inTurn("x.kind", "data-center", "gateway", "field"), "region": natural("r.name"), "behind": natural(firstGateway),
			"routers": siteRouters, "ranges": siteRanges, "source": natural("x.source")},
		filters: map[string]string{"region": "x.region_id = @region", "kind": "x.kind = @kind"},
		uses: union(used("router", "router", "name", "o.site_id = {id}"), used("location", "location", "name", "o.site_id = {id}"),
			used("site", "site", "code", "EXISTS (SELECT FROM site_gateway g WHERE g.site_id = o.id AND g.gateway_id = {id})"), used("interface", "interface", "name", "{id} = ANY(o.only_sites)"),
			inGroups("sites"), inRules("sites"), usedByConnections("o.site_id = {id} OR t.ends_at_id = {id}"),
			"SELECT "+ref("range", "e.id", "e.prefix::text", "NULL")+" FROM range_entry e JOIN site o ON upper(o.code) = upper(e.site) WHERE o.id = {id}"),
		taken: map[string]string{"site_code_key": "code"},
		check: func(ctx context.Context, tx *Tx, old *apitypes.Site, in *apitypes.SiteInput) error {
			if old != nil {
				others := *in
				others.BehindIds = old.BehindIds // no other tool knows them, so they are said here for every site
				if same, err := s.Sites.same(old, &others); err != nil {
					return err
				} else if !same {
					if err := tx.suppliedElsewhere(old.Source, "site"); err != nil {
						return err
					}
				}
			}
			var m mistakes
			m.code("code", &in.Code)
			m.line("name", &in.Name, 1)
			if (in.Latitude == nil) != (in.Longitude == nil) {
				m.add("latitude", "and longitude go together: give both, or none")
			}
			if in.Kind != "field" && in.Kind != "data-center" && in.Kind != "gateway" {
				m.add("kind", "is field, data-center or gateway")
			}
			if err := m.exists(ctx, tx, "region_id", "region", "region", in.RegionId); err != nil {
				return err
			}
			if err := m.checkBehind(ctx, tx, old, in); err != nil {
				return err
			}
			return m.problem()
		},
		columns: func(in *apitypes.SiteInput) map[string]any {
			return map[string]any{"code": in.Code, "name": in.Name, "kind": string(in.Kind), "latitude": in.Latitude, "longitude": in.Longitude, "region_id": in.RegionId}
		},
		// Only an import says the site of a public address, and nobody could take it away before the site goes.
		removes: func(ctx context.Context, tx *Tx, id int64, _ *apitypes.Site) error {
			_, err := tx.Exec(ctx, "UPDATE published_server SET site_id = NULL WHERE site_id = $1", id)
			return err
		},
		after: afterSite}
}

// afterSite writes the gateways of a site. The range entries name a site by its code, so they follow it.
func afterSite(ctx context.Context, tx *Tx, id int64, old *apitypes.Site, in *apitypes.SiteInput) error {
	if err := tx.writeGateways(ctx, id, in.BehindIds); err != nil || old == nil || old.Code == in.Code {
		return err
	}
	_, err := tx.Exec(ctx, "UPDATE range_entry SET site = $2, revision = revision + 1 WHERE upper(site) = upper($1 COLLATE \"C\")", old.Code, in.Code)
	return err
}

func (s *Store) organizations() *Set[apitypes.OrganizationInput, apitypes.Organization] {
	return &Set[apitypes.OrganizationInput, apitypes.Organization]{s: s, kind: "organization", op: "Organization", table: "organization", publishes: true, history: true,
		fields: storedFields + `, x.code, x.name, x.parent_id, ` + ref("organization", "p.id", "p.name", "p.code") + ` AS parent,
			(SELECT count(DISTINCT e.prefix) FROM range_entry e WHERE lower(e.organization) = lower(x.code)) AS ranges`,
		from: "LEFT JOIN organization p ON p.id = x.parent_id", order: "x.code", find: "concat_ws(' ', x.code, x.name)",
		uses: union(used("organization", "organization", "name", "o.parent_id = {id}"),
			"SELECT "+ref("range", "e.id", "e.prefix::text", "NULL")+" FROM range_entry e JOIN organization o ON lower(o.code) = lower(e.organization) WHERE o.id = {id}"),
		taken: map[string]string{"organization_code_key": "code"},
		check: func(ctx context.Context, tx *Tx, old *apitypes.Organization, in *apitypes.OrganizationInput) error {
			var m mistakes
			m.code("code", &in.Code)
			m.line("name", &in.Name, 1)
			if err := m.exists(ctx, tx, "parent_id", "organization", "organization", in.ParentId); err != nil {
				return err
			}
			if old != nil && in.ParentId != nil {
				var circle bool
				err := tx.QueryRow(ctx, `WITH RECURSIVE up (id, steps) AS (SELECT $1::integer, 0 UNION ALL
					SELECT o.parent_id, steps + 1 FROM up JOIN organization o ON o.id = up.id WHERE o.parent_id IS NOT NULL AND steps < 100)
					SELECT EXISTS (SELECT FROM up WHERE id = $2)`, *in.ParentId, old.Id).Scan(&circle)
				if err != nil {
					return err
				}
				if circle {
					m.add("parent_id", "would put the organization inside itself")
				}
			}
			return m.problem()
		},
		columns: func(in *apitypes.OrganizationInput) map[string]any {
			return map[string]any{"code": in.Code, "name": in.Name, "parent_id": in.ParentId}
		},
		after: func(ctx context.Context, tx *Tx, _ int64, old *apitypes.Organization, in *apitypes.OrganizationInput) error {
			if old == nil || old.Code == in.Code {
				return nil
			}
			_, err := tx.Exec(ctx, "UPDATE range_entry SET organization = $2, revision = revision + 1 WHERE lower(organization) = lower($1 COLLATE \"C\")", old.Code, in.Code)
			return err
		}}
}

// SetKey notes the key that another tool knows a thing by: names and addresses change, and the key does not. table is
// region, site, router or circuit, and tool is hirdir or vakr.
func (tx *Tx) SetKey(ctx context.Context, table, tool string, id int64, key string) error {
	var name string
	err := tx.QueryRow(ctx, "UPDATE "+table+" SET "+tool+"_id = $2 WHERE id = $1 AND "+tool+"_id IS DISTINCT FROM $2 RETURNING name", id, key).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return audit.Write(ctx, tx, audit.Entry{Who: tx.Who, Action: audit.Changed, Kind: table, ObjectID: strconv.FormatInt(id, 10), Name: name, After: map[string]any{tool + "_id": key}})
}
