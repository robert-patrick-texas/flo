package alerts

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

const (
	maxTries = 5
	// stale is how long a message may wait. What comes later than that helps nobody, and a flood ends.
	stale = time.Hour
	// sending is how long one run may send, and oneSend how long one message may take.
	sending = 25 * time.Second
	oneSend = 10 * time.Second
	// maxBatch is how many messages one run takes.
	maxBatch = 100
)

// pause is how long a message waits after each try that failed.
var pause = [maxTries]time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 15 * time.Minute, 0}

func enabled(c *settings.Channels) []string {
	out := []string{}
	if c.WebhookEnabled {
		out = append(out, "webhook")
	}
	if c.SyslogEnabled {
		out = append(out, "syslog")
	}
	return out
}

func (e *Engine) channels(ctx context.Context) ([]string, error) {
	c, err := e.o.Channels(ctx)
	if err != nil {
		return nil, away(err)
	}
	return enabled(c), nil
}

// waiting is a row of alert_message with its alert.
type waiting struct {
	alert          int64
	channel, about string
	tries          int
	message
}

// deliver sends the messages that wait, the oldest first, and as many in an hour as the admin allows.
func (e *Engine) deliver(ctx context.Context, now time.Time) (sent int, err error) {
	c, err := e.o.Channels(ctx)
	if err != nil {
		return 0, away(err)
	}
	if _, err = e.o.DB.Exec(ctx, "UPDATE alert_message SET tries = $1, error = coalesce(error, 'It waited for an hour: the limit of messages was reached, or this way was off.') WHERE sent_at IS NULL AND tries < $1 AND created_at <= $2",
		maxTries, now.Add(-stale)); err != nil {
		return 0, away(err)
	}
	var used int64
	if err = e.o.DB.QueryRow(ctx, "SELECT count(*) FROM alert_message WHERE sent_at > $1", now.Add(-time.Hour)).Scan(&used); err != nil {
		return 0, away(err)
	}
	list, err := e.waiting(ctx, enabled(c), now)
	if err != nil {
		return 0, err
	}
	stop := time.Now().Add(sending)
	for i, w := range list {
		left := c.PerHour - used - int64(sent)
		if left <= 0 || time.Now().After(stop) || ctx.Err() != nil {
			break
		}
		if left == 1 && i < len(list)-1 {
			w.Text += " More messages wait: flo sends " + fmt.Sprint(c.PerHour) + " in an hour. Look at the alerts in flo."
		}
		problem := e.send(ctx, c, w.channel, w.message)
		if err := e.sentOne(ctx, w, problem, now); err != nil {
			return sent, err
		}
		if problem == nil {
			sent++
		}
	}
	return sent, ctx.Err()
}

func (e *Engine) waiting(ctx context.Context, channels []string, now time.Time) ([]*waiting, error) {
	rows, err := e.o.DB.Query(ctx, `SELECT m.alert_id, m.channel, m.about, m.tries, a.title, a.detail, a.severity, r.kind, a.restricted OR r.restricted, a.opened_at, a.closed_at
		FROM alert_message m JOIN alert a ON a.id = m.alert_id JOIN alert_rule r ON r.id = a.rule_id
		WHERE m.sent_at IS NULL AND m.tries < $1 AND m.next_at <= $2 AND m.channel = ANY($3)
			AND NOT (m.about = 'closed' AND EXISTS (SELECT 1 FROM alert_message o WHERE o.alert_id = m.alert_id AND o.channel = m.channel AND o.about = 'opened' AND o.sent_at IS NULL AND o.tries < $1))
		ORDER BY m.created_at, m.alert_id LIMIT $4`, maxTries, now, channels, maxBatch)
	if err != nil {
		return nil, away(err)
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*waiting, error) {
		w := &waiting{}
		var title, severity, kind string
		var raw []byte
		var restricted bool
		var opened time.Time
		var closed *time.Time
		if err := row.Scan(&w.alert, &w.channel, &w.about, &w.tries, &title, &raw, &severity, &kind, &restricted, &opened, &closed); err != nil {
			return nil, err
		}
		var d detail
		if err := json.Unmarshal(raw, &d); err != nil {
			return nil, err
		}
		w.message = messageOf(w.alert, w.about, severity, kind, opened, closed, e.o.Address)
		w.fill(title, sentences(d.Why, d.More), restricted)
		return w, nil
	})
	return list, away(err)
}

// sentOne keeps how a message went. An admin sees the last error on the page of the ways.
func (e *Engine) sentOne(ctx context.Context, w *waiting, problem error, now time.Time) error {
	if problem == nil {
		_, err := e.o.DB.Exec(ctx, "UPDATE alert_message SET tries = tries + 1, sent_at = $4, error = NULL WHERE alert_id = $1 AND channel = $2 AND about = $3", w.alert, w.channel, w.about, now)
		if err == nil {
			err = e.lastError(ctx, "")
		}
		return away(err)
	}
	_, err := e.o.DB.Exec(ctx, "UPDATE alert_message SET tries = tries + 1, next_at = $4, error = $5 WHERE alert_id = $1 AND channel = $2 AND about = $3",
		w.alert, w.channel, w.about, now.Add(pause[min(w.tries, maxTries-1)]), problem.Error())
	if err == nil {
		err = e.lastError(ctx, problem.Error())
	}
	return away(err)
}

// lastError stands beside the ways that an admin chose. It is no change of theirs, so the revision stays.
func (e *Engine) lastError(ctx context.Context, text string) error {
	_, err := e.o.DB.Exec(ctx, "UPDATE setting SET value = jsonb_set(value, '{last_error}', to_jsonb($1::text)) WHERE name = 'alert-channels' AND coalesce(value->>'last_error', '') <> $1", text)
	return err
}

// send gives a message to one way.
func (e *Engine) send(ctx context.Context, c *settings.Channels, channel string, m message) error {
	ctx, stop := context.WithTimeout(ctx, oneSend)
	defer stop()
	if channel == "syslog" {
		return sendSyslog(ctx, c.SyslogAddress, m)
	}
	address, key, err := c.Webhook(e.o.Opener)
	if err != nil {
		return err
	}
	return sendWebhook(ctx, e.o.HTTP, address, key, m)
}

// sendTest sends a test by each way that is on.
func (e *Engine) sendTest(ctx context.Context) error {
	c, err := e.o.Channels(ctx)
	if err != nil {
		return away(err)
	}
	ways := enabled(c)
	if len(ways) == 0 {
		return errOff
	}
	m := message{Event: "test", Severity: "warning", At: e.o.Clock.Now().UTC(), Text: "This is a test message from flo. Alerts arrive here."}
	for way := range slices.Values(ways) {
		if err := e.send(ctx, c, way, m); err != nil {
			return fmt.Errorf("the test by %s did not arrive: %w", way, err)
		}
	}
	return away(e.lastError(ctx, ""))
}

var errOff = apitypes.NotPossible("No way for messages is on.", "Turn on the webhook or syslog, save, and test again.")
