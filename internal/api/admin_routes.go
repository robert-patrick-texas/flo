package api

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/pgjson"
	"github.com/robert-patrick-texas/flo/internal/query"
)

func init() { add((*Server).adminRoutes) }

func (s *Server) adminRoutes() handlers {
	st, h := s.Settings, handlers{}
	crud(h, "Account", "Accounts", st.Accounts, kind[apitypes.Account]{})
	h["setPassword"] = func(c *call) (any, error) {
		in, err := read[apitypes.NewPassword](c)
		if err != nil {
			return nil, err
		}
		return nil, s.Auth.SetPassword(c.ctx(), c.actor(), c.id(), in)
	}
	h["listTokens"] = func(c *call) (any, error) {
		items, err := s.Auth.Tokens(c.ctx(), c.actor())
		return &listOf[apitypes.Token]{Items: items, Total: int64(len(items))}, err
	}
	h["createToken"] = func(c *call) (any, error) {
		in, err := read[apitypes.TokenInput](c)
		if err != nil {
			return nil, err
		}
		return s.Auth.NewToken(c.ctx(), c.actor(), in)
	}
	h["deleteToken"] = func(c *call) (any, error) { return nil, s.Auth.EndToken(c.ctx(), c.actor(), c.id()) }
	h["listSettingsVersions"] = func(c *call) (any, error) {
		return st.Versions(c.ctx(), c.actor(), c.text("cursor"), int(c.number("limit")), s.loaded(c))
	}
	h["restoreSettings"] = func(c *call) (any, error) {
		if c.id() >= 1<<32 {
			return nil, apitypes.NotFound("version")
		}
		return c.changed(st.Restore(c.ctx(), c.actor(), uint32(c.id()), c.dry()))
	}
	h["listDisabled"] = func(c *call) (any, error) {
		items, err := st.Disabled(c.ctx(), c.actor(), c.text("kind"), int(c.number("older_than_days")))
		return &listOf[apitypes.Disabled]{Items: items, Total: int64(len(items))}, err
	}
	h["changeDisabled"] = func(c *call) (any, error) {
		in, err := read[apitypes.DisabledAction](c)
		if err != nil {
			return nil, err
		}
		return st.ChangeDisabled(c.ctx(), c.actor(), in, c.dry())
	}
	h["listAudit"] = func(c *call) (any, error) {
		return st.Audit(c.ctx(), c.actor(), audit.Filter{Find: c.text("find"), Kind: c.text("kind"), Action: c.text("action"), By: c.text("by"), From: c.moment("from"), To: c.moment("to"),
			Cursor: c.text("cursor"), Limit: int(c.number("limit"))})
	}
	h["getToolLinks"] = func(c *call) (any, error) { return st.ToolLinks(c.ctx()) }
	h["setToolLinks"] = func(c *call) (any, error) {
		in, err := read[apitypes.ToolLinks](c)
		if err != nil {
			return nil, err
		}
		in.Revision = c.number("revision")
		return st.SetToolLinks(c.ctx(), c.actor(), in)
	}
	h["listOptions"], h["listPageUse"] = s.options, s.pageUse
	h["listJobs"], h["getJob"], h["cancelJob"] = s.jobs, s.job, s.cancelJob
	return h
}

// loaded is the version of the settings that the collector uses. 0: not known.
func (s *Server) loaded(c *call) uint32 {
	a := &query.Args{}
	rows, err := rowsOf[struct{ Version uint32 }](c.ctx(), s, c.who.Viewer, "SELECT argMax(settings, time) AS Version FROM collector_1m WHERE collector = "+a.Number(int64(s.Config().Int("node.collector")))+" AND time >= "+a.Moment(s.Now().Add(-day)), a)
	if err != nil || len(rows) != 1 {
		return 0
	}
	return rows[0].Version
}

// options gives each line of the configuration as it is in force. None holds a secret: only the name of a file.
func (s *Server) options(*call) (any, error) {
	c, out := s.Config(), &listOf[apitypes.Option]{Items: []apitypes.Option{}}
	for _, o := range config.Options() {
		out.Items = append(out.Items, apitypes.Option{Key: o.Key, Value: optionText(c, o), Default: defaultText(o), From: c.From(o.Key), Description: o.Description})
	}
	out.Total = int64(len(out.Items))
	return out, nil
}

// optionText writes a value as /etc/flo has it.
func optionText(c *config.Config, o config.Option) string {
	switch o.Type {
	case "bool":
		return strconv.FormatBool(c.Bool(o.Key))
	case "int":
		return strconv.Itoa(c.Int(o.Key))
	case "size":
		return inUnits(c.Size(o.Key), []unit{{1 << 40, " TB"}, {1 << 30, " GB"}, {1 << 20, " MB"}, {1 << 10, " KB"}, {1, " B"}})
	case "duration":
		return inUnits(int64(c.Duration(o.Key)), []unit{{int64(day), "d"}, {int64(time.Hour), "h"}, {int64(time.Minute), "m"}, {int64(time.Second), "s"}})
	case "list":
		return strings.Join(c.List(o.Key), ", ")
	}
	return c.Text(o.Key)
}

func defaultText(o config.Option) string {
	if list, ok := o.Default.([]any); ok {
		words := make([]string, len(list))
		for i, x := range list {
			words[i] = fmt.Sprint(x)
		}
		return strings.Join(words, ", ")
	}
	return fmt.Sprint(o.Default)
}

type unit struct {
	size int64
	word string
}

// inUnits takes the largest unit that divides a value.
func inUnits(n int64, units []unit) string {
	for _, u := range units {
		if n >= u.size && n%u.size == 0 {
			return strconv.FormatInt(n/u.size, 10) + u.word
		}
	}
	return "0" + units[len(units)-1].word
}

// jobRows gives a job in the form of the contract. A job that repeats says when it was good last.
const jobRows = `SELECT to_jsonb(q) FROM (SELECT j.id, j.kind, j.state, j.progress, coalesce(j.result->>'summary', '') AS summary, j.error, coalesce(a.name, j.actor, 'flo') AS by, j.created_at, j.started_at, j.ended_at,
	CASE WHEN j.unique_key = 'repeat' THEN (SELECT max(g.ended_at) FROM job g WHERE g.kind = j.kind AND g.state = 'done') END AS last_good_at
	FROM job j LEFT JOIN account a ON a.id = j.created_by WHERE `

func (s *Server) jobs(c *call) (any, error) {
	args := pgx.NamedArgs{"kind": c.text("kind"), "state": c.text("state"), "before": nil, "limit": cmp.Or(c.number("limit"), usualPage) + 1}
	const where = "(@kind = '' OR j.kind = @kind) AND (@state = '' OR j.state = @state)"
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

// createRebuild starts the correction of stored flows. The dry run says how many records change, where flo can know that before.
func (s *Server) createRebuild(c *call) (any, error) {
	in, err := read[apitypes.Rebuild](c)
	if err != nil {
		return nil, err
	}
	var wrong []apitypes.FieldProblem
	bad := func(is bool, field, message string) {
		if is {
			wrong = append(wrong, apitypes.FieldProblem{Field: field, Message: message})
		}
	}
	needsID := slices.Contains([]apitypes.RebuildKind{"tag", "tag-add", "tag-remove", "role", "range"}, in.Kind)
	bad(!in.From.Before(in.To), "to", "comes before from")
	bad(in.To.After(s.Now()), "to", "is in the future")
	bad(needsID && in.Id == 0, "id", "is missing: which tag, interface or range?")
	bad(in.Kind == "tag-add" && strings.TrimSpace(in.Match) == "", "match", "is missing: write a search that finds the flows")
	bad(!c.dry() && strings.TrimSpace(in.Reason) == "", "reason", "is missing: the audit keeps it")
	if err := apitypes.Mistakes(wrong); err != nil {
		return nil, err
	}
	if c.dry() {
		return s.rebuildEffect(c, in)
	}
	var id int64
	err = pgx.BeginFunc(c.ctx(), s.DB, func(tx pgx.Tx) error {
		var running bool
		if err := tx.QueryRow(c.ctx(), "SELECT pg_advisory_xact_lock(hashtext('flo rebuild')) IS NULL, EXISTS (SELECT FROM job WHERE kind = 'rebuild' AND coalesce(created_by::text, actor) IS NOT NULL AND state IN ('waiting', 'running'))").Scan(nil, &running); err != nil {
			return err
		}
		if running {
			return apitypes.Problem{Code: "busy", Status: http.StatusConflict, Title: "Another rebuild is not done yet.", Next: "Wait for its end. flo jobs shows it."}
		}
		if err := tx.QueryRow(c.ctx(), "INSERT INTO job (kind, input, created_by, actor) VALUES ('rebuild', $1, $2, $3) RETURNING id", in, c.actor().ID(), c.actor().Shown()).Scan(&id); err != nil {
			return err
		}
		who := c.actor()
		who.Reason = in.Reason
		return audit.Write(c.ctx(), tx, audit.Entry{Who: who, Action: audit.Corrected, Kind: string(in.Kind), ObjectID: strconv.FormatInt(in.Id, 10), Name: "stored flows", After: map[string]any{"from": in.From, "to": in.To, "match": in.Match}})
	})
	return apitypes.JobRef{JobId: id}, err
}

func (s *Server) rebuildEffect(c *call, in apitypes.Rebuild) (any, error) {
	e := &apitypes.Effect{Summary: fmt.Sprintf("Stored flows from %s to %s are looked at again.", in.From.UTC().Format("2006-01-02 15:04"), in.To.UTC().Format("2006-01-02 15:04 MST")), Warnings: []string{}, UsedBy: []apitypes.Ref{}}
	if in.Kind != "role" {
		e.Warnings = append(e.Warnings, "How many records change is known only when the job is done.")
		return e, nil
	}
	for _, x := range s.Settings.Current().Interfaces {
		if int64(x.ID) == in.Id {
			s.otherwise(c, e, []int64{in.Id}, x.Role.String(), in.From, in.To)
			return e, nil
		}
	}
	return nil, apitypes.NotFound("interface")
}
