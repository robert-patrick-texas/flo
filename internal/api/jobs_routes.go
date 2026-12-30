package api

import (
	"cmp"
	"errors"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/pgjson"
)

// jobRows gives a job in the form of the contract. A job that repeats says when it was good last.
const jobRows = `SELECT to_jsonb(q) FROM (SELECT j.id, j.kind, j.state, j.progress, coalesce(j.result->>'summary', '') AS summary, j.error, coalesce(a.name, j.actor, 'flo') AS by, j.created_at, j.started_at, j.ended_at,
	CASE WHEN j.unique_key = 'repeat' THEN ` + jobs.LastGood + ` END AS last_good_at
	FROM job j LEFT JOIN account a ON a.id = j.created_by WHERE `

// jobs gives a list of jobs, the newest first. The view notable has what waits or runs, what a person asked for, and the newest failure of
// what was not good since.
func (s *Server) jobs(c *call) (any, error) {
	args := pgx.NamedArgs{"kind": c.text("kind"), "state": c.text("state"), "before": nil, "limit": cmp.Or(c.number("limit"), usualPage) + 1}
	where := "(@kind = '' OR j.kind = @kind) AND (@state = '' OR j.state = @state)"
	if c.text("view") == "notable" {
		where += " AND (j.state IN ('waiting', 'running') OR " + jobs.ByPerson + " OR " + jobs.Unmended + ")"
	}
	out := &listOf[apitypes.Job]{}
	if err := s.DB.QueryRow(c.ctx(), "SELECT count(*) FROM job j WHERE "+where, args).Scan(&out.Total); err != nil {
		return nil, err
	}
	if text := c.text("cursor"); text != "" {
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return nil, apitypes.BadCursor()
		}
		args["before"] = n
	}
	rows, err := s.DB.Query(c.ctx(), jobRows+where+" AND (@before::bigint IS NULL OR j.id < @before) ORDER BY j.id DESC LIMIT @limit) q", args)
	if err != nil {
		return nil, err
	}
	if out.Items, err = pgx.AppendRows([]apitypes.Job{}, rows, pgjson.Row[apitypes.Job]); err != nil {
		return nil, err
	}
	if limit := int(args["limit"].(int64)) - 1; len(out.Items) > limit {
		out.Items = out.Items[:limit]
		out.Next = strconv.FormatInt(out.Items[limit-1].Id, 10)
	}
	return out, nil
}

// routineKinds gives one row for each kind of routine work, those whose newest run failed and is not mended first. A good run counts whoever
// asked for it: it shows that the work can be done. It may be older than the others, because flo keeps the last good one.
const routineKinds = `SELECT to_jsonb(q) FROM (SELECT k.kind, k.runs, k.failed, k.running, coalesce(j.started_at, j.created_at) AS last_at, k.last_good_at, CASE WHEN ` + jobs.Unmended + ` THEN j.error END AS error
	FROM (SELECT kind, max(id) FILTER (WHERE routine) AS newest, count(*) FILTER (WHERE routine) AS runs, count(*) FILTER (WHERE routine AND state = 'failed') AS failed,
		bool_or(state = 'running') FILTER (WHERE routine) AS running, max(ended_at) FILTER (WHERE state = 'done' AND ended_at <= now()) AS last_good_at
		FROM (SELECT j.*, j.created_at > now() - interval '30 days' AND NOT ` + jobs.ByPerson + ` AS routine FROM job j) j GROUP BY kind) k JOIN job j ON j.id = k.newest) q
	ORDER BY q.error IS NULL, q.kind`

func (s *Server) jobKinds(c *call) (any, error) {
	rows, err := s.DB.Query(c.ctx(), routineKinds)
	if err != nil {
		return nil, err
	}
	items, err := pgx.AppendRows([]apitypes.JobKind{}, rows, pgjson.Row[apitypes.JobKind])
	return &listOf[apitypes.JobKind]{Items: items, Total: int64(len(items))}, err
}

func (s *Server) job(c *call) (any, error) {
	rows, err := s.DB.Query(c.ctx(), jobRows+"j.id = $1) q", c.id())
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectExactlyOneRow(rows, pgjson.Row[apitypes.Job])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apitypes.NotFound("job")
	}
	return out, err
}

// cancelJob marks a job as stopped. Who runs it sees that with its next sign of life, and ends.
func (s *Server) cancelJob(c *call) (any, error) {
	return nil, pgx.BeginFunc(c.ctx(), s.DB, func(tx pgx.Tx) error {
		var kind, state string
		err := tx.QueryRow(c.ctx(), "SELECT kind, state FROM job WHERE id = $1 FOR UPDATE", c.id()).Scan(&kind, &state)
		if errors.Is(err, pgx.ErrNoRows) {
			return apitypes.NotFound("job")
		}
		if err != nil {
			return err
		}
		if state != "waiting" && state != "running" {
			return apitypes.Problem{Code: "ended", Status: http.StatusConflict, Title: "The job has ended already: " + state + ".", Next: "There is nothing to stop."}
		}
		if _, err := tx.Exec(c.ctx(), "UPDATE job SET state = 'cancelled', ended_at = now() WHERE id = $1", c.id()); err != nil {
			return err
		}
		return audit.Write(c.ctx(), tx, audit.Entry{Who: c.actor(), Action: audit.Changed, Kind: "job", ObjectID: strconv.FormatInt(c.id(), 10), Name: kind, After: map[string]any{"state": "cancelled"}})
	})
}
