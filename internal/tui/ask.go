package tui

import (
	"context"
	"errors"
	"net/http"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/client"
)

// question is one request of a screen.
type question struct {
	name   string
	method string
	path   string
	in     any           // nil: nothing is sent
	out    any           // an empty value of the answer's type
	every  time.Duration // asked again when the newest data is this much newer. 0: never
}

func get(name, path string, out any, every time.Duration) question {
	return question{name: name, method: http.MethodGet, path: path, out: out, every: every}
}

func post(name, path string, in, out any, every time.Duration) question {
	return question{name: name, method: http.MethodPost, path: path, in: in, out: out, every: every}
}

func (s selection) chart(name string, q apitypes.Query) question {
	return post(name, "/query", s.query(q), new(apitypes.Answer), s.every())
}

// answer is what a question brought. An old value stays while the next one is on its way, and after a failure that passes.
type answer struct {
	value  any
	err    error
	asking bool
	at     time.Time // when it was asked
	newest time.Time // the newest data then. Zero: not known yet
}

type answerMsg struct {
	round int
	name  string
	value any
	err   error
}

// begin asks all questions of the screen from the start. What was asked before is stopped, and its answers are dropped: no
// number ever stands under the words of another selection.
func (m *Model) begin() tea.Cmd {
	m.stop()
	m.asking, m.stop = context.WithCancel(m.ctx)
	m.round++
	m.answers = map[string]*answer{}
	return m.ask(func(question, *answer) bool { return true })
}

// current is the selection at this moment.
func (m *Model) current() selection {
	s := m.selection
	s.now = m.now()
	return s
}

func (m *Model) questions() []question { return m.screen.asks(m.current()) }

// ask sends the questions that are due and not on their way.
func (m *Model) ask(due func(question, *answer) bool) tea.Cmd {
	var out []tea.Cmd
	for _, q := range m.questions() {
		a := m.answers[q.name]
		if a == nil {
			a = new(answer)
			m.answers[q.name] = a
		}
		if a.asking || !due(q, a) {
			continue
		}
		a.asking, a.at, a.newest = true, m.now(), m.live.newest
		ctx, round := m.asking, m.round
		out = append(out, func() tea.Msg {
			err := m.API.Do(ctx, q.method, q.path, q.in, q.out)
			return answerMsg{round, q.name, q.out, err}
		})
	}
	return tea.Batch(out...)
}

func (m *Model) take(msg answerMsg) {
	a := m.answers[msg.name]
	if msg.round != m.round || a == nil {
		return
	}
	a.asking, a.err = false, msg.err
	if msg.err == nil {
		a.value = msg.value
	} else if !passes(msg.err) {
		a.value = nil
	}
}

// passes says whether the same question can work in a minute. Until then the old answer still says what it said.
func passes(err error) bool {
	problem, ok := errors.AsType[apitypes.Problem](err)
	return errors.Is(err, client.ErrAway) || ok && (problem.Status == http.StatusTooManyRequests || problem.Status == http.StatusServiceUnavailable)
}

// got gives an answer, or nil and the words for its place on the screen.
func got[T any](m *Model, name string) (*T, string) {
	a := m.answers[name]
	switch {
	case a == nil:
		return nil, "Loading"
	case a.value != nil:
		return a.value.(*T), ""
	case a.err != nil:
		return nil, a.err.Error()
	}
	return nil, "Loading"
}

// old gives the first failure of an answer whose old value is still on the screen.
func (m *Model) old() error {
	for _, q := range m.questions() {
		if a := m.answers[q.name]; a != nil && a.err != nil && a.value != nil {
			return a.err
		}
	}
	return nil
}

// infos gives what each answer on the screen says about itself, in the order of the questions.
func (m *Model) infos() []apitypes.Info {
	var out []apitypes.Info
	for _, q := range m.questions() {
		a := m.answers[q.name]
		if a == nil {
			continue
		}
		switch v := a.value.(type) {
		case *apitypes.Answer:
			out = append(out, v.Info)
			if len(v.Columns) > 0 && !v.Before.From.IsZero() {
				out = append(out, v.Before)
			}
		case *apitypes.HostPage:
			out = append(out, v.Info)
		case *apitypes.InterfacePage:
			out = append(out, v.Info)
		case *apitypes.RouterPage:
			out = append(out, v.Info)
		case *apitypes.ConversationPage:
			out = append(out, v.Info)
		case *apitypes.FlowPage:
			out = append(out, v.Info)
		}
	}
	return out
}
