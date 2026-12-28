package settings

import (
	"context"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/format"
)

// checkBehind refuses a site behind a firewall (D-64) that flo could not count, and warns where nothing would count it.
func (m *mistakes) checkBehind(ctx context.Context, tx *Tx, old *apitypes.Site, in *apitypes.SiteInput) error {
	if in.BehindId == nil {
		return nil
	}
	if old != nil && *in.BehindId == old.Id {
		m.add("behind_id", "names the site itself. Name the site that has the firewall")
		return nil
	}
	if err := m.exists(ctx, tx, "behind_id", "site", "site", in.BehindId); err != nil || len(*m) > 0 {
		return err
	}
	var gateway string
	var next *string // the site that the gateway itself lies behind
	var firewall bool
	if err := tx.QueryRow(ctx, `SELECT s.code, (SELECT b.code FROM site b WHERE b.id = s.behind_id), EXISTS (SELECT FROM router r JOIN interface i ON i.router_id = r.id
		WHERE r.site_id = s.id AND r.state = 'accepted' AND r.deleted_at IS NULL AND i.deleted_at IS NULL AND i.role = 'firewall') FROM site s WHERE s.id = $1`, *in.BehindId).Scan(&gateway, &next, &firewall); err != nil {
		return err
	}
	if next != nil {
		m.add("behind_id", "names %s, which lies behind the firewall of %s itself. Name %s", gateway, *next, *next)
		return nil
	}
	if !firewall {
		tx.Warn("No router of %s has an interface with the role firewall. Until one has it, nothing counts what %s sends.", gateway, in.Code)
	}
	if old == nil {
		return nil
	}
	return m.checkGateway(ctx, tx, old, in.Code, gateway)
}

// checkGateway looks at what the site has already: others behind it, or a router of its own.
func (m *mistakes) checkGateway(ctx context.Context, tx *Tx, old *apitypes.Site, code, gateway string) error {
	others, err := list[string](ctx, tx, "SELECT to_jsonb(code) FROM site WHERE behind_id = $1 AND deleted_at IS NULL ORDER BY code", old.Id)
	if err != nil {
		return err
	}
	if len(others) > 0 {
		m.add("behind_id", "cannot be given, because this site has the firewall that %s lies behind. Change that first", format.Some(others, 3))
		return nil
	}
	var own bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM router r JOIN interface i ON i.router_id = r.id WHERE r.site_id = $1 AND r.state = 'accepted' AND r.deleted_at IS NULL
		AND i.deleted_at IS NULL AND i.role IN ('hosts', 'cloud'))`, old.Id).Scan(&own)
	if own {
		tx.Warn("%s has a router of its own that counts what it sends. So the routers of %s do not count it again. What reaches %s without that router is in no total.", code, gateway, gateway)
	}
	return err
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
