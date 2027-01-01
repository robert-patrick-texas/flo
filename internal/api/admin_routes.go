package api

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/jobs/rebuild"
	"github.com/robert-patrick-texas/flo/internal/model"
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
	h["createToken"] = s.createToken
	h["deleteToken"] = func(c *call) (any, error) { return nil, s.Auth.EndToken(c.ctx(), c.actor(), c.id()) }
	h["listSettingsVersions"] = func(c *call) (any, error) {
		list, err := st.Versions(c.ctx(), c.actor(), c.text("cursor"), int(c.number("limit")), s.loaded(c))
		if err != nil {
			return nil, err
		}
		s.searches.saw(c, s.searches.listed(c, list)...)
		return list, nil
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
	h["listJobs"], h["listJobKinds"], h["getJob"], h["cancelJob"] = s.jobs, s.jobKinds, s.job, s.cancelJob
	return h
}

// loaded is the version of the settings that the collector uses. 0: not known.
func (s *Server) loaded(c *call) uint32 {
	a := &query.Args{}
	rows, err := query.Rows[struct{ Version uint32 }](c.ctx(), s.Questions, c.who.Viewer, "SELECT argMax(settings, time) AS Version FROM collector_1m WHERE collector = "+a.Number(int64(s.Config().Int("node.collector")))+" AND time >= "+a.Moment(s.Now().Add(-day))+" AND time <= "+a.Moment(s.Now()), a)
	if err != nil || len(rows) != 1 {
		return 0
	}
	return rows[0].Version
}

// options gives each line of the configuration as it is in force. None holds a secret: only the name of a file.
func (s *Server) options(*call) (any, error) {
	c, out := s.Config(), &listOf[apitypes.Option]{Items: []apitypes.Option{}}
	for _, o := range config.Options() {
		out.Items = append(out.Items, apitypes.Option{Key: o.Key, Value: c.Shown(o), Default: o.ShownDefault(), From: c.From(o.Key), Description: o.Description})
	}
	out.Total = int64(len(out.Items))
	return out, nil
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
	needsID := slices.Contains([]apitypes.RebuildKind{"tag", "tag-add", "tag-remove", "role", "range", "site"}, in.Kind)
	bad(!in.From.Before(in.To), "to", "comes before from")
	bad(in.To.After(s.Now()), "to", "is in the future")
	bad(needsID && in.Id == 0, "id", "is missing: which tag, interface, range or site?")
	bad(in.Kind == "tag-add" && strings.TrimSpace(in.Match) == "", "match", "is missing: write a search that finds the flows")
	bad(!c.dry() && strings.TrimSpace(in.Reason) == "", "reason", "is missing: the audit keeps it")
	if err := apitypes.Mistakes(wrong); err != nil {
		return nil, err
	}
	if in.Kind == "tag-add" {
		if err := rebuild.CanTag(c.ctx(), s.Questions, s.Settings.Current(), in.Match); err != nil {
			return nil, err
		}
	}
	if c.dry() {
		return s.rebuildEffect(c, in)
	}
	var id int64
	err = pgx.BeginFunc(c.ctx(), s.DB, func(tx pgx.Tx) error {
		var running bool
		if err := tx.QueryRow(c.ctx(), "SELECT pg_advisory_xact_lock(hashtext('flo rebuild')) IS NULL, EXISTS (SELECT FROM job j WHERE kind = 'rebuild' AND "+jobs.ByPerson+" AND state IN ('waiting', 'running'))").Scan(nil, &running); err != nil {
			return err
		}
		if running {
			return apitypes.Problem{Code: "busy", Status: http.StatusConflict, Title: "Another rebuild is not done yet.", Next: "Wait for its end. The page Admin, Jobs shows it."}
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

const knownLater = "How many records change is known only when the job is done."

func (s *Server) rebuildEffect(c *call, in apitypes.Rebuild) (any, error) {
	zone := s.Config().Zone()
	e := &apitypes.Effect{Summary: fmt.Sprintf("flo looks again at the stored flows from %s to %s.", in.From.In(zone).Format("2006-01-02 15:04"), in.To.In(zone).Format("2006-01-02 15:04 MST")), Warnings: []string{}, UsedBy: []apitypes.Ref{}}
	if in.Kind == "site" && !slices.ContainsFunc(s.Settings.Current().Sites, func(x model.Site) bool { return int64(x.ID) == in.Id }) {
		return nil, apitypes.NotFound("site")
	}
	if in.Kind != "role" {
		e.Warnings = append(e.Warnings, knownLater)
		return e, nil
	}
	for _, x := range s.Settings.Current().Interfaces {
		if int64(x.ID) == in.Id {
			s.otherwise(c, e, apitypes.RoleChange{Interfaces: []int64{in.Id}, Role: apitypes.InterfaceRole(x.Role.String()), RebuildFrom: in.From}, in.To)
			return e, nil
		}
	}
	return nil, apitypes.NotFound("interface")
}

func (s *Server) createToken(c *call) (any, error) {
	in, err := read[apitypes.TokenInput](c)
	if err != nil {
		return nil, err
	}
	if in.Kind == apitypes.TokenInputKindDisplay { // a screen shows the real network, and the list to choose from has the dashboards of the demo
		if on, err := s.Settings.Demo(c.ctx()); err != nil || on {
			return nil, cmp.Or(err, error(apitypes.Problem{Code: "demo", Status: http.StatusUnprocessableEntity, Title: "The demo network is shown, and a wall screen shows your own.", Next: "Turn the demo off on the page Welcome. Then choose the dashboard."}))
		}
	}
	return s.Auth.NewToken(c.ctx(), c.actor(), in)
}
