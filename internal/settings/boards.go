package settings

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/alerts/words"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	canEdit       = "@viewer_role::text IN ('operator', 'admin')"
	maxBoards     = 200 // of one person
	maxPinsKept   = 100
	ownerOfX      = "coalesce((SELECT a.name FROM account a WHERE a.id = x.owner_id), 'flo')"
	mineAndViewer = "(x.owner_id IS NOT NULL AND x.owner_id = @viewer::bigint)"
)

func (s *Store) boards() {
	s.Dashboards = s.dashboards()
	s.Investigations = s.investigations()
	s.AlertRules = s.alertRules()
}

func (s *Store) dashboards() *Set[apitypes.DashboardInput, apitypes.Dashboard] {
	return &Set[apitypes.DashboardInput, apitypes.Dashboard]{s: s, kind: "dashboard", op: "Dashboard", table: "dashboard", history: true,
		fields: storedFields + ", x.name, x.key, x.key IS NOT NULL AS builtin, x.shared OR x.key IS NOT NULL AS shared, x.content, x.opened_at, " + mineAndViewer + " AS mine, " + ownerOfX + " AS owner",
		order:  "x.name", find: "x.name",
		sorts: map[string]string{"name": natural("x.name"), "owner": natural(ownerOfX), "opened_at": "x.opened_at",
			"shared": "CASE WHEN x.key IS NOT NULL THEN 0 WHEN x.shared THEN 2 ELSE 1 END"}, // comes with flo, personal, shared: as the page words them
		visible: "(x.shared OR x.key IS NOT NULL OR " + mineAndViewer + " OR @viewer_role::text = 'admin') AND (x.disabled_at IS NULL AND NOT x.restricted OR " + canEdit + ")",
		fix:     s.hidePanels,
		listed:  s.sawPersonal,
		filters: map[string]string{"of": "(CASE @of::text WHEN 'me' THEN " + mineAndViewer + " WHEN 'shared' THEN x.shared OR x.key IS NOT NULL ELSE true END)"},
		uses:    "SELECT " + ref("token", "o.id", "o.name", "o.kind") + " FROM token o WHERE o.deleted_at IS NULL AND o.expires_at > now() AND o.dashboard_id = {id}",
		check: func(ctx context.Context, tx *Tx, old *apitypes.Dashboard, in *apitypes.DashboardInput) error {
			if old != nil && old.Builtin {
				return apitypes.NotPossible("The dashboard "+old.Name+" comes with flo.", "Make a copy, and change that.")
			}
			if old != nil && old.Shared && !in.Shared && !old.Mine && tx.Who.Role != model.Admin {
				return apitypes.NotPossible("Only "+old.Owner+" or an admin can stop sharing this dashboard: you would not see it any more.", "Ask one of them, or make a copy of your own.")
			}
			var m mistakes
			m.line("name", &in.Name, 1)
			ids := map[string]bool{}
			for i, p := range in.Content.Panels {
				if p.Id == "" || ids[p.Id] {
					m.add("content.panels."+strconv.Itoa(i)+".id", "is missing, or another panel has it")
				}
				ids[p.Id] = true
			}
			if err := m.problem(); err != nil || old != nil {
				return err
			}
			return tx.mayOwn(ctx, "dashboard", maxBoards)
		},
		columns: func(in *apitypes.DashboardInput) map[string]any {
			return map[string]any{"name": in.Name, "shared": in.Shared, "content": in.Content, "restricted": s.views.restricted(in.Content.Focus.Search, in.Content.Focus.Selection)}
		},
		removes: func(_ context.Context, _ *Tx, _ int64, old *apitypes.Dashboard) error {
			if old.Builtin {
				return apitypes.NotPossible("The dashboard "+old.Name+" comes with flo.", "A dashboard of your own can be deleted.")
			}
			return nil
		},
		owned: true}
}

// mayOwn refuses what belongs to a person to a token and to root, and more than most of it.
func (tx *Tx) mayOwn(ctx context.Context, table string, most int) error {
	if tx.Who.Account == 0 {
		return apitypes.NotPossible("This belongs to a person, and you are none: a token or root.", "Sign in with an account of your own.")
	}
	var n int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE owner_id = $1 AND deleted_at IS NULL", tx.Who.Account).Scan(&n); err != nil {
		return err
	}
	if n >= most {
		return apitypes.NotPossible("You have "+strconv.Itoa(n)+" of these, and no more are allowed.", "Ask an admin to delete old ones.")
	}
	return nil
}

// OpenDashboard reads one for its page. When an admin opens the personal one of another person, the audit says so.
func (s *Store) OpenDashboard(ctx context.Context, who audit.Actor, id int64) (*apitypes.Dashboard, error) {
	d, err := s.Dashboards.Get(ctx, who, id)
	if err != nil {
		return nil, err
	}
	// A database that takes no changes stops nobody from reading.
	_, _ = s.db.Exec(ctx, "UPDATE dashboard SET opened_at = now() WHERE id = $1 AND (opened_at IS NULL OR opened_at < now() - interval '1 minute')", id)
	if d.Shared || d.Mine {
		return d, nil
	}
	return d, s.openedPersonal(ctx, who, d)
}

func (s *Store) openedPersonal(ctx context.Context, who audit.Actor, d *apitypes.Dashboard) error {
	return audit.Write(ctx, s.db, audit.Entry{Who: who, Action: audit.Opened, Kind: "dashboard", ObjectID: strconv.FormatInt(d.Id, 10), Name: d.Name + ", of " + d.Owner})
}

// sawPersonal puts a list in the audit that gave an admin the personal dashboards of other people: it holds all of their content.
// The pages ask again and again, so the same ones are one line in an hour.
func (s *Store) sawPersonal(ctx context.Context, who audit.Actor, list []apitypes.Dashboard) error {
	var ids []int64
	var names []string
	for _, d := range list {
		if !d.Shared && !d.Mine {
			ids, names = append(ids, d.Id), append(names, d.Name+", of "+d.Owner)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	saw := map[string]any{"ids": ids}
	var known bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT FROM audit WHERE kind = 'dashboard' AND action = $1 AND actor = $2 AND after @> $3
		AND at > now() - interval '1 hour')`, audit.Viewed, who.Shown(), saw).Scan(&known); err != nil || known {
		return err
	}
	return audit.Write(ctx, s.db, audit.Entry{Who: who, Action: audit.Viewed, Kind: "dashboard", Name: strings.Join(names, "; "), After: saw})
}

// RenewDashboards writes the dashboards that come with this release. flo-api calls it at its start. One that a later
// release leaves out is deleted, unless a wall screen shows it.
func (s *Store) RenewDashboards(ctx context.Context) error {
	boards, err := contract.Dashboards()
	if err != nil {
		return err
	}
	_, err = s.Change(ctx, audit.System, false, func(ctx context.Context, tx *Tx) error {
		keys := []string{}
		for _, b := range boards.BuiltIn {
			keys = append(keys, b.Key)
			raw, err := json.Marshal(b.Content)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO dashboard (name, key, shared, content) VALUES ($1, $2, true, $3)
				ON CONFLICT (key) DO UPDATE SET name = EXCLUDED.name, content = EXCLUDED.content, revision = dashboard.revision + 1, updated_at = now(), deleted_at = NULL
				WHERE (dashboard.name, dashboard.content) IS DISTINCT FROM (EXCLUDED.name, EXCLUDED.content) OR dashboard.deleted_at IS NOT NULL`, b.Name, b.Key, raw); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `UPDATE dashboard d SET deleted_at = now() WHERE key <> ALL($1) AND deleted_at IS NULL
			AND NOT EXISTS (SELECT FROM token t WHERE t.dashboard_id = d.id AND t.deleted_at IS NULL AND t.expires_at > now())`, keys)
		if err != nil {
			return err
		}
		return tx.restrictViews(ctx, s.Current())
	})
	return err
}

func (s *Store) investigations() *Set[apitypes.InvestigationInput, apitypes.Investigation] {
	return &Set[apitypes.InvestigationInput, apitypes.Investigation]{s: s, brings: func(in *apitypes.InvestigationInput) bool { return in.KeepPins != nil }, kind: "investigation", op: "Investigation", table: "investigation", history: true, owned: true,
		fields: storedFields + ", x.title, x.ticket, x.content->'open' AS open, x.content->'note' AS note, coalesce(x.content->'pins', '[]') AS pins, 0 AS expired_pins, " + ownerOfX + " AS owner",
		order:  "to_char(extract(epoch FROM x.created_at)::bigint, 'FM000000000000')", find: "concat_ws(' ', x.title, x.ticket, x.content->>'note')", fix: s.hidePins,
		check: func(ctx context.Context, tx *Tx, old *apitypes.Investigation, in *apitypes.InvestigationInput) error {
			var m mistakes
			m.text("title", &in.Title, 1)
			m.text("ticket", &in.Ticket, 0)
			m.text("note", &in.Note, 0)
			if err := m.problem(); err != nil {
				return err
			}
			if old == nil {
				return tx.mayOwn(ctx, "investigation", maxBoards)
			}
			if in.KeepPins != nil && slices.EqualFunc(in.KeepPins, old.Pins, func(k apitypes.PinChange, p apitypes.Pin) bool {
				return k == apitypes.PinChange{Id: p.Id, Title: p.Title, Note: p.Note}
			}) {
				in.KeepPins = nil // all of them stay as they are
			}
			return nil
		},
		columns: func(in *apitypes.InvestigationInput) map[string]any {
			return map[string]any{"title": in.Title, "ticket": in.Ticket, "content": map[string]any{"open": in.Open, "note": in.Note}}
		},
		keeps: func(old *apitypes.Investigation, in *apitypes.InvestigationInput, args map[string]any) error {
			pins := old.Pins
			if in.KeepPins != nil {
				pins = nil
				for _, k := range in.KeepPins {
					i := slices.IndexFunc(old.Pins, func(p apitypes.Pin) bool { return p.Id == k.Id })
					if i < 0 {
						return apitypes.NotPossible("The pin "+k.Id+" is not there.", "Open the investigation again.")
					}
					p := old.Pins[i]
					p.Title, p.Note = k.Title, k.Note
					pins = append(pins, p)
				}
			}
			args["content"] = investigation{in.Open, in.Note, pins}
			return nil
		}}
}

type investigation struct {
	Open bool           `json:"open"`
	Note string         `json:"note"`
	Pins []apitypes.Pin `json:"pins"`
}

// AddPin keeps a chart in an investigation. The caller has asked the question itself: nobody can store numbers that flo
// never gave. The pin gets its ID, its time and its author here.
func (s *Store) AddPin(ctx context.Context, who audit.Actor, id, revision int64, pin apitypes.Pin) (*apitypes.Investigation, error) {
	if err := Check(who.Viewer, "addPin"); err != nil {
		return nil, err
	}
	var out *apitypes.Investigation
	_, err := s.Change(ctx, who, false, func(ctx context.Context, tx *Tx) error {
		old, err := s.Investigations.one(ctx, tx, who.Viewer, id)
		if err != nil {
			return err
		}
		if old.Revision != revision {
			return wrongRevision("investigation")
		}
		if len(old.Pins) >= maxPinsKept {
			return apitypes.NotPossible("The investigation has "+strconv.Itoa(maxPinsKept)+" pins, and no more are allowed.", "Take one away, or begin another investigation.")
		}
		highest := 0
		for _, p := range old.Pins {
			n, _ := strconv.Atoi(strings.TrimPrefix(p.Id, "n"))
			highest = max(highest, n)
		}
		pin.Id, pin.At, pin.By = "n"+strconv.Itoa(highest+1), time.Now().UTC(), who.Shown()
		if _, err := tx.Exec(ctx, "UPDATE investigation SET content = $2, revision = revision + 1, updated_at = now(), updated_by = $3 WHERE id = $1", id, investigation{old.Open, old.Note, append(old.Pins, pin)}, who.ID()); err != nil {
			return err
		}
		if out, err = s.Investigations.one(ctx, tx, who.Viewer, id); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{Who: who, Action: audit.Changed, Kind: "investigation", ObjectID: strconv.FormatInt(id, 10), Name: old.Title, After: map[string]any{"pin": pin.Title}})
	})
	return out, err
}

func (s *Store) alertRules() *Set[apitypes.AlertRuleInput, apitypes.AlertRule] {
	return &Set[apitypes.AlertRuleInput, apitypes.AlertRule]{s: s, kind: "alert_rule", word: "alert rule", op: "AlertRule", table: "alert_rule",
		fields: storedFields + `, x.name, x.kind, x.severity, x.restricted, x.content, '' AS in_words,
			(SELECT count(*) FROM alert o WHERE o.rule_id = x.id AND o.closed_at IS NULL) AS open,
			(SELECT count(*) FROM alert o WHERE o.rule_id = x.id AND o.opened_at > now() - interval '7 days') AS opened_week`,
		order: "x.name", find: "x.name", visible: "NOT x.restricted OR " + canEdit,
		filters: map[string]string{"kind": "x.kind = @kind"},
		check:   checkAlertRule,
		columns: func(in *apitypes.AlertRuleInput) map[string]any {
			return map[string]any{"name": in.Name, "kind": string(in.Kind), "severity": string(in.Severity), "content": in.Content, "restricted": s.views.restrictedRule(string(in.Kind), in.Content.Focus)}
		}}
}

func checkAlertRule(ctx context.Context, tx *Tx, old *apitypes.AlertRule, in *apitypes.AlertRuleInput) error {
	var m mistakes
	m.line("name", &in.Name, 1)
	c := &in.Content
	if old != nil && string(old.Kind) != string(in.Kind) {
		m.add("kind", "cannot change: make another rule")
	}
	switch in.Kind {
	case "traffic":
		if c.Over <= 0 && c.Under <= 0 {
			m.add("content.over", "is missing: give over, or under")
		}
		if c.Over > 0 && c.Under >= c.Over {
			m.add("content.under", "is not below over: then the alert would never close")
		}
	case "unusual":
		if c.Times <= 1 {
			m.add("content.times", "is more than 1: this many times the usual value")
		}
	case "circuit":
		if c.Percent <= 0 || c.Percent > 1000 {
			m.add("content.percent", "is missing: such as 90, of the rate of the circuit")
		}
	case "router":
		if c.SilentMinutes <= 0 && c.Percent <= 0 {
			m.add("content.silent_minutes", "is missing: give silent_minutes, or percent of records lost")
		}
		if c.Percent >= 100 {
			m.add("content.percent", "is below 100: a router cannot lose more than all of its records")
		}
	case "fan-out":
		if c.Contacts <= 0 {
			m.add("content.contacts", "is missing: how many hosts in an hour")
		}
	case "contact", "reached":
	default:
		m.add("kind", "is not one that flo knows")
	}
	if (in.Kind == "traffic" || in.Kind == "unusual") && c.Measure != "" && !words.Judges(apitypes.Measure(c.Measure)) {
		m.add("content.measure", "is a rate, or flows: how large an amount is depends on how long flo counts")
	}
	if in.Kind == "router" && c.Percent > 0 && c.ForMinutes > 0 && c.ForMinutes < words.LeastLosing {
		m.add("content.for_minutes", "is %d at least: flo measures the loss of a router over that time", words.LeastLosing)
	}
	if in.Kind != "contact" && len(c.Ranges) > 0 { // everyone sees the other kinds (D-26)
		m.add("content.ranges", "belongs to a rule of the kind contact")
	}
	for _, x := range []struct {
		field, table string
		ids          []int64
	}{{"circuits", "circuit", c.Circuits}, {"routers", "router", c.Routers}, {"ranges", "watch_range", c.Ranges}} {
		for _, id := range x.ids {
			if err := m.exists(ctx, tx, "content."+x.field, x.table, strings.TrimSuffix(x.field, "s"), &id); err != nil {
				return err
			}
		}
	}
	return m.problem()
}

// shorten keeps large values out of the audit: the history has them whole.
func shorten(fields map[string]any) {
	const most = 4096
	for k, v := range fields {
		if text, ok := v.(string); ok && k == "address" { // of a source: a token can stand behind the question mark
			if at, _, has := strings.Cut(text, "?"); has {
				fields[k] = at + "?..."
			}
		}
		if raw, err := json.Marshal(v); err == nil && len(raw) > most {
			if list := reflect.ValueOf(v); list.Kind() == reflect.Slice {
				fields[k] = strconv.Itoa(list.Len()) + " of them. The history has them"
			} else {
				fields[k] = "too large for the audit. The history has it"
			}
		}
	}
}
