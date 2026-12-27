package tui

import (
	"bytes"
	"context"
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
)

type live struct {
	paused bool
	open   bool // the line stands, as far as anybody knows
	err    error
	newest time.Time // the end of the newest data
	heard  time.Time // when the API last said something
	stop   context.CancelFunc
	events chan tea.Msg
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
	m.live.open, m.live.stop, m.live.events, m.live.heard = true, stop, events, m.now()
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

func (m *Model) broken(msg brokenMsg) {
	if msg.events == m.live.events {
		m.live.open, m.live.err = false, msg.err
	}
}

// check looks at the line every half a minute. While there is none, the clock says when to ask again.
func (m *Model) check() tea.Cmd {
	if !m.live.open {
		again := tea.Cmd(nil)
		if !m.live.paused {
			again = m.ask(func(q question, a *answer) bool { return q.every > 0 && m.now().Sub(a.at) >= q.every })
		}
		return tea.Batch(lookLater(), m.listen(), again)
	}
	if m.now().Sub(m.live.heard) >= quiet {
		m.live.stop()
	}
	return lookLater()
}

// words says how far the screen follows the network. It never says live when nothing came for a while.
func (l live) words(m *Model) string {
	switch {
	case l.paused:
		return "paused"
	case !l.open:
		return "not live"
	case l.newest.IsZero():
		return "waiting for news"
	case m.now().Sub(l.heard) >= quiet:
		return "no news since " + m.clock(l.heard)
	}
	return "live, data to " + m.exact(l.newest)
}
