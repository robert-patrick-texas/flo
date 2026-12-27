package tui

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// The API says when something is new, and the screen then asks again (GET /live). Data arrives every few seconds and each
// question names how much newer it must be, so that a screen does not ask the database without a pause.

const (
	lookEvery = 30 * time.Second // between two looks at the line
	quiet     = 90 * time.Second // without any word, the line counts as broken: a cut cable says nothing
	fresh     = 5 * time.Minute  // the age from which on the newest data is not that of this moment
)

type live struct {
	paused bool
	open   bool      // somebody listens. It does not say that anything comes: a dead address can take the connection
	err    error     // why the last line ended, until the API says something again
	newest time.Time // the end of the newest data
	opened time.Time // when the line was opened
	heard  time.Time // when the API last said something, on this line or on one before
	stop   context.CancelFunc
	events chan tea.Msg
}

// speaks says whether the API said something on this line, and not long ago. Only that makes the screen live.
func (l live) speaks(now time.Time) bool {
	return l.open && !l.heard.IsZero() && !l.heard.Before(l.opened) && now.Sub(l.heard) < quiet
}

type (
	eventMsg struct {
		event  string
		newest time.Time
	}
	brokenMsg struct {
		events chan tea.Msg // of which line
		err    error
	}
	lookMsg struct{}
)

// listen opens the line and waits for its first word.
func (m *Model) listen() tea.Cmd {
	ctx, stop := context.WithCancel(m.ctx)
	events := make(chan tea.Msg)
	m.live.open, m.live.stop, m.live.events, m.live.opened = true, stop, events, m.now()
	send := func(msg tea.Msg) error {
		select {
		case events <- msg:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	go func() {
		err := m.API.Live(ctx, func(event string, data []byte) error {
			msg := eventMsg{event: event}
			if event == "newest" {
				var v struct {
					Newest time.Time `json:"newest"`
				}
				if err := apitypes.Read(bytes.NewReader(data), &v, false); err != nil {
					return err
				}
				msg.newest = v.Newest
			}
			return send(msg)
		})
		stop()
		events <- brokenMsg{events, err} // wait reads until this one
	}()
	return wait(events)
}

func wait(events chan tea.Msg) tea.Cmd { return func() tea.Msg { return <-events } }

func lookLater() tea.Cmd { return tea.Tick(lookEvery, func(time.Time) tea.Msg { return lookMsg{} }) }

// news takes one word of the API.
func (m *Model) news(msg eventMsg) tea.Cmd {
	m.live.heard, m.live.err = m.now(), nil
	next := wait(m.live.events)
	switch msg.event {
	case "newest":
		m.live.newest = msg.newest
		for _, a := range m.answers {
			if a.newest.IsZero() {
				a.newest = msg.newest // it was asked before the first word came
			}
		}
		return tea.Batch(next, m.refresh())
	case "alerts":
		return tea.Batch(next, m.refresh("status", "alerts"))
	case "settings":
		return tea.Batch(next, m.refresh("all"))
	}
	return next
}

// refresh asks again what new data can change, and the questions with these names whatever the data. "all" is every one.
func (m *Model) refresh(names ...string) tea.Cmd {
	if m.live.paused {
		return nil
	}
	return m.ask(func(q question, a *answer) bool {
		return slices.Contains(names, q.name) || slices.Contains(names, "all") || q.every > 0 && m.live.newest.Sub(a.newest) >= q.every
	})
}

var (
	errQuiet = apitypes.NotPossible("No news came for 90 seconds.", "flo-api or the network does not answer. flo opens the line again by itself.")
	errEnded = apitypes.NotPossible("flo-api ended the line for news.", "flo opens it again by itself.")
)

func (m *Model) broken(msg brokenMsg) {
	if msg.events != m.live.events {
		return
	}
	m.live.open, m.live.err = false, msg.err
	switch {
	case msg.err == nil:
		m.live.err = errEnded
	case errors.Is(msg.err, context.Canceled): // by check
		m.live.err = errQuiet
	}
}

// check looks at the line every half a minute. While no news comes, the clock says when to ask again: a period that ends now
// moves on, and a silence shows only in new answers.
func (m *Model) check() tea.Cmd {
	next, now := lookLater(), m.now()
	if !m.live.paused && (!m.live.speaks(now) || now.Sub(m.live.newest) >= fresh) {
		next = tea.Batch(next, m.ask(func(q question, a *answer) bool { return q.every > 0 && now.Sub(a.at) >= q.every }))
	}
	if !m.live.open {
		return tea.Batch(next, m.listen())
	}
	if now.Sub(m.live.opened) >= quiet && now.Sub(m.live.heard) >= quiet {
		m.live.stop()
	}
	return next
}

// words says how far the screen follows the network. It says live only while news comes, and the data is of this moment.
func (l live) words(m *Model) string {
	now := m.now()
	switch {
	case l.paused:
		return "paused"
	case !l.open:
		return "not live"
	case l.heard.IsZero(), l.newest.IsZero() && l.speaks(now):
		return "waiting for news"
	case !l.speaks(now):
		return "no news since " + m.exact(l.heard)
	case now.Sub(l.newest) >= fresh:
		return "no data after " + m.exact(l.newest)
	}
	return "live, data to " + m.exact(l.newest)
}
