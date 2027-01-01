package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const limitKind = "check-limit" // of the audit

// CheckLimits gives the numbers by which flo judges a new router and a tunnel (D-84), and the revision of the whole list.
func (s *Store) CheckLimits(ctx context.Context) (*apitypes.CheckLimits, error) {
	stored, revision, err := checkLimits(ctx, s.db)
	all := model.LimitsOf(stored).List()
	return &apitypes.CheckLimits{Items: all, Total: int64(len(all)), Revision: revision}, err
}

// checkLimits reads those that an admin changed.
func checkLimits(ctx context.Context, db querier) (stored map[model.LimitKey]int64, revision int64, err error) {
	var raw []byte
	err = db.QueryRow(ctx, "SELECT coalesce(jsonb_object_agg(key, value) FILTER (WHERE value IS NOT NULL), '{}'), coalesce(sum(revision), 0)::bigint FROM check_limit").Scan(&raw, &revision)
	if err != nil {
		return nil, 0, err
	}
	return stored, revision, json.Unmarshal(raw, &stored)
}

// SetCheckLimits changes some of them. They go out with the published settings, so each service judges by them at once.
func (s *Store) SetCheckLimits(ctx context.Context, who audit.Actor, revision int64, in apitypes.CheckLimitsInput) (*apitypes.CheckLimits, error) {
	if err := Check(who.Viewer, "setCheckLimits"); err != nil {
		return nil, err
	}
	to := map[model.LimitKey]*int64{}
	for _, x := range in.Items {
		if _, twice := to[model.LimitKey(x.Key)]; twice {
			return nil, apitypes.Mistakes([]apitypes.FieldProblem{{Field: x.Key, Message: "is there twice. Give it once"}})
		}
		to[model.LimitKey(x.Key)] = x.Value
	}
	_, err := s.Change(ctx, who, false, func(ctx context.Context, tx *Tx) error {
		stored, has, err := checkLimits(ctx, tx)
		if err != nil {
			return err
		}
		if has != revision {
			return wrongRevision("page")
		}
		old := model.LimitsOf(stored)
		now, err := old.Change(to)
		if err != nil {
			return err
		}
		return tx.putLimits(ctx, slices.Sorted(maps.Keys(to)), old, now)
	})
	if err != nil {
		return nil, err
	}
	return s.CheckLimits(ctx)
}

// putLimits stores what differs, with a line in the audit for each number.
func (tx *Tx) putLimits(ctx context.Context, keys []model.LimitKey, old, now model.Limits) error {
	var said []string
	for _, key := range keys {
		if old.Of(key) == now.Of(key) {
			continue
		}
		var value *int64 // NULL is the number that flo came with
		if v, ok := now.Changed()[key]; ok {
			value = &v
		}
		if _, err := tx.Exec(ctx, `INSERT INTO check_limit (key, value, updated_by) VALUES ($1, $2, $3)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, revision = check_limit.revision + 1, updated_at = now(), updated_by = EXCLUDED.updated_by`, string(key), value, tx.Who.ID()); err != nil {
			return err
		}
		entry := audit.Entry{Who: tx.Who, Action: audit.Changed, Kind: limitKind, ObjectID: string(key), Name: now.List(key)[0].Name, Before: map[string]any{"value": old.Of(key)}, After: map[string]any{"value": now.Of(key)}}
		if err := audit.Write(ctx, tx, entry); err != nil {
			return err
		}
		said = append(said, fmt.Sprintf("%s %d", key, now.Of(key)))
	}
	if len(said) > 0 {
		tx.publish = true
		tx.Say("Limits of checks: %s.", strings.Join(said, ", "))
	}
	return nil
}
