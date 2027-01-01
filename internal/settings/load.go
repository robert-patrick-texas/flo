package settings

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/pgjson"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// recent is a condition: a thing that is gone stays in the settings as long as summaries carry its number.
const recent = "(deleted_at IS NULL OR deleted_at > @since)"

// gone marks the name of a deleted thing. A code has no space and no bracket, so it is never taken for one that is there.
func gone(name string) string {
	return "CASE WHEN deleted_at IS NULL THEN " + name + " ELSE " + name + " || ' (deleted)' END"
}

// plain reads every list of the settings whose rows are the rows of a table.
func (tx *Tx) plain(ctx context.Context, n *model.Settings, since time.Time) error {
	for _, x := range []struct {
		into any
		sql  string
	}{
		{&n.Regions, "SELECT id, name FROM region WHERE deleted_at IS NULL"},
		{&n.Sites, "SELECT id, " + gone("code") + " AS code, name, coalesce(region_id, 0) AS region, kind, (SELECT jsonb_agg(g.gateway_id ORDER BY g.place) FROM site_gateway g WHERE g.site_id = site.id) AS gateways, deleted_at IS NOT NULL AS deleted FROM site WHERE " + recent},
		{&n.Routers, "SELECT id, " + gone("name") + " AS name, address, site_id AS site, position, state = 'retired' OR deleted_at IS NOT NULL AS retired FROM router WHERE state <> 'ignored' AND " + recent},
		{&n.Interfaces, `SELECT id, router_id AS router, name, source, description, coalesce(speed, 0) AS speed, role, nullif(measured, 'arriving') AS measured, class, addresses, nullif(only_sites, '{}') AS only,
			coalesce((SELECT jsonb_agg(jsonb_build_object('index', p.index, 'from', lower(p.valid), 'to', upper(p.valid)) ORDER BY lower(p.valid)) FROM interface_index p WHERE p.interface_id = interface.id), '[]') AS indexes
			FROM interface WHERE ` + recent + " AND router_id IN (SELECT id FROM router WHERE state <> 'ignored' AND " + recent + ")"},
		{&n.Circuits, "SELECT id, name, carrier, coalesce(interface_id, 0) AS interface, rate_in, rate_out, backup, internet FROM circuit WHERE deleted_at IS NULL AND disabled_at IS NULL"},
		{&n.Organizations, "SELECT id, code, name, coalesce(parent_id, 0) AS parent FROM organization WHERE deleted_at IS NULL"},
		{&n.Labels, "SELECT id, name, slug, disabled_at IS NOT NULL AS disabled FROM label WHERE deleted_at IS NULL"},
	} {
		var raw []byte
		if err := tx.QueryRow(ctx, "SELECT coalesce(jsonb_agg(to_jsonb(q) ORDER BY q.id), '[]') FROM ("+x.sql+") q", pgx.NamedArgs{"since": since}).Scan(&raw); err != nil {
			return err
		}
		if err := pgjson.Read(raw, x.into); err != nil {
			return fmt.Errorf("the stored settings do not fit the published ones: %w", err)
		}
	}
	var err error
	if n.Ignored, err = list[netip.Addr](ctx, tx, "SELECT to_jsonb(address) FROM router WHERE state = 'ignored' AND deleted_at IS NULL ORDER BY address"); err != nil {
		return err
	}
	_, err = named(ctx, tx, asFileName, &n.ASFile)
	return err
}

// members turns what the API calls a member into what the published file has. numbers leads from a provider to its number.
func members(in apitypes.GroupMembers, numbers map[int64]uint32) (out model.Members, err error) {
	out = model.Members{Enterprise: in.Enterprise, Sites: small[uint32](in.Sites), Labels: small[uint32](in.Labels), Groups: small[uint32](in.Groups), Prefixes: ranges.Prefixes(in.Prefixes...)}
	if len(in.Prefixes) == 0 {
		out.Prefixes = nil
	}
	if out.Providers, err = numbered(in.Providers, numbers); err != nil {
		return out, err
	}
	return out, out.Classes.UnmarshalText([]byte(strings.Join(in.Classes, ";")))
}

func small[T uint8 | uint32](ids []int64) []T {
	var out []T
	for _, id := range ids {
		out = append(out, T(id))
	}
	return out
}

// numbered gives the numbers of provider lists. One that is gone is an error: a rule without it would match more than was
// meant, and a group would hold less.
func numbered(ids []int64, numbers map[int64]uint32) ([]uint32, error) {
	var out []uint32
	for _, id := range ids {
		n := numbers[id]
		if n == 0 {
			return nil, apitypes.NotPossible(fmt.Sprintf("A group or a rule names the provider list %d, and it is gone.", id), "Take it out there first.")
		}
		out = append(out, n)
	}
	return out, nil
}

func rule(number uint32, t apitypes.RuleTests, numbers map[int64]uint32) (r model.Rule, err error) {
	r = model.Rule{Number: number, DSCP: small[uint8](t.Dscp), Protocols: small[uint8](t.Protocols), Labels: small[uint32](t.Labels), Sites: small[uint32](t.Sites),
		Groups: small[uint32](t.Groups), RouterApps: t.RouterApps}
	if r.Providers, err = numbered(t.Providers, numbers); err != nil {
		return r, err
	}
	if len(t.Prefixes) > 0 {
		r.Prefixes = ranges.Prefixes(t.Prefixes...)
	}
	for _, text := range t.Ports {
		p, err := ParsePorts(text)
		if err != nil {
			return r, err
		}
		r.Ports = append(r.Ports, p)
	}
	return r, r.Classes.UnmarshalText([]byte(strings.Join(t.Classes, ";")))
}

// provided reads the provider lists. A deleted one keeps its name and its number, and holds no address any more.
func (tx *Tx) provided(ctx context.Context, n *model.Settings, since time.Time) (map[int64]uint32, error) {
	if _, err := tx.Exec(ctx, `INSERT INTO range_number (provider_id) SELECT p.id FROM provider p WHERE p.deleted_at IS NULL
		AND NOT EXISTS (SELECT FROM range_number r WHERE r.provider_id = p.id AND r.ended_at IS NULL) ORDER BY p.id`); err != nil {
		return nil, err
	}
	type row struct {
		ID       int64          `json:"id"`
		Name     string         `json:"name"`
		Number   uint32         `json:"number"`
		Slug     string         `json:"slug"`
		Order    int            `json:"list_order"`
		Prefixes []netip.Prefix `json:"prefixes"`
		Added    []netip.Prefix `json:"added"`
		LeftOut  []netip.Prefix `json:"left_out"`
		Gone     bool           `json:"gone"`
	}
	rows, err := list[row](ctx, tx, `SELECT to_jsonb(q) FROM (SELECT p.id, `+strings.ReplaceAll(gone("name"), "deleted_at", "p.deleted_at")+` AS name, r.number, p.slug, p.list_order, p.prefixes, p.added, p.left_out,
		p.deleted_at IS NOT NULL AS gone FROM provider p JOIN range_number r ON r.provider_id = p.id WHERE p.deleted_at IS NULL OR p.deleted_at > $1) q ORDER BY q.number`, since)
	if err != nil {
		return nil, err
	}
	numbers := map[int64]uint32{}
	for _, r := range rows {
		p := model.Provider{Number: r.Number, Name: r.Name, Slug: r.Slug, Order: r.Order}
		if !r.Gone {
			numbers[r.ID] = r.Number
			p.Prefixes = listed(r.Prefixes, r.Added, r.LeftOut)
		}
		n.Providers = append(n.Providers, p)
	}
	return numbers, nil
}

// listed gives the ranges of a provider list with the changes made here.
func listed(published, added, leftOut []netip.Prefix) []netip.Prefix {
	out := slices.Clone(published)
	for _, cut := range leftOut {
		var rest []netip.Prefix
		for _, p := range out {
			rest = append(rest, without(p, cut)...)
		}
		out = rest
	}
	out = append(out, added...)
	slices.SortFunc(out, netip.Prefix.Compare)
	return slices.Compact(out)
}

type ruleRow struct {
	Number uint32             `json:"number"`
	Tests  apitypes.RuleTests `json:"tests"`
}

const ruleRows = "coalesce((SELECT jsonb_agg(jsonb_build_object('number', u.number, 'tests', u.tests) ORDER BY u.place, u.number) FROM rule u WHERE u.{kind}_id = x.id AND u.ended_at IS NULL), '[]') AS rules"

// defined reads groups, categories and tags, whose content is in the form of the API.
func (tx *Tx) defined(ctx context.Context, n *model.Settings, numbers map[int64]uint32, since time.Time) error {
	type group struct {
		model.Group
		In apitypes.GroupMembers `json:"in"`
		Ex apitypes.GroupMembers `json:"ex"`
	}
	groups, err := list[group](ctx, tx, `SELECT to_jsonb(q) FROM (SELECT id, name, slug, rest, list_order AS order, includes AS in, excludes AS ex, disabled_at IS NOT NULL AS disabled
		FROM traffic_group WHERE deleted_at IS NULL) q ORDER BY q.id`)
	if err != nil {
		return err
	}
	for _, g := range groups {
		if g.Includes, err = members(g.In, numbers); err != nil {
			return err
		}
		if g.Excludes, err = members(g.Ex, numbers); err != nil {
			return err
		}
		n.Groups = append(n.Groups, g.Group)
	}
	type category struct {
		model.Category
		Rules []ruleRow `json:"rules"`
	}
	categories, err := list[category](ctx, tx, `SELECT to_jsonb(q) - 'list_order' FROM (SELECT x.id, `+gone("x.name")+` AS name, x.slug, CASE WHEN x.deleted_at IS NULL THEN x.slot ELSE 0 END AS slot, x.list_order,
		x.disabled_at IS NOT NULL OR x.deleted_at IS NOT NULL AS disabled, `+strings.ReplaceAll(ruleRows, "{kind}", "category")+" FROM category x WHERE x.deleted_at IS NULL OR x.deleted_at > $1) q ORDER BY q.list_order, q.id", since)
	if err != nil {
		return err
	}
	for _, c := range categories {
		if c.Category.Rules, err = rules(c.Rules, numbers); err != nil {
			return err
		}
		n.Categories = append(n.Categories, c.Category)
	}
	type tag struct {
		model.Tag
		Rules []ruleRow `json:"rules"`
	}
	tags, err := list[tag](ctx, tx, `SELECT to_jsonb(q) FROM (SELECT x.id, `+gone("x.name")+` AS name, x.slug, x.from_at AS from, x.to_at AS to, x.disabled_at IS NOT NULL AS disabled, x.deleted_at IS NOT NULL AS deleted,
		`+strings.ReplaceAll(ruleRows, "{kind}", "tag")+" FROM tag x WHERE x.deleted_at IS NULL OR x.deleted_at > $1) q ORDER BY q.id", since)
	if err != nil {
		return err
	}
	for _, t := range tags {
		if t.Tag.Rules, err = rules(t.Rules, numbers); err != nil {
			return err
		}
		n.Tags = append(n.Tags, t.Tag)
	}
	return nil
}

func rules(rows []ruleRow, numbers map[int64]uint32) ([]model.Rule, error) {
	out := []model.Rule{}
	for _, r := range rows {
		made, err := rule(r.Number, r.Tests, numbers)
		if err != nil {
			return nil, err
		}
		out = append(out, made)
	}
	return out, nil
}
