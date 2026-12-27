package jobs

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/format"
)

// Held says that a correction of stored flows holds up what the collector measured since newest, its last stored minute. Then that waits
// in the spool, as the new flows do. flod ends a hold after control.MaxHold.
func Held(ctx context.Context, db *pgxpool.Pool, newest, now time.Time) (held bool, err error) {
	if now.Sub(newest) > control.MaxHold {
		return false, nil
	}
	const begun = 5 * time.Minute // newest is a minute or two old when the job begins, and it arrives a little later
	err = db.QueryRow(ctx, "SELECT EXISTS (SELECT FROM job WHERE kind = 'rebuild' AND state = 'running' AND beat_at > now() - $1::interval AND created_at < $2)", stale, newest.Add(begun)).Scan(&held)
	return held, err
}

// idle is how long the worker may leave a rule or a job alone. It judges the slowest rules every 5 minutes.
const idle = 10 * time.Minute

// Stopped says in words that flo-worker does not work, or nothing. It judges each alert rule all the time, and takes each job that waits
// unless others run.
func Stopped(ctx context.Context, db *pgxpool.Pool) (string, error) {
	var seconds float64
	err := db.QueryRow(ctx, `SELECT coalesce(extract(epoch FROM greatest(
		now() - (SELECT max(greatest(r.updated_at, c.checked_at)) FROM alert_rule r LEFT JOIN alert_check c ON c.rule_id = r.id WHERE r.deleted_at IS NULL AND r.disabled_at IS NULL),
		now() - (SELECT min(run_at) FROM job WHERE state = 'waiting' AND NOT EXISTS (SELECT FROM job WHERE state = 'running' AND beat_at > now() - $1::interval)))), 0)::float8`, stale).Scan(&seconds)
	long := time.Duration(seconds) * time.Second
	if err != nil || long < idle {
		return "", err
	}
	return "flo-worker has done nothing for " + format.Length(long) + ": no alert rule is judged, and no import runs. On the server: systemctl status flo-worker.", nil
}
