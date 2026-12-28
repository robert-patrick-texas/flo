package audit

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// Clear removes what is older than a time from the audit and from the log of searches, and writes an entry about it. Give it a
// transaction. A dry run only counts. An entry about an earlier clearing stays: else two of them would leave no trace of the first.
func Clear(ctx context.Context, tx pgx.Tx, who Actor, before time.Time, dry bool) (*apitypes.AuditCleared, error) {
	take := "DELETE FROM %s RETURNING at"
	if dry {
		take = "SELECT at FROM %s"
	}
	out := &apitypes.AuditCleared{Before: before.UTC()}
	var first, last *time.Time
	err := tx.QueryRow(ctx, "WITH a AS ("+fmt.Sprintf(take, "audit WHERE at < $1 AND action <> $2")+"), s AS ("+fmt.Sprintf(take, "search_log WHERE at < $1")+`), both_logs AS (SELECT at FROM a UNION ALL SELECT at FROM s)
		SELECT (SELECT count(*) FROM a), (SELECT count(*) FROM s), min(at), max(at) FROM both_logs`, before, Cleared).Scan(&out.Entries, &out.Searches, &first, &last)
	if err != nil {
		return nil, err
	}
	if first != nil {
		out.FirstAt, out.LastAt = first.UTC(), last.UTC()
	}
	if dry {
		return out, nil
	}
	after := map[string]any{"before": out.Before, "entries": out.Entries, "searches": out.Searches}
	if first != nil {
		after["first_at"], after["last_at"] = out.FirstAt, out.LastAt
	}
	return out, Write(ctx, tx, Entry{Who: who, Action: Cleared, Kind: "audit", Name: "Entries before " + out.Before.Format("2006-01-02 15:04 UTC"), After: after})
}
