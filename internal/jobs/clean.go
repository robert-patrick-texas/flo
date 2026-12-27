package jobs

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Clean says how long the rows stay that only grow in number. contract/postgres has the rules, beside each table. flo-api removes
// the exports itself: their files are its own.
type Clean struct {
	DB    *pgxpool.Pool
	Audit func() time.Duration // retention.audit_days: also for searches, imports, closed alerts and page views
}

const (
	maxFailures = 100_000 // rows of sign_in_failure
	plansKept   = 20      // of each source and kind
	namesKept   = 90 * 24 * time.Hour
)

// CleanJob is the kind of the job that removes old rows, once a day.
const CleanJob = "clean"

// Kinds gives that job.
func (c *Clean) Kinds() map[string]model.JobFunc {
	return map[string]model.JobFunc{CleanJob: func(ctx context.Context, _ []byte, _ func(float64)) (any, error) { return c.run(ctx) }}
}

func (c *Clean) run(ctx context.Context) (any, error) {
	audit := c.Audit()
	rows := int64(0)
	for _, x := range []struct {
		what, sql string
		args      []any
	}{
		{"audit", "DELETE FROM audit WHERE at < now() - $1::interval", []any{audit}},
		{"searches", "DELETE FROM search_log WHERE at < now() - $1::interval", []any{audit}},
		{"page views", "DELETE FROM page_view WHERE day < (now() - $1::interval)::date", []any{audit}},
		{"uses of disabled things", "DELETE FROM use_of_disabled WHERE day < (now() - $1::interval)::date", []any{audit}},
		{"alerts", "DELETE FROM alert WHERE closed_at < now() - $1::interval", []any{audit}},
		{"imports", "DELETE FROM import WHERE at < now() - $1::interval AND state NOT IN ('checking', 'planned')", []any{audit}},
		{"imports that nobody applied", "UPDATE import SET state = 'dropped' WHERE state = 'planned' AND at < now() - interval '30 days'", nil},
		{"contents of imports", `UPDATE import SET content = NULL, plan = NULL WHERE (content IS NOT NULL OR plan IS NOT NULL) AND state NOT IN ('checking', 'planned')
			AND id IN (SELECT id FROM (SELECT id, row_number() OVER (PARTITION BY source_id, kind ORDER BY id DESC) AS n FROM import) q WHERE n > $1)`, []any{plansKept}},
		{"sessions", "DELETE FROM session WHERE expires_at < now()", nil},
		{"failed sign-ins", "DELETE FROM sign_in_failure WHERE last_at < now() - interval '1 day'", nil},
		{"failed sign-ins", "DELETE FROM sign_in_failure WHERE (sign_in, address) IN (SELECT sign_in, address FROM sign_in_failure ORDER BY last_at DESC, sign_in, address OFFSET $1)", []any{maxFailures}},
		{"shares", "DELETE FROM share WHERE coalesce(opened_at, at) < now() - interval '1 year'", nil},
		{"host names", "DELETE FROM host_name WHERE looked_up_at < now() - $1::interval", []any{namesKept}},
		{"jobs", `DELETE FROM job j WHERE ended_at < now() - interval '30 days' AND NOT EXISTS (SELECT FROM export e WHERE e.job_id = j.id)
			AND id NOT IN (SELECT max(id) FROM job WHERE state = 'done' AND unique_key IS NOT NULL GROUP BY kind, unique_key)`, nil},
	} {
		tag, err := c.DB.Exec(ctx, x.sql, x.args...)
		if err != nil {
			return nil, Again(fmt.Errorf("old rows cannot be removed (%s): %w", x.what, err), 10*time.Minute)
		}
		rows += tag.RowsAffected()
	}
	return Result{Summary: fmt.Sprintf("%d old rows are gone.", rows)}, nil
}
