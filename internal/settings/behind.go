package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/format"
)

// checkBehind refuses a site behind a firewall (D-64) that flo could not count, and warns where nothing would count it.
func (m *mistakes) checkBehind(ctx context.Context, tx *Tx, old *apitypes.Site, in *apitypes.SiteInput) error {
	var gateways []string // their codes
	for i, id := range in.BehindIds {
		switch {
		case old != nil && id == old.Id:
			m.add("behind_ids", "names the site itself. Name the site that has the firewall")
			return nil
		case slices.Contains(in.BehindIds[:i], id):
			m.add("behind_ids", "names the same site twice")
			return nil
		}
		if err := m.exists(ctx, tx, "behind_ids", "site", "site", &id); err != nil || len(*m) > 0 {
			return err
		}
		var gateway string
		var next *string // a site that the gateway itself lies behind
		var firewall bool
		if err := tx.QueryRow(ctx, `SELECT s.code, (SELECT b.code FROM site_gateway g JOIN site b ON b.id = g.gateway_id WHERE g.site_id = s.id ORDER BY g.place LIMIT 1), EXISTS (SELECT FROM router r JOIN interface i ON i.router_id = r.id
			WHERE r.site_id = s.id AND r.state = 'accepted' AND r.deleted_at IS NULL AND i.deleted_at IS NULL AND i.role = 'firewall') FROM site s WHERE s.id = $1`, id).Scan(&gateway, &next, &firewall); err != nil {
			return err
		}
		if next != nil {
			m.add("behind_ids", "names %s, which lies behind the firewall of %s itself. Name %s", gateway, *next, *next)
			return nil
		}
		if !firewall {
			tx.Warn("No router of %s has an interface with the role firewall. Until one has it, nothing counts what %s sends.", gateway, in.Code)
		}
		gateways = append(gateways, gateway)
	}
	if len(gateways) == 0 {
		return nil
	}
	if old == nil {
		tx.Warn("%s", counting.OnlyFrom(in.Code, gateways...))
		return nil
	}
	return m.checkGateways(ctx, tx, old, in, gateways)
}

// checkGateways looks at what the site had before: others behind it, another gateway, or a router of its own.
func (m *mistakes) checkGateways(ctx context.Context, tx *Tx, old *apitypes.Site, in *apitypes.SiteInput, gateways []string) error {
	others, err := list[string](ctx, tx, "SELECT to_jsonb(s.code) FROM site s JOIN site_gateway g ON g.site_id = s.id WHERE g.gateway_id = $1 AND s.deleted_at IS NULL ORDER BY s.code", old.Id)
	if err != nil {
		return err
	}
	if len(others) > 0 {
		m.add("behind_ids", "cannot be given, because this site has the firewall that %s lies behind. Change that first", format.Some(others, 3))
		return nil
	}
	var own bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM router r JOIN interface i ON i.router_id = r.id WHERE r.site_id = $1 AND r.state = 'accepted' AND r.deleted_at IS NULL
		AND i.deleted_at IS NULL AND i.role IN ('hosts', 'cloud'))`, old.Id).Scan(&own)
	var left []string // the gateways that it has no more
	for i, id := range old.BehindIds {
		if !slices.Contains(in.BehindIds, id) {
			left = append(left, old.Behind[i].Name)
		}
	}
	if own || len(left) > 0 || len(in.BehindIds) != len(old.BehindIds) {
		tx.Warn("%s", counting.OnlyFrom(in.Code, gateways...))
	}
	if len(left) > 0 {
		tx.Warn("%s goes from the firewall of %s to that of %s, and flo keeps no date of that. If it really moved, make a new site for the new place, and do not count the past again. Else its older flows are in no total.", in.Code, strings.Join(left, " and "), strings.Join(gateways, " or "))
	}
	return err
}

// writeGateways stores the gateways of a site in their order.
func (tx *Tx) writeGateways(ctx context.Context, site int64, gateways []int64) error {
	if _, err := tx.Exec(ctx, "DELETE FROM site_gateway WHERE site_id = $1", site); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "INSERT INTO site_gateway (site_id, gateway_id, place) SELECT $1, id, n FROM unnest($2::integer[]) WITH ORDINALITY u (id, n)", site, gateways)
	return err
}

// gatewayRows is the table with the gateways of the sites, in a version too.
const gatewayRows = "site_gateway"

// otherGateways gives the sites that have other gateways now than in the rows $1 of a version. was says that they had some then.
const otherGateways = `SELECT s.id, s.code, o.list IS NOT NULL AS was FROM site s
	LEFT JOIN (SELECT site_id, array_agg(gateway_id ORDER BY place) AS list FROM jsonb_populate_recordset(NULL::site_gateway, $1) GROUP BY site_id) o ON o.site_id = s.id
	LEFT JOIN (SELECT site_id, array_agg(gateway_id ORDER BY place) AS list FROM site_gateway GROUP BY site_id) n ON n.site_id = s.id
	WHERE s.deleted_at IS NULL AND o.list IS DISTINCT FROM n.list`

// olderGateways brings a version from before a site could have several gateways into the form of now: it has one, in behind_id of the site.
func (tx *Tx) olderGateways(ctx context.Context, old map[string]json.RawMessage) error {
	if old[gatewayRows] != nil {
		return nil
	}
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object('site_id', o->'id', 'gateway_id', o->'behind_id', 'place', 1)), '[]') FROM jsonb_array_elements($1) o WHERE o ? 'behind_id'`, old["site"]).Scan(&raw)
	old[gatewayRows] = raw
	return err
}

// warnGateways names the sites that lie behind another firewall, or behind none, after the way back: what they send counts by that. A site that is
// newer than the version goes itself, and warnGone names it.
func (tx *Tx) warnGateways(ctx context.Context, old map[string]json.RawMessage) error {
	if err := tx.olderGateways(ctx, old); err != nil {
		return err
	}
	for _, x := range []struct{ was, one, more, then string }{
		{"NOT was", "site lies behind no firewall any more", "sites lie behind no firewall any more", " New flows that come from there through a firewall are in no total until someone says again where it lies."},
		{"was", "site lies behind its older firewall again", "sites lie behind their older firewalls again", ""},
	} {
		codes, err := list[string](ctx, tx, "SELECT to_jsonb(code) FROM ("+otherGateways+") d WHERE "+x.was+" AND id IN (SELECT o.id FROM jsonb_populate_recordset(NULL::site, $2) o)", old[gatewayRows], old["site"])
		if err != nil {
			return err
		}
		if len(codes) > 0 {
			tx.Warn("%s: %s.%s", many(len(codes), x.one, x.more), refsOf(codes), x.then)
		}
	}
	return nil
}

// gatewaysBack gives each site that is there the gateways of a version.
func (tx *Tx) gatewaysBack(ctx context.Context, old json.RawMessage) error {
	if _, err := tx.Exec(ctx, "UPDATE site s SET revision = revision + 1, updated_at = now(), updated_by = $2 FROM ("+otherGateways+") d WHERE d.id = s.id", old, tx.Who.ID()); err != nil {
		return err
	}
	for _, sql := range []string{
		`DELETE FROM site_gateway g USING site s WHERE s.id = g.site_id AND s.deleted_at IS NULL
			AND NOT EXISTS (SELECT FROM jsonb_populate_recordset(NULL::site_gateway, $1) o WHERE (o.site_id, o.gateway_id, o.place) = (g.site_id, g.gateway_id, g.place))`,
		"INSERT INTO site_gateway SELECT * FROM jsonb_populate_recordset(NULL::site_gateway, $1) ON CONFLICT DO NOTHING",
	} {
		if _, err := tx.Exec(ctx, sql, old); err != nil {
			return fmt.Errorf("the gateways of the sites cannot go back: %w", err)
		}
	}
	return nil
}

// UpdateSite changes a site, and counts its stored flows again from a time on: those of its addresses, and what came from it through a firewall.
func (s *Store) UpdateSite(ctx context.Context, who audit.Actor, id, revision int64, in apitypes.SiteInput, from time.Time, dry bool) (*apitypes.Site, *Preview, error) {
	if revision < 1 {
		return nil, nil, wrongRevision("site")
	}
	var out *apitypes.Site
	p, err := s.Change(ctx, who, dry, func(ctx context.Context, tx *Tx) (err error) {
		if out, err = s.Sites.UpdateIn(ctx, tx, id, revision, in); err != nil {
			return err
		}
		tx.countAgain(RoleRebuild{Rebuild: apitypes.Rebuild{Kind: apitypes.RebuildKindSite, Id: id, From: from, Reason: "New firewall of the site " + out.Code}})
		return nil
	})
	if err != nil || dry {
		return nil, p, err
	}
	return out, p, nil
}

// countAgain adds the job that counts stored flows again. Until the collector has the settings of this change, it stores flows by the
// old ones. So the rebuild ends after that moment, and begins only then.
func (tx *Tx) countAgain(in RoleRebuild) {
	tx.AtEnd(func(ctx context.Context, _ uint32) error {
		in.To = time.Now().UTC().Add(ahead)
		id, err := tx.Enqueue(ctx, "rebuild", in, "")
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE job SET run_at = $2 WHERE id = $1", id, in.To)
		return err
	})
}
