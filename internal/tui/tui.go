// Package tui is the text interface: flo tui. It shows the answers of the API on a terminal, also over SSH and at 80 by 24.
//
// One selection drives every screen (selection.go). A screen says what it asks (ask.go) and draws the answers. The API
// says when there is newer data, and the questions are then asked again (live.go).
package tui

import (
	"context"
	"io"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/client"
)

// Options is what the command has found out before the screen opens.
type Options struct {
	API  *client.Client
	Me   apitypes.Me
	Zone *time.Location // of flo, not of the terminal
	Demo bool
}

// Run shows the screens until the person leaves or ctx ends.
func Run(ctx context.Context, o Options, in io.Reader, out io.Writer) error {
	return run(ctx, o, tea.WithInput(in), tea.WithOutput(out))
}

func run(ctx context.Context, o Options, options ...tea.ProgramOption) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	_, err := tea.NewProgram(newModel(ctx, o), append(options, tea.WithContext(ctx))...).Run()
	return err
}

// screen is one page of the interface.
type screen interface {
	asks(selection) []question
	// draw gives h lines at most, each w cells wide at most.
	draw(m *Model, w, h int) []string
	// press takes a key of its own. false: the key is not one of them.
	press(m *Model, key string) (tea.Cmd, bool)
	// keys are the words of its own keys on the last line.
	keys() string
	// clone keeps the screen as it is now, for a step back.
	clone() screen
}

// place is a screen to go back to, with its selection.
type place struct {
	screen    screen
	selection selection
	lent      bool // an alert chose its period and direction, and not the person: a step back gives the old ones back
}

// maxBack is how many steps back are kept.
const maxBack = 100

// Model is the state of the interface. Bubble Tea calls its methods one after the other.
type Model struct {
	Options
	ctx context.Context
	now func() time.Time

	width, height int

	place
	back []place
	over overlay // a box in place of the screen, or nil

	round   int
	asking  context.Context // of the questions of this screen
	stop    context.CancelFunc
	answers map[string]*answer
	live    live
}

func newModel(ctx context.Context, o Options) *Model {
	return &Model{Options: o, ctx: ctx, now: time.Now, width: 80, height: 24, stop: func() {}, place: place{screen: new(overview), selection: usual()}}
}

// Init asks the first questions, and opens the line for news.
func (m *Model) Init() tea.Cmd { return tea.Batch(m.begin(), m.listen(), lookLater()) }

// Update takes one message.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case answerMsg:
		m.take(msg)
	case eventMsg:
		return m, m.news(msg)
	case brokenMsg:
		m.broken(msg)
	case lookMsg:
		return m, m.check()
	case tea.KeyPressMsg:
		return m, m.press(msg)
	default:
		if m.over != nil {
			return m, m.over.other(m, msg)
		}
	}
	return m, nil
}

// View draws the screen.
func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "flo"
	return v
}

// show opens a screen. The one before is a step back.
func (m *Model) show(s screen, sel selection) tea.Cmd {
	m.back = append(m.back, m.place)
	if len(m.back) > maxBack {
		m.back = m.back[1:]
	}
	m.place = place{screen: s, selection: sel}
	return m.begin()
}

// change keeps the screen and takes other choices. That can be undone with a step back.
func (m *Model) change(choices []choice) tea.Cmd {
	s := m.selection
	if len(choices) == len(s.choices) {
		return nil // it was chosen before
	}
	s.choices = choices
	return m.show(m.screen.clone(), s)
}

// goBack takes back what was chosen. The period, the direction and the measure that the person chose stay as they are now.
func (m *Model) goBack() tea.Cmd {
	if len(m.back) == 0 {
		return nil
	}
	left := m.place
	m.place = m.back[len(m.back)-1]
	m.back = m.back[:len(m.back)-1]
	if !left.lent {
		left.selection.choices = m.selection.choices
		m.selection = left.selection
	}
	return m.begin()
}

// open shows the page of one thing. Its traffic is then the selection, and nothing else narrows it: with a site beside it,
// near and far would follow the site.
func (m *Model) open(kind, id, name string) tea.Cmd {
	s := m.selection
	s.choices = []choice{{apitypes.Term{Field: kind, Values: []string{id}}, name}}
	switch kind {
	case "host":
		return m.show(&host{address: id}, s)
	case "router":
		return m.show(&router{id: id}, s)
	case "interface":
		return m.show(&iface{id: id}, s)
	}
	return nil
}
