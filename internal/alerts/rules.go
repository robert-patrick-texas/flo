package alerts

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/alerts/words"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// rule is one that is enabled, with its open alerts.
type rule struct {
	id         int64
	name, kind string
	severity   string
	restricted bool
	revision   int64
	c          apitypes.RuleContent
	checked    time.Time // when it was judged last. Zero: never
	checkedTo  time.Time // the end of the flows that it saw then
	open       map[string]*openAlert
	past       []*openAlert // still open, and about other traffic than the rule is now
}

type openAlert struct {
	id     int64
	title  string
	detail detail
}

// detail is the column of that name.
type detail struct {
	Why   string         `json:"why"`
	More  string         `json:"more,omitempty"`  // what stays as it was when the alert opened
	Ended string         `json:"ended,omitempty"` // why it closed, when that was not the end of its cause
	About []apitypes.Ref `json:"about"`
	Focus apitypes.Focus `json:"focus"`
	Page  string         `json:"page"`
	Value float64        `json:"value,omitempty"`
	Limit float64        `json:"limit,omitempty"`
	Since time.Time      `json:"since"` // when the cause began
	// The revision of the rule that judged it last, and what the rule watched.
	Revision int64  `json:"revision"`
	Watches  string `json:"watches"`
}

// viewer is who asks for this rule. What everyone may see is asked as a read-only account: then no name and no word in it
// can tell what is watched.
func (r *rule) viewer() model.Viewer {
	v := model.Viewer{Key: "alerts", Name: "flo", Role: model.ReadOnly}
	if r.restricted {
		v.Role = model.Operator
	}
	return v
}

// watches names the traffic that a rule is about, and what is measured. Other traffic is another cause, although the rule is the
// same one: its alert closes, and a new one opens with its own chart and message.
func (r *rule) watches() string {
	f := r.c.Focus
	raw, _ := json.Marshal([]any{append([]apitypes.Term{}, f.Selection...), f.Search, cmp.Or(f.Direction, apitypes.FocusDirectionBoth), words.MeasureOf(&r.c)}) // these always have JSON
	return string(raw)
}

// since is when a cause began: as its open alert says, or from.
func (r *rule) since(key string, from time.Time) time.Time {
	if a := r.open[key]; a != nil && a.detail.Since.Before(from) {
		return a.detail.Since
	}
	return from
}

// rules gives the enabled rules: those that waited longest for their turn come first, and a slow one after its equals.
func (e *Engine) rules(ctx context.Context) ([]*rule, error) {
	rows, err := e.o.DB.Query(ctx, `SELECT r.id, r.name, r.kind, r.severity, r.restricted, r.revision, r.content, c.checked_at, c.checked_to
		FROM alert_rule r LEFT JOIN alert_check c ON c.rule_id = r.id
		WHERE r.deleted_at IS NULL AND r.disabled_at IS NULL ORDER BY c.checked_at NULLS FIRST, c.problem IS NOT DISTINCT FROM $1, r.id`, tooSlow)
	if err != nil {
		return nil, away(err)
	}
	byID := map[int64]*rule{}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*rule, error) {
		r := &rule{open: map[string]*openAlert{}}
		var content []byte
		var at, to *time.Time
		if err := row.Scan(&r.id, &r.name, &r.kind, &r.severity, &r.restricted, &r.revision, &content, &at, &to); err != nil {
			return nil, err
		}
		if at != nil {
			r.checked = *at
		}
		if to != nil {
			r.checkedTo = to.UTC()
		}
		byID[r.id] = r
		return r, json.Unmarshal(content, &r.c)
	})
	if err != nil {
		return nil, away(err)
	}
	rows, err = e.o.DB.Query(ctx, "SELECT rule_id, id, cause_key, title, detail FROM alert WHERE closed_at IS NULL")
	if err != nil {
		return nil, away(err)
	}
	var id int64
	var key string
	var raw []byte
	a := openAlert{}
	_, err = pgx.ForEachRow(rows, []any{&id, &a.id, &key, &a.title, &raw}, func() error {
		if r := byID[id]; r != nil {
			one := &openAlert{id: a.id, title: a.title}
			if err := json.Unmarshal(raw, &one.detail); err != nil {
				return err
			}
			if one.detail.Watches != r.watches() {
				r.past = append(r.past, one)
				return nil
			}
			r.open[key] = one
		}
		return nil
	})
	return list, away(err)
}

// note keeps when a rule was judged, and why it could not be. to is zero when it was not: then the next run looks back.
func (e *Engine) note(ctx context.Context, r *rule, now, to time.Time, problem string) error {
	var end *time.Time
	if !to.IsZero() {
		end = &to
	}
	_, err := e.o.DB.Exec(ctx, `INSERT INTO alert_check (rule_id, checked_at, checked_to, problem) VALUES ($1, $2, $3, nullif($4, ''))
		ON CONFLICT (rule_id) DO UPDATE SET checked_at = EXCLUDED.checked_at, checked_to = coalesce(EXCLUDED.checked_to, alert_check.checked_to), problem = EXCLUDED.problem`,
		r.id, now, end, problem)
	return away(err)
}

func away(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("the alerts cannot be read or written in the settings database: %w", err)
}
