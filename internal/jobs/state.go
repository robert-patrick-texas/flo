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

// ByPerson says in SQL that somebody asked for the job j. The rest is routine work: flo began it by itself.
const ByPerson = "num_nonnulls(j.created_by, j.actor) > 0"

// The same work is one kind with one key. One of it waits or runs at most, so the later run has the higher number, also when the clock was
// ahead for a time.

// LastGood gives in SQL when the work of the job j was good last. A date of the future does not count: the clock was ahead then.
const LastGood = `(SELECT g.ended_at FROM job g WHERE g.kind = j.kind AND g.unique_key = j.unique_key AND g.state = 'done' AND g.ended_at <= now() ORDER BY g.id DESC LIMIT 1)`

// Unmended says in SQL that the job j failed, and that it is the newest run of its work that ended. A correction of stored flows has no key:
// only a good one over the same time that ran after it mends it. One of them can wait and try again while others run, so its end says when it
// ran, and not its number. A date of the future says nothing: the clock was ahead then.
const Unmended = `j.state = 'failed' AND CASE WHEN j.unique_key IS NOT NULL
	THEN j.id IN (SELECT max(id) FROM job WHERE state IN ('done', 'failed') AND unique_key IS NOT NULL GROUP BY kind, unique_key)
	ELSE NOT EXISTS (SELECT FROM job n WHERE n.kind = j.kind AND n.unique_key IS NULL AND n.state = 'done' AND CASE WHEN greatest(n.ended_at, j.ended_at) > now() THEN n.id > j.id ELSE n.ended_at > j.ended_at END
		AND (n.input->>'from')::timestamptz <= (j.input->>'from')::timestamptz AND (n.input->>'to')::timestamptz >= (j.input->>'to')::timestamptz) END`

// Failed says in words that a correction of stored flows failed, or nothing.
func Failed(ctx context.Context, db *pgxpool.Pool) (string, error) {
	var text string
	err := db.QueryRow(ctx, `SELECT coalesce((SELECT 'The correction of stored flows failed (job ' || j.id || '), so totals can be wrong: start it again. ' || coalesce(j.error, '') FROM job j
		WHERE j.kind = 'rebuild' AND `+Unmended+` ORDER BY j.id DESC LIMIT 1), '')`).Scan(&text)
	return text, err
}
