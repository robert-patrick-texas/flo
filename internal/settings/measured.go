package settings

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/format"
)

// Asked is an interface about which flo has a proposal (D-78).
type Asked struct {
	ID      uint32
	Refused string // the way of measuring that an admin turned down, while the interface has the role of then
}

// Asked sorts some interfaces by their router and their name, and says what an admin turned down.
func (s *Store) Asked(ctx context.Context, ids []uint32) ([]Asked, error) {
	rows, err := s.db.Query(ctx, `SELECT x.id, coalesce(m.measured, '') FROM interface x JOIN router o ON o.id = x.router_id LEFT JOIN measured_refused m ON m.interface_id = x.id AND m.role = x.role
		WHERE x.id = ANY($1) AND x.deleted_at IS NULL ORDER BY `+natural("o.name")+", "+natural("x.name")+", x.id", ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Asked])
}

// SetMeasured confirms the proposal of flo for some interfaces, or turns it down. With a time in from, the stored flows are counted again from there
// on. The whole request is one line in the audit.
func (s *Store) SetMeasured(ctx context.Context, who audit.Actor, in apitypes.MeasuredChange, from time.Time, dry bool) (*Preview, error) {
	if err := Check(who.Viewer, "setMeasured"); err != nil {
		return nil, err
	}
	ids := slices.Compact(slices.Sorted(slices.Values(in.Interfaces)))
	return s.Change(ctx, who, dry, func(ctx context.Context, tx *Tx) error {
		var names []string
		var change []int64
		for _, id := range ids {
			x, err := s.Interfaces.one(ctx, tx, who.Viewer, id)
			if err != nil {
				return err
			}
			if !in.Dismiss && x.Measured == in.Measured {
				continue // somebody else confirmed it a moment ago
			}
			if change, names = append(change, id), append(names, x.Router.Name+" "+x.Name); !in.Dismiss && in.Measured == "leaving" {
				tx.warnLeaving(x, x.Role)
			}
		}
		if len(change) == 0 {
			return nil
		}
		name := format.Some(names, 5)
		if in.Dismiss {
			_, err := tx.Exec(ctx, `INSERT INTO measured_refused (interface_id, measured, role, refused_by) SELECT id, $2, role, $3 FROM interface WHERE id = ANY($1)
				ON CONFLICT (interface_id) DO UPDATE SET measured = EXCLUDED.measured, role = EXCLUDED.role, refused_at = now(), refused_by = EXCLUDED.refused_by`, change, string(in.Measured), who.ID())
			if err != nil {
				return err
			}
			tx.Say("Turned down for %s. flo proposes it again when the role changes.", many(len(change), "interface", "interfaces"))
			return audit.Write(ctx, tx, audit.Entry{Who: who, Action: audit.Changed, Kind: "interface", Name: name, After: map[string]any{"refused": string(in.Measured), "interfaces": names}})
		}
		if _, err := tx.Exec(ctx, "UPDATE interface SET measured = $2, revision = revision + 1, updated_at = now(), updated_by = $3 WHERE id = ANY($1)", change, string(in.Measured), who.ID()); err != nil {
			return err
		}
		tx.publish = true
		how, before := "easured as traffic arrives", apitypes.MeasuredLeaving // one that is measured as the request says is not in the list
		if in.Measured == "leaving" {
			how, before = "easured where traffic leaves", apitypes.MeasuredArriving
		}
		tx.Say("%s m%s.", many(len(change), "interface is", "interfaces are"), how)
		if !from.IsZero() {
			tx.countAgain(RoleRebuild{Interfaces: change, Rebuild: apitypes.Rebuild{Kind: apitypes.RebuildKindRole, From: from, Reason: "M" + how}})
		}
		return audit.Write(ctx, tx, audit.Entry{Who: who, Action: audit.Changed, Kind: "interface", Name: name, Before: map[string]any{"measured": string(before)}, After: map[string]any{"measured": string(in.Measured), "interfaces": names}})
	})
}
