package alerts

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/alerts/words"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// mine is the condition for the alerts that a role may see. The rule counts too: what it is about can be watched since the
// alert opened (D-26).
const (
	mine     = "($1 OR " + everyone + ")"
	everyone = "NOT (a.restricted OR r.restricted)"
)

func seesAll(v model.Viewer) bool { return v.Role.Allows(model.Operator) }

const (
	usualPage = 200
	maxPage   = 1000
)

// List gives the alerts that a person may see: the open ones first, then the newest first.
func List(ctx context.Context, db *pgxpool.Pool, v model.Viewer, p apitypes.ListAlertsParams) (*apitypes.AlertList, error) {
	where, args := mine, []any{seesAll(v)}
	add := func(condition string, value any) {
		args = append(args, value)
		where += " AND " + strings.ReplaceAll(condition, "?", "$"+strconv.Itoa(len(args)))
	}
	switch p.State {
	case "", apitypes.ListAlertsParamsStateOpen:
		where += " AND a.closed_at IS NULL"
	case apitypes.ListAlertsParamsStateClosed:
		where += " AND a.closed_at IS NOT NULL"
	case apitypes.ListAlertsParamsStateAll:
	default:
		return nil, apitypes.Invalid("The state is not one that flo knows.", "Use open, closed or all.")
	}
	if p.Kind != "" {
		add("r.kind = ?", p.Kind)
	}
	if !p.From.IsZero() { // an alert belongs to a period in which it was open at any time
		add("coalesce(a.closed_at, 'infinity') >= ?", p.From)
	}
	if !p.To.IsZero() {
		add("a.opened_at < ?", p.To)
	}
	out := &apitypes.AlertList{Items: []apitypes.Alert{}}
	from := " FROM alert a JOIN alert_rule r ON r.id = a.rule_id LEFT JOIN account s ON s.id = a.seen_by WHERE "
	if err := db.QueryRow(ctx, "SELECT count(*)"+from+where, args...).Scan(&out.Total); err != nil {
		return nil, away(err)
	}
	if p.Cursor != "" {
		c, err := readCursor(p.Cursor)
		if err != nil {
			return nil, err
		}
		add("(a.closed_at IS NULL, a.opened_at, a.id) < ((?::jsonb->>0)::boolean, (?::jsonb->>1)::timestamptz, (?::jsonb->>2)::bigint)", c)
	}
	limit := int(p.Limit)
	if limit < 1 || limit > maxPage {
		limit = usualPage
	}
	args = append(args, limit+1)
	rows, err := db.Query(ctx, `SELECT a.id, a.restricted OR r.restricted, a.severity, a.opened_at, a.closed_at, a.last_at, a.title, a.detail, coalesce(s.name, ''), a.seen_at, r.id, r.name, r.kind`+
		from+where+" ORDER BY a.closed_at IS NULL DESC, a.opened_at DESC, a.id DESC LIMIT $"+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, away(err)
	}
	if out.Items, err = pgx.CollectRows(rows, readAlert); err != nil {
		return nil, away(err)
	}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		out.Next = cursorOf(&out.Items[limit-1])
	}
	return out, nil
}

func readAlert(row pgx.CollectableRow) (a apitypes.Alert, err error) {
	var raw []byte
	var closed, seen *time.Time
	var rule int64
	a.Rule.Kind = "alert_rule"
	if err = row.Scan(&a.Id, &a.Restricted, &a.Severity, &a.OpenedAt, &closed, &a.LastAt, &a.Title, &raw, &a.SeenBy, &seen, &rule, &a.Rule.Name, &a.Kind); err != nil {
		return a, err
	}
	var d detail
	if err = json.Unmarshal(raw, &d); err != nil {
		return a, fmt.Errorf("the alert %d is damaged: %w", a.Id, err)
	}
	a.Rule.Id = strconv.FormatInt(rule, 10)
	a.OpenedAt, a.LastAt, a.State = a.OpenedAt.UTC(), a.LastAt.UTC(), apitypes.AlertStateOpen
	if closed != nil {
		a.ClosedAt, a.State = closed.UTC(), apitypes.AlertStateClosed
	}
	if seen != nil {
		a.SeenAt = seen.UTC()
	}
	a.Why, a.About, a.Focus, a.Page, a.Value, a.Limit = sentences(d.Why, d.More, d.Ended), d.About, d.Focus, d.Page, d.Value, d.Limit
	return a, nil
}

func cursorOf(a *apitypes.Alert) string {
	raw, _ := json.Marshal([]any{a.State == apitypes.AlertStateOpen, a.OpenedAt, a.Id}) // these three always have JSON
	return base64.RawURLEncoding.EncodeToString(raw)
}

func readCursor(text string) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(text)
	var parts []json.RawMessage
	var open bool
	var at time.Time
	var id int64
	if err != nil || json.Unmarshal(raw, &parts) != nil || len(parts) != 3 ||
		json.Unmarshal(parts[0], &open) != nil || json.Unmarshal(parts[1], &at) != nil || json.Unmarshal(parts[2], &id) != nil {
		return "", apitypes.BadCursor()
	}
	return string(raw), nil
}

// CountOpen gives the numbers for the bell: the open alerts that everyone sees, and all of them.
func CountOpen(ctx context.Context, db *pgxpool.Pool) (n [2]int64, err error) {
	err = db.QueryRow(ctx, "SELECT count(*) FILTER (WHERE "+everyone+"), count(*) FROM alert a JOIN alert_rule r ON r.id = a.rule_id WHERE a.closed_at IS NULL").Scan(&n[0], &n[1])
	return n, away(err)
}

// LastLook gives the number of rules that are on, and the seconds since one of them was judged last. While none was, they count
// from when the first of them was written: a new rule waits for its turn. nil: no rule is on.
func LastLook(ctx context.Context, db *pgxpool.Pool) (on int64, seconds *int64, err error) {
	err = db.QueryRow(ctx, `SELECT count(*), abs(extract(epoch FROM now() - coalesce(max(c.checked_at), min(r.updated_at))))::bigint FROM alert_rule r LEFT JOIN alert_check c ON c.rule_id = r.id
		WHERE r.deleted_at IS NULL AND r.disabled_at IS NULL`).Scan(&on, &seconds)
	return on, seconds, away(err)
}

// Seen says that a person looks at an alert, so that the others need not.
func Seen(ctx context.Context, db *pgxpool.Pool, who audit.Actor, id int64) error {
	if err := settings.Check(who.Viewer, "markAlertSeen"); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var title string
		err := tx.QueryRow(ctx, "UPDATE alert a SET seen_by = $2, seen_at = now() FROM alert_rule r WHERE r.id = a.rule_id AND a.id = $3 AND "+mine+" RETURNING a.title",
			seesAll(who.Viewer), who.ID(), id).Scan(&title)
		if errors.Is(err, pgx.ErrNoRows) {
			return apitypes.NotFound("alert")
		}
		if err != nil {
			return away(err)
		}
		return audit.Write(ctx, tx, audit.Entry{Who: who, Action: audit.Changed, Kind: "alert", ObjectID: strconv.FormatInt(id, 10), Name: title, After: map[string]any{"seen": true}})
	})
}

// Dress puts each rule into words, and says why it cannot be judged. The API calls it for every rule that it answers with. A
// rule that nobody judged for some minutes has a problem too: otherwise a stopped flo-worker would look like calm.
func Dress(ctx context.Context, db *pgxpool.Pool, rules ...*apitypes.AlertRule) error {
	return dress(ctx, db, time.Now(), rules...)
}

func dress(ctx context.Context, db *pgxpool.Pool, now time.Time, rules ...*apitypes.AlertRule) error {
	byID, ids := map[int64]*apitypes.AlertRule{}, make([]int64, 0, len(rules))
	for _, r := range rules {
		r.InWords = words.Rule(string(r.Kind), &r.Content)
		if r.Enabled { // a rule that is off is not judged, so an old problem says nothing
			byID[r.Id], ids = r, append(ids, r.Id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := db.Query(ctx, `SELECT r.id, r.kind, r.updated_at, c.checked_at, coalesce(c.problem, '')
		FROM alert_rule r LEFT JOIN alert_check c ON c.rule_id = r.id WHERE r.id = ANY($1)`, ids)
	if err != nil {
		return away(err)
	}
	var id int64
	var kind, problem string
	var written time.Time
	var checked *time.Time
	_, err = pgx.ForEachRow(rows, []any{&id, &kind, &written, &checked, &problem}, func() error {
		if old := unjudged(kind, written, checked, now); old != "" {
			problem = old
		}
		byID[id].Problem = problem
		return nil
	})
	return away(err)
}

// unjudged says that nobody judged a rule lately, or nothing. A rule without a turn says so itself: Engine.one.
func unjudged(kind string, written time.Time, checked *time.Time, now time.Time) string {
	soon := 3 * Every
	if kind == "fan-out" {
		soon += fanEvery
	}
	switch {
	case checked != nil && now.Sub(*checked).Abs() <= soon:
		return ""
	case now.Sub(written) <= soon:
		return "flo has not judged this rule yet. It does so within a minute."
	case checked == nil:
		return "flo has never judged this rule. Look at systemctl status flo-worker."
	case checked.After(now):
		return "flo judged this rule last while the clock of the server was ahead. Look at systemctl status flo-worker."
	}
	return "flo judged this rule last " + words.Minutes(int64(now.Sub(*checked).Minutes())) + " ago. Look at systemctl status flo-worker."
}

// patience is how long RequestTest waits for flo-worker: longer than each way may take.
var patience = 2*usualLimits.oneSend + 5*time.Second

// RequestTest asks flo-worker for a test message, because only it can open the address of the webhook, and waits for the end.
func RequestTest(ctx context.Context, db *pgxpool.Pool, store *settings.Store, who audit.Actor) error {
	if err := settings.Check(who.Viewer, "testAlertChannels"); err != nil {
		return err
	}
	c, err := store.Channels(ctx)
	if err != nil {
		return away(err)
	}
	if len(enabled(c)) == 0 {
		return errOff
	}
	var job int64
	if _, err = store.Change(ctx, who, false, func(ctx context.Context, tx *settings.Tx) (err error) {
		job, err = tx.Enqueue(ctx, TestJob, nil, "test")
		return err
	}); err != nil {
		return err
	}
	wait, stop := context.WithTimeout(ctx, patience)
	defer stop()
	for {
		var state, problem string
		if err := db.QueryRow(ctx, "SELECT state, coalesce(error, '') FROM job WHERE id = $1", job).Scan(&state, &problem); err != nil {
			return away(err)
		}
		switch state {
		case "done":
			return nil
		case "failed", "cancelled":
			return apitypes.NotPossible("The test message did not arrive: "+strings.TrimSuffix(problem, ".")+".", "Look at the address, save it, and test again.")
		}
		select {
		case <-wait.Done():
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return apitypes.NotPossible("The background worker did not send the test in time.", "Look at systemctl status flo-worker.")
		case <-time.After(300 * time.Millisecond):
		}
	}
}
