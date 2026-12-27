package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

const (
	maxTries = 5
	// stale is how long a message may wait. What comes later than that helps nobody, and a flood ends.
	stale = time.Hour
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

// deliver sends the messages that wait. Each way goes by itself: a webhook that hangs, or that refuses, costs syslog nothing.
func (e *Engine) deliver(ctx context.Context, now time.Time) (int, error) {
	c, err := e.o.Channels(ctx)
	if err != nil {
		return 0, away(err)
	}
	if _, err = e.o.DB.Exec(ctx, "UPDATE alert_message SET tries = $1, error = coalesce(error, 'It waited for an hour: the limit of messages was reached, this way was off, or nobody was told that the alert opened.') WHERE sent_at IS NULL AND tries < $1 AND created_at <= $2",
		maxTries, now.Add(-stale)); err != nil {
		return 0, away(err)
	}
	ways := enabled(c)
	sent, errs := make([]int, len(ways)), make([]error, len(ways))
	var all sync.WaitGroup
	for i, way := range ways {
		all.Go(func() { sent[i], errs[i] = e.deliverBy(ctx, c, way, now) })
	}
	all.Wait()
	n := 0
	for i := range sent {
		n += sent[i]
	}
	return n, errors.Join(append(errs, ctx.Err())...)
}

// deliverBy sends what waits for one way, the oldest first, and as many in an hour as the admin allows. Each try counts: a
// message that was refused, or answered too late, may be there all the same. After a try that failed the way rests until the
// next run.
func (e *Engine) deliverBy(ctx context.Context, c *settings.Channels, way string, now time.Time) (sent int, err error) {
	var used int64
	if err = e.o.DB.QueryRow(ctx, "SELECT count(*) FROM alert_message, unnest(tried_at) AS t WHERE channel = $1 AND created_at > $2 AND t > $3",
		way, now.Add(-time.Hour-stale), now.Add(-time.Hour)).Scan(&used); err != nil {
		return 0, away(err)
	}
	list, err := e.waiting(ctx, way, now)
	if err != nil {
		return 0, err
	}
	stop := time.Now().Add(e.sending)
	for i, w := range list {
		left := c.PerHour - used - int64(i)
		if left <= 0 || time.Now().After(stop) || ctx.Err() != nil {
			break
		}
		if left == 1 && i < len(list)-1 {
			w.Text += " More messages wait: flo sends " + fmt.Sprint(c.PerHour) + " in an hour. Look at the alerts in flo."
		}
		problem := e.send(ctx, c, way, w.message)
		if err := e.sentOne(ctx, w, problem, now); err != nil {
			return sent, err
		}
		if problem != nil {
			break
		}
		sent++
	}
	return sent, nil
}

func (e *Engine) waiting(ctx context.Context, way string, now time.Time) ([]*waiting, error) {
	rows, err := e.o.DB.Query(ctx, `SELECT m.alert_id, m.channel, m.about, m.tries, a.title, a.detail, a.severity, r.kind, a.restricted OR r.restricted, a.opened_at, a.closed_at
		FROM alert_message m JOIN alert a ON a.id = m.alert_id JOIN alert_rule r ON r.id = a.rule_id
		WHERE m.sent_at IS NULL AND m.tries < $1 AND m.next_at <= $2 AND m.channel = $3
			AND (m.about <> 'closed' OR EXISTS (SELECT 1 FROM alert_message o WHERE o.alert_id = m.alert_id AND o.channel = m.channel AND o.about = 'opened' AND o.sent_at IS NOT NULL))
		ORDER BY m.created_at, m.alert_id LIMIT $4`, maxTries, now, way, maxBatch)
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
		w.fill(title, &d, restricted)
		return w, nil
	})
	return list, away(err)
}

// sentOne keeps how a message went. An admin sees the last error of each way on the page of the ways.
func (e *Engine) sentOne(ctx context.Context, w *waiting, problem error, now time.Time) error {
	var at *time.Time
	text, next := "", now.Add(pause[min(w.tries, maxTries-1)])
	if problem == nil {
		at = &now
	} else {
		text = problem.Error()
	}
	if _, err := e.o.DB.Exec(ctx, `UPDATE alert_message SET tries = tries + 1, tried_at = tried_at || $4::timestamptz, sent_at = $5, next_at = $6, error = nullif($7, '')
		WHERE alert_id = $1 AND channel = $2 AND about = $3`, w.alert, w.channel, w.about, now, at, next, text); err != nil {
		return away(err)
	}
	return away(e.lastError(ctx, w.channel, text))
}

// lastError keeps what went wrong last by one way, or "" when it works. It stands beside the ways that an admin chose. It is no
// change of theirs, so the revision stays; their next change forgets it.
func (e *Engine) lastError(ctx context.Context, way, text string) error {
	_, err := e.o.DB.Exec(ctx, `UPDATE setting SET value = value || (
			SELECT jsonb_build_object('errors', x.errors, 'last_error', (SELECT coalesce(string_agg(t.v, '; ' ORDER BY t.k COLLATE "C"), '') FROM jsonb_each_text(x.errors) AS t(k, v) WHERE t.v <> ''))
			FROM (SELECT coalesce(value->'errors', '{}') || jsonb_build_object($1::text, $2::text) AS errors) AS x)
		WHERE name = 'alert-channels' AND coalesce(value->'errors'->>$1, '') <> $2`, way, text)
	return err
}

// send gives a message to one way.
func (e *Engine) send(ctx context.Context, c *settings.Channels, channel string, m message) error {
	ctx, stop := context.WithTimeout(ctx, e.oneSend)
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

// sendTest sends a test by each way that is on, and says of each one how it went.
func (e *Engine) sendTest(ctx context.Context) error {
	c, err := e.o.Channels(ctx)
	if err != nil {
		return away(err)
	}
	ways := enabled(c)
	if len(ways) == 0 {
		return errOff
	}
	m := message{Event: "test", Severity: "warning", At: e.o.Clock.Now().UTC(), Text: "This is a test message from flo. Alerts come here."}
	var failed, left []string
	for _, way := range ways {
		text := ""
		if err := e.send(ctx, c, way, m); err != nil {
			text = err.Error()
			failed = append(failed, text)
		} else {
			left = append(left, "By "+way+" it left flo")
		}
		if err := e.lastError(ctx, way, text); err != nil {
			return away(err)
		}
	}
	if len(failed) == 0 {
		return nil
	}
	return errors.New(strings.Join(slices.Concat(failed, left), ". "))
}

var errOff = apitypes.NotPossible("No way for messages is on.", "Turn on the webhook or syslog, save, and test again.")
