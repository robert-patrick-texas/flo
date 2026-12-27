package tui

import (
	"context"
	"net/http"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/client"
)

// overlay is a box in place of the screen: a list to choose from, a line to type in, or a page to read. Esc closes it.
type overlay interface {
	draw(m *Model, w, h int) []string
	press(m *Model, msg tea.KeyPressMsg) tea.Cmd
	other(m *Model, msg tea.Msg) tea.Cmd // pasted text, and answers of its own
	keys() string
}

// picker is a list to choose one thing from.
type picker struct {
	title  string
	items  []string
	list   table
	chosen func(m *Model, i int) tea.Cmd
}

func (p *picker) draw(_ *Model, w, h int) []string {
	p.list.active = true
	var rows [][]string
	for _, item := range p.items {
		rows = append(rows, []string{item})
	}
	return append([]string{p.list.heading(p.title, len(rows), h-1, w)}, p.list.draw([]column{{}}, rows, w, h-1)...)
}

func (p *picker) press(m *Model, msg tea.KeyPressMsg) tea.Cmd {
	if key := msg.String(); key == "enter" {
		m.over = nil
		return p.chosen(m, p.list.at(p.items))
	} else {
		p.list.move(key, p.items)
	}
	return nil
}
func (*picker) other(*Model, tea.Msg) tea.Cmd { return nil }
func (*picker) keys() string                  { return "↑↓ move  Enter choose  Esc close" }

// page is text to read.
type page struct {
	lines func(w int) []string
	top   int
	most  int // the last top that shows something new
}

func (p *page) draw(_ *Model, w, h int) []string {
	lines := p.lines(w)
	p.most = max(0, len(lines)-h)
	p.top = min(p.top, p.most)
	return lines[p.top:min(len(lines), p.top+h)]
}

func (p *page) press(_ *Model, msg tea.KeyPressMsg) tea.Cmd {
	p.top, _ = step(msg.String(), p.top, p.most+1)
	return nil
}
func (*page) other(*Model, tea.Msg) tea.Cmd { return nil }
func (*page) keys() string                  { return "↑↓ read on  Esc close" }

// typed is one line to type in.
type typed struct {
	title, help string
	box         input
	err         error
	done        func(m *Model, text string) (tea.Cmd, error)
}

func (t *typed) draw(_ *Model, w, _ int) []string {
	out := []string{strong(t.title), t.box.draw(w), ""}
	if t.err != nil {
		out = append(out, wrap("! "+t.err.Error(), w)...)
		out = append(out, "")
	}
	return append(out, wrap(t.help, w)...)
}

func (t *typed) press(m *Model, msg tea.KeyPressMsg) tea.Cmd {
	if msg.String() != "enter" {
		t.err = nil
		return t.other(m, msg)
	}
	cmd, err := t.done(m, t.box.value())
	if t.err = err; err == nil {
		m.over = nil
	}
	return cmd
}

func (t *typed) other(_ *Model, msg tea.Msg) tea.Cmd {
	t.box.take(msg)
	return nil
}
func (*typed) keys() string { return "Enter take it  Esc close" }

// search is the search box. The API reads the text, so a word means the same as on the web.
type search struct {
	box      input
	asked    string // the text that the API reads now, or has read
	parsed   *apitypes.Parsed
	err      error
	found    []apitypes.Suggestion
	base     string // the text that the suggestions are for
	pick     int
	noneSaid bool
}

type parsedMsg struct {
	text   string
	parsed *apitypes.Parsed
	err    error
}
type suggestedMsg struct {
	text  string
	found []apitypes.Suggestion
	err   error
}

func (s *search) draw(_ *Model, w, h int) []string {
	out := []string{strong("Search"), s.box.draw(w)}
	if s.parsed != nil {
		for _, x := range s.parsed.Mistakes {
			out = append(out, faint(cut(under(s.asked, x), w)))
			out = append(out, wrap("! "+x.Message, w)...)
		}
	}
	if s.err != nil {
		out = append(out, wrap("! "+s.err.Error(), w)...)
	}
	if s.noneSaid {
		out = append(out, "Nothing begins with this.")
	}
	for i, x := range s.found {
		mark := "  "
		if i == s.pick {
			mark = "> "
		}
		out = append(out, cut(mark+x.Text+"  "+what(x), w))
	}
	if len(s.found) == 0 {
		out = append(out, "")
		for _, x := range examples {
			out = append(out, cut(x, w))
		}
	}
	return out[:min(len(out), h)]
}

// what says what a suggestion is, without what its text says already: the text of a host is its address.
func what(x apitypes.Suggestion) string {
	out := x.Ref.Kind
	for _, more := range []string{x.Ref.Name, x.Ref.Detail} {
		if more != "" && !strings.Contains(x.Text, more) {
			out += " " + more
		}
	}
	return out
}

var examples = []string{
	"  S01                      a site, router or host by name",
	"  192.0.2.0/24             an address or a range",
	"  port 445   tcp/443       a port",
	"  app:backup  -app:mail    an application, or not this one",
	"  far.site:DC1             the other end is there",
	"  label:contractors  org:ops-field  group:internet-business",
	"  >1GB  >1h                size or time of a conversation",
	"",
	"Several words narrow it together.",
}

// under marks a part of the text above it.
func under(text string, x apitypes.SearchMistake) string {
	letters := []rune(text)
	start := max(0, min(int(x.Start), len(letters)))
	end := max(start, min(int(x.End), len(letters)))
	return "  " + strings.Repeat(" ", lipgloss.Width(string(letters[:start]))) + strings.Repeat("^", max(1, lipgloss.Width(string(letters[start:end]))))
}

func (s *search) press(m *Model, msg tea.KeyPressMsg) tea.Cmd {
	text := s.box.value()
	switch msg.String() {
	case "enter":
		if strings.TrimSpace(text) == "" {
			m.over = nil
			return nil
		}
		return s.send(m)
	case "tab", "down":
		if len(s.found) > 0 {
			s.take(1)
			return nil
		}
		s.base = text
		return askSearch(m, "/search/suggest", text, func(v *apitypes.Suggestions, err error) tea.Msg { return suggestedMsg{text, v.Items, err} })
	case "shift+tab", "up":
		if len(s.found) > 0 {
			s.take(-1)
		}
		return nil
	}
	return s.other(m, msg)
}

// send lets the API read the text.
func (s *search) send(m *Model) tea.Cmd {
	text := s.box.value()
	s.asked, s.parsed, s.err = text, nil, nil
	return askSearch(m, "/search/parse", text, func(v *apitypes.Parsed, err error) tea.Msg { return parsedMsg{text, v, err} })
}

// askSearch sends the text. The selection does not matter for it, so a new selection does not stop it.
func askSearch[T any](m *Model, path, text string, done func(*T, error) tea.Msg) tea.Cmd {
	return func() tea.Msg {
		ctx, stop := context.WithTimeout(m.ctx, client.Quick)
		defer stop()
		out := new(T)
		err := m.API.Do(ctx, http.MethodPost, path, apitypes.SearchText{Text: text}, out)
		return done(out, err)
	}
}

// take puts the next suggestion in the line. It takes the place of the text from its start on.
func (s *search) take(step int) {
	s.pick = (s.pick + step + len(s.found)) % len(s.found)
	x, base := s.found[s.pick], []rune(s.base)
	s.box.set(string(base[:max(0, min(int(x.Start), len(base)))]) + x.Text)
}

func (s *search) other(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case parsedMsg:
		return s.read(m, msg)
	case suggestedMsg:
		if msg.text == s.box.value() {
			s.found, s.err, s.noneSaid = msg.found, msg.err, msg.err == nil && len(msg.found) == 0
			if s.pick = -1; len(s.found) > 0 {
				s.take(1)
			}
		}
		return nil
	}
	if s.box.take(msg) {
		s.found, s.parsed, s.err, s.noneSaid = nil, nil, nil, false
	}
	return nil
}

// read takes the terms of the text into the selection, unless a word means nothing.
func (s *search) read(m *Model, msg parsedMsg) tea.Cmd {
	if msg.text != s.asked || msg.text != s.box.value() {
		return nil
	}
	if s.parsed, s.err = msg.parsed, msg.err; msg.err != nil || len(msg.parsed.Mistakes) > 0 {
		return nil
	}
	wider := m.selection
	for i, t := range msg.parsed.Terms {
		words := termWords(t, nil)
		if i < len(msg.parsed.Chips) {
			words = msg.parsed.Chips[i].Label
		}
		wider = wider.with(choice{t, words})
	}
	if len(wider.choices) > maxTerms {
		s.err = apitypes.NotPossible("The selection has too many parts.", "Take some out with x first.")
		return nil
	}
	m.over = nil
	return m.change(wider.choices)
}
func (*search) keys() string { return "Enter search  Tab suggest  Esc close" }
