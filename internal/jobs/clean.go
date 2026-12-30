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

// namesKept is longer than worker.names_kept can be: a host with traffic has its name asked for again before that.
const namesKept = 120 * 24 * time.Hour

// TrimImports keeps the content and the plan of the newest 20 imports of each source and kind. An older one that nobody applied is out
// of date.
const TrimImports = `UPDATE import SET state = CASE WHEN state IN ('checking', 'planned') THEN 'dropped' ELSE state END, content = NULL, plan = NULL WHERE (content IS NOT NULL OR plan IS NOT NULL)
	AND id IN (SELECT id FROM (SELECT id, row_number() OVER (PARTITION BY source_id, kind ORDER BY id DESC) AS n FROM import) q WHERE n > 20)`

// CleanJob is the kind of the job that removes old rows, once a day.
const CleanJob = "clean"

// Kinds gives that job.
func (c *Clean) Kinds() map[string]model.JobFunc {
	return map[string]model.JobFunc{CleanJob: func(ctx context.Context, _ []byte, _ func(float64)) (any, error) { return c.run(ctx) }}
}

// clockIsSure says whether the job also ran about a day ago. By a clock that is far ahead every row would be too old, and only a backup
// would bring it back: so nothing goes before flo has worked for a day at that time. docs/design/data-model.md has the same for flows.
const clockIsSure = "SELECT EXISTS (SELECT FROM job WHERE kind = $1 AND ended_at BETWEEN now() - interval '2 days' AND now() - interval '12 hours')"

func (c *Clean) run(ctx context.Context) (any, error) {
	var sure bool
	if err := c.DB.QueryRow(ctx, clockIsSure, CleanJob).Scan(&sure); err != nil {
		return nil, Again(err, 10*time.Minute)
	}
	if !sure {
		return Result{Summary: "Nothing was removed, because this job did not run yesterday: flo was off or is new, or the clock of this server was wrong. The run of tomorrow removes old rows."}, nil
	}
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
		{"contents of imports", TrimImports, nil},
		{"sessions", "DELETE FROM session WHERE expires_at < now()", nil},
		// Package auth holds their number down while people try. This is for the time after.
		{"failed sign-ins", "DELETE FROM sign_in_failure WHERE last_at < now() - interval '1 day'", nil},
		{"shares", "DELETE FROM share WHERE coalesce(opened_at, at) < now() - interval '1 year'", nil},
		{"looked-up host names", "DELETE FROM host_name WHERE looked_up_at < now() - $1::interval", []any{namesKept}},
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
