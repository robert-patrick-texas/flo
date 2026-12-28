package settings

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
)

// Audit gives who did what, newest first.
func (s *Store) Audit(ctx context.Context, who audit.Actor, f audit.Filter) (*apitypes.AuditEntryList, error) {
	if err := mayRead(who, "listAudit", f); err != nil {
		return nil, err
	}
	return audit.List(ctx, s.db, f)
}

func mayRead(who audit.Actor, operation string, f audit.Filter) error {
	if err := Check(who.Viewer, operation); err != nil {
		return err
	}
	return plainSearch(f.Find + f.Kind + f.Action + f.By)
}

// AuditFile gives the entries that match to add, newest first, until it says that there is no more room. It says how many match in all.
func (s *Store) AuditFile(ctx context.Context, who audit.Actor, f audit.Filter, add func(apitypes.AuditEntry) bool) (total int64, err error) {
	if err := mayRead(who, "getAuditFile", f); err != nil {
		return 0, err
	}
	if total, err = audit.Count(ctx, s.db, f); err != nil {
		return 0, err
	}
	f.Limit = audit.MaxPage
	for {
		items, next, err := audit.Page(ctx, s.db, f)
		if err != nil {
			return 0, err
		}
		for _, e := range items {
			if !add(e) {
				return total, nil
			}
		}
		if next == "" {
			return total, nil
		}
		f.Cursor = next
	}
}

// ClearAudit removes what is older than a time from the audit and from the log of searches. The entry about it goes into the same
// transaction (docs/DECISIONS.md, D-31).
func (s *Store) ClearAudit(ctx context.Context, who audit.Actor, in apitypes.AuditClearing, dry bool) (out *apitypes.AuditCleared, err error) {
	if err := Check(who.Viewer, "clearAudit"); err != nil {
		return nil, err
	}
	var m mistakes
	m.text("reason", &in.Reason, 0)
	if in.Reason == "" && !dry {
		m.add("reason", "is missing: the audit keeps it")
	}
	who.Reason = in.Reason
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var future bool // by the clock that dates the entries
		if err := tx.QueryRow(ctx, "SELECT $1::timestamptz > now()", in.Before).Scan(&future); err != nil {
			return err
		}
		if future {
			m.add("before", "is in the future")
		}
		if err := m.problem(); err != nil {
			return err
		}
		out, err = audit.Clear(ctx, tx, who, in.Before, dry)
		return err
	})
	return out, err
}
