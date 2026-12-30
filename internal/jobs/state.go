package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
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

// ports finds the interfaces that a correction of roles names: a person gives one as id, and flo a list. They are the only numbers of an
// input. Without one it is every router.
const ports = `'$.*[*] ? (@ > 0)'`

// later says in SQL that the correction n was good, that it ran after the correction j, and that it did the same kind of work over all of its
// time. One of them can wait and try again while others run, so its end says when it ran, and not its number. A date of the future says
// nothing: the clock was ahead then.
const later = `n.kind = j.kind AND n.unique_key IS NULL AND n.state = 'done' AND CASE WHEN greatest(n.ended_at, j.ended_at) > now() THEN n.id > j.id ELSE n.ended_at > j.ended_at END
	AND n.input->>'kind' IS NOT DISTINCT FROM j.input->>'kind' AND (n.input->>'from')::timestamptz <= (j.input->>'from')::timestamptz AND (n.input->>'to')::timestamptz >= (j.input->>'to')::timestamptz`

// Unmended says in SQL that the job j failed, and that its work was not done since. Work with a key: its newest run that ended is this one. A
// correction of stored flows has no key. A later one mends it when it did all that this one would have done, as choose in
// internal/jobs/rebuild has it: all categories, the same thing, or the marks of each router that this one names. Of a router it takes one
// interface to do them all. Two routers of one site are not the same: one of them can have moved since. Each interface is looked up by its
// key: PostgreSQL expects a thousand in a list, and would read the whole table for a join.
const Unmended = `j.state = 'failed' AND CASE
	WHEN j.unique_key IS NOT NULL THEN j.id IN (SELECT max(id) FROM job WHERE state IN ('done', 'failed') AND unique_key IS NOT NULL GROUP BY kind, unique_key)
	WHEN EXISTS (SELECT FROM job n WHERE ` + later + ` AND CASE j.input->>'kind' WHEN 'category' THEN true
		WHEN 'role' THEN (n.input->'id', n.input->'interfaces') IS NOT DISTINCT FROM (j.input->'id', j.input->'interfaces') OR NOT jsonb_path_exists(n.input, ` + ports + `)
		ELSE (n.input->'id', n.input->'match') IS NOT DISTINCT FROM (j.input->'id', j.input->'match') END) THEN false
	WHEN j.input->>'kind' = 'role' AND jsonb_path_exists(j.input, ` + ports + `) THEN EXISTS (
		SELECT (SELECT router_id FROM interface WHERE id = x::bigint) FROM jsonb_path_query(j.input, ` + ports + `) x
		EXCEPT SELECT router_id FROM interface WHERE id = ANY (ARRAY(SELECT x::bigint FROM job n CROSS JOIN jsonb_path_query(n.input, ` + ports + `) x WHERE ` + later + `)))
	ELSE true END`

// Failed says in words that a correction of stored flows failed, and which one, or nothing. Everybody reads it. So it has the reason that flo
// wrote, always beside a list of interfaces, and not the one that a person typed: the audit has that, for admins.
func Failed(ctx context.Context, db *pgxpool.Pool) (string, error) {
	var id int64
	var in apitypes.Rebuild
	var own bool
	var fault string
	err := db.QueryRow(ctx, "SELECT j.id, j.input, j.input ? 'interfaces', coalesce(j.error, '') FROM job j WHERE j.kind = 'rebuild' AND "+Unmended+" ORDER BY j.id DESC LIMIT 1").Scan(&id, &in, &own, &fault)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !own {
		in.Reason = "as the audit has it"
	}
	return fmt.Sprintf("The correction of stored flows failed (job %d), so totals can be wrong. Start the same one again: %s, %s to %s, %s. %s",
		id, in.Kind, in.From.UTC().Format(time.RFC3339), in.To.UTC().Add(time.Second-1).Format(time.RFC3339), in.Reason, fault), nil
}
