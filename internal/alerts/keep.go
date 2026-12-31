package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

const (
	// maxOpen is how many alerts of one rule are open at a time. More of them tell nobody anything.
	maxOpen = 100
	// maxAsked is how many new alerts of one run get the further sentence, because each costs a question.
	maxAsked = 10
	// before is how much of the time before a cause its chart shows.
	before = time.Hour
)

// keep opens, renews and closes the alerts of a rule by what it found. The questions of new alerts end with run.
func (e *Engine) keep(run, ctx context.Context, r *rule, f *found, now time.Time) (opened, closed int, err error) {
	causes := e.room(r, f)
	details := e.details(run, r, causes)
	channels, err := e.channels(ctx)
	if err != nil {
		return 0, 0, err
	}
	err = pgx.BeginFunc(ctx, e.o.DB, func(tx pgx.Tx) error {
		opened, closed = 0, 0
		// Someone may have changed or disabled the rule while flo asked its questions. The next run judges it as it is then.
		var same bool
		err := tx.QueryRow(ctx, "SELECT revision = $2 AND restricted = $3 AND disabled_at IS NULL AND deleted_at IS NULL FROM alert_rule WHERE id = $1 FOR SHARE", r.id, r.revision, r.restricted).Scan(&same)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !same {
			return nil
		}
		if err != nil {
			return err
		}
		for _, a := range r.past { // before the new ones: one of them can have the same key
			if err := end(ctx, tx, a.id, ruleChanged, channels, now); err != nil {
				return err
			}
			closed++
		}
		still := map[string]bool{}
		for i, c := range causes {
			still[c.key] = true
			fresh, err := put(ctx, tx, r, c, details[i], channels, now)
			if err != nil {
				return err
			}
			if fresh {
				opened++
			}
		}
		for key, a := range r.open {
			if still[key] || f.hold[key] {
				continue
			}
			why := ""
			if a.detail.Revision != r.revision { // it was opened by other words, and they may still be true
				why = ruleChanged
			}
			if err := end(ctx, tx, a.id, why, channels, now); err != nil {
				return err
			}
			closed++
		}
		return nil
	})
	return opened, closed, away(err)
}

// Why an alert closed although its cause may still be there.
const (
	ruleOff     = "It closed because its rule was turned off, so its cause may still be there."
	ruleChanged = "It closed because its rule was changed, so its cause may still be there."
)

// room leaves out new causes when too many alerts of the rule are open. Those that are open already stay.
func (e *Engine) room(r *rule, f *found) []cause {
	var out []cause
	free, cut := maxOpen-len(r.open), 0
	for _, c := range f.causes {
		if r.open[c.key] == nil {
			if free <= 0 {
				cut++
				continue
			}
			free--
		}
		out = append(out, c)
	}
	if cut > 0 {
		f.cannot("One rule has " + format.Count(maxOpen) + " open alerts at most, so " + format.Plural(cut, "more cause") + " opened none. Make the rule narrower.")
	}
	return out
}

// details gives what is kept of each cause. The further sentence is asked before the transaction, which must not wait for the
// flow database. Without an answer the alert opens all the same.
func (e *Engine) details(ctx context.Context, r *rule, causes []cause) []detail {
	var out []detail
	asked := 0
	for i, c := range causes {
		d := detail{Why: c.why, About: c.about, Focus: c.focus, Page: c.page, Value: c.value, Limit: c.limit, Since: c.since, Revision: r.revision, Watches: r.watches()}
		if d.About == nil {
			d.About = []apitypes.Ref{}
		}
		d.Focus.Time = apitypes.TimeRange{From: d.Since.Add(-before)}
		a := r.open[c.key]
		if a != nil {
			d.More, d.Since, d.Focus = a.detail.More, a.detail.Since, a.detail.Focus
			// These look at an hour or a day, and it moves on. What the alert says stays that of the worst one.
			if (r.kind == "contact" || r.kind == "fan-out" || r.kind == "reached") && c.value <= a.detail.Value {
				causes[i].title, d.Why, d.Value = a.title, a.detail.Why, a.detail.Value
			}
		}
		if c.more != nil && asked < maxAsked && (a == nil || c.outdated != nil && c.outdated(d.More)) {
			asked++
			if more, err := c.more(ctx); err == nil {
				d.More = more
			}
		}
		out = append(out, d)
	}
	return out
}

// put writes a cause: into its open alert, or as a new one.
func put(ctx context.Context, tx pgx.Tx, r *rule, c cause, d detail, channels []string, now time.Time) (fresh bool, err error) {
	raw, err := json.Marshal(d)
	if err != nil {
		return false, err
	}
	if a := r.open[c.key]; a != nil {
		_, err = tx.Exec(ctx, "UPDATE alert SET last_at = $2, title = $3, detail = $4, severity = $5, restricted = restricted OR $6 WHERE id = $1 AND closed_at IS NULL",
			a.id, now, c.title, raw, r.severity, r.restricted)
		return false, err
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO alert (rule_id, cause_key, restricted, severity, opened_at, last_at, title, detail) VALUES ($1, $2, $3, $4, $5, $5, $6, $7)
		ON CONFLICT (rule_id, cause_key) WHERE closed_at IS NULL DO NOTHING RETURNING id`, r.id, c.key, r.restricted, r.severity, now, c.title, raw).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // another run was faster
	}
	if err != nil {
		return false, err
	}
	_, err = tx.Exec(ctx, "INSERT INTO alert_message (alert_id, channel, about, created_at, next_at) SELECT $1, c, 'opened', $3, $3 FROM unnest($2::text[]) c", id, channels, now)
	return true, err
}

// end closes an alert. why is empty when its cause has ended. Who was told that it opened is told that it closed.
func end(ctx context.Context, tx pgx.Tx, id int64, why string, channels []string, now time.Time) error {
	to, err := json.Marshal(now.UTC())
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE alert SET closed_at = $2, detail = jsonb_set(jsonb_set(detail, '{focus,time,to}', $3), '{ended}', to_jsonb($4::text))
		WHERE id = $1 AND closed_at IS NULL`, id, now, to, why)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO alert_message (alert_id, channel, about, created_at, next_at)
		SELECT alert_id, channel, 'closed', $3, $3 FROM alert_message WHERE alert_id = $1 AND about = 'opened' AND channel = ANY($2) ON CONFLICT DO NOTHING`, id, channels, now)
	return err
}

// closeUnwatched closes the alerts of rules that are disabled or deleted: nobody looks whether their causes are still there.
func (e *Engine) closeUnwatched(ctx context.Context, now time.Time) (int, error) {
	channels, err := e.channels(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	err = pgx.BeginFunc(ctx, e.o.DB, func(tx pgx.Tx) error {
		n = 0
		rows, err := tx.Query(ctx, "SELECT a.id FROM alert a JOIN alert_rule r ON r.id = a.rule_id WHERE a.closed_at IS NULL AND (r.disabled_at IS NOT NULL OR r.deleted_at IS NOT NULL)")
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := end(ctx, tx, id, ruleOff, channels, now); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, away(err)
}
