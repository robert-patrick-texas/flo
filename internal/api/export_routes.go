package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/pgjson"
)

const (
	exportKept    = 24 * time.Hour
	exportsOfOne  = 2 // that wait or run
	exportKind    = "export"
	exportsAtOnce = 4 // of everybody
)

// exportOrder is what the table keeps of a request. The file holds what this role may see.
type exportOrder struct {
	Role    model.AccountRole      `json:"role"`
	Request apitypes.ExportRequest `json:"request"`
}

// token gives the ID of the service token that asks, or 0.
func (c *call) token() int64 {
	id, _ := strconv.ParseInt(strings.TrimPrefix(c.who.Key, "token:"), 10, 64) // 0 for an account and for root
	return id
}

// exportName is what the browser calls the file. words says what is in it.
func exportName(in apitypes.ExportRequest, now time.Time) (string, error) {
	what, asked := "", 0
	for word, there := range map[string]bool{"traffic": in.Query.View != "", "flows": in.Flows.View != "", "conversations": in.Conversations.Time != model.TimeRange{}} {
		if there {
			what, asked = word, asked+1
		}
	}
	if asked != 1 {
		return "", apitypes.Invalid("An export needs one question.", "Give one of query, flows and conversations.")
	}
	return fmt.Sprintf("flo-%s-%s.%s", what, now.UTC().Format("2006-01-02-1504"), in.Format), nil
}

func (s *Server) createExport(c *call) (any, error) {
	in, err := read[apitypes.ExportRequest](c)
	if err != nil {
		return nil, err
	}
	name, err := exportName(in, s.Now())
	if err != nil {
		return nil, err
	}
	order, err := json.Marshal(exportOrder{c.who.Role, in})
	if err != nil {
		return nil, err
	}
	who, id := c.actor(), int64(0)
	err = pgx.BeginFunc(c.ctx(), s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(c.ctx(), "SELECT pg_advisory_xact_lock(hashtext('flo exports'))"); err != nil { // two at once would both find room
			return err
		}
		if err := s.roomForExport(c.ctx(), tx, c); err != nil {
			return err
		}
		err := tx.QueryRow(c.ctx(), `WITH j AS (INSERT INTO job (kind, created_by, actor) VALUES ($1, $2, $4) RETURNING id)
			INSERT INTO export (account_id, token_id, actor, job_id, request, file_name) SELECT $2, $3, $4, j.id, $5, $6 FROM j RETURNING id`,
			exportKind, who.ID(), model.OrNil(c.token()), who.Shown(), order, name).Scan(&id)
		if err != nil {
			return err
		}
		return audit.Write(c.ctx(), tx, audit.Entry{Who: who, Action: audit.Exported, Kind: exportKind, ObjectID: strconv.FormatInt(id, 10), Name: name, After: map[string]any{"question": question(in)}})
	})
	if err != nil {
		return nil, err
	}
	f := focusOf(slices.Concat(in.Query.Selection, in.Flows.Selection, in.Conversations.Selection), strings.TrimSpace(in.Query.Search+" "+in.Flows.Search+" "+in.Conversations.Search))
	s.searches.focus(c, f)
	s.searches.saw(c, s.Questions.Watched(c.ctx(), c.who.Viewer, f)...)
	s.exports.look()
	return s.export(c, id)
}

// question is what the audit keeps of an export. A selection can have thousands of values.
func question(in apitypes.ExportRequest) any {
	const most = 4096
	if raw, err := json.Marshal(in); err != nil || len(raw) > most {
		return "too large for the audit"
	}
	return in
}

// roomForExport refuses a third export of one person, and any when the files use up their space.
func (s *Server) roomForExport(ctx context.Context, tx pgx.Tx, c *call) error {
	var mine int
	var used int64
	var next *time.Time
	err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE j.state IN ('waiting', 'running') AND `+ownExport+`), coalesce(sum(x.bytes), 0), min(x.at) FILTER (WHERE x.bytes > 0)
		FROM export x JOIN job j ON j.id = x.job_id`, c.owner()).Scan(&mine, &used, &next)
	if err != nil {
		return err
	}
	if mine >= exportsOfOne {
		return apitypes.Problem{Code: "too_many", Status: http.StatusTooManyRequests, Title: "Two of your exports are not done yet.", Next: "Wait until one is done."}
	}
	if used >= s.Config().Size("query.export_total") {
		when := "Try again later."
		if next != nil {
			when = "The next file goes at " + next.Add(exportKept).UTC().Format("15:04 on January 2") + " (UTC). An admin can raise query.export_total."
		}
		return apitypes.Problem{Code: "too_many", Status: http.StatusTooManyRequests, Title: "The space for exports is used up.", Next: when}
	}
	return nil
}

// ownExport is a condition: the person, token or root who asks has started the export x.
const ownExport = "x.account_id IS NOT DISTINCT FROM @account AND x.token_id IS NOT DISTINCT FROM @token AND x.actor = @actor"

func (c *call) owner() pgx.NamedArgs {
	who := c.actor()
	return pgx.NamedArgs{"account": who.ID(), "token": model.OrNil(c.token()), "actor": who.Shown(), "id": c.id()}
}

func (s *Server) getExport(c *call) (any, error) { return s.export(c, c.id()) }

func (s *Server) export(c *call, id int64) (*apitypes.Export, error) {
	args := c.owner()
	args["id"] = id
	rows, err := s.DB.Query(c.ctx(), `SELECT to_jsonb(q) FROM (SELECT x.id, CASE j.state WHEN 'cancelled' THEN 'failed' ELSE j.state END AS state, j.progress, x.file_name,
		coalesce(x.rows, 0) AS rows, coalesce(x.bytes, 0) AS bytes, CASE j.state WHEN 'cancelled' THEN 'An admin stopped it.' ELSE j.error END AS error, x.at + interval '24 hours' AS expires_at
		FROM export x JOIN job j ON j.id = x.job_id WHERE x.id = @id AND x.at > now() - interval '24 hours' AND `+ownExport+`) q`, args)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectExactlyOneRow(rows, pgjson.Row[apitypes.Export])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apitypes.NotFound("export")
	}
	return &out, err
}

func (s *Server) getExportFile(c *call) (any, error) {
	x, err := s.export(c, c.id())
	if err != nil {
		return nil, err
	}
	if x.State != apitypes.ExportStateDone {
		return nil, apitypes.Problem{Code: "not_ready", Status: http.StatusNotFound, Title: "The file is not there: the export is " + string(x.State) + ".", Next: cmp.Or(x.Error, "Ask again when it is done.")}
	}
	var role model.AccountRole
	if err := s.DB.QueryRow(c.ctx(), "SELECT request->>'role' FROM export WHERE id = $1", x.Id).Scan(&role); err != nil {
		return nil, err
	}
	if !c.who.Role.Allows(role) {
		return nil, apitypes.Problem{Code: "refused", Status: http.StatusForbidden, Role: role, Title: "The file was made when you had another role.", Next: "Start the export again."}
	}
	f, err := os.Open(s.exports.path(x.Id, x.FileName))
	if err != nil {
		s.Log.Error("the file of an export is gone", "export", x.Id, "error", err)
		return nil, apitypes.NotFound("file any more")
	}
	defer f.Close()
	_ = http.NewResponseController(c.w).SetWriteDeadline(time.Now().Add(downloadTime))
	c.w.Header().Set("Content-Type", "application/octet-stream")
	c.w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": x.FileName}))
	http.ServeContent(c.w, c.r, "", time.Time{}, f)
	return sent{}, nil
}

// downloadTime is enough for the largest file over a slow line.
const downloadTime = 2 * time.Hour
