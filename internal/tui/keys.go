package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

// The keys that work on every screen. They stand on the page of the key ?.
var everywhere = [][2]string{
	{"1 to 7", "open a screen"},
	{"↑ ↓ PgUp PgDn", "move the mark"},
	{"Enter", "narrow to the marked row, or open it"},
	{"o", "open the page of a host, a router or an interface"},
	{"Esc", "one step back"},
	{"/", "search: a site, a host, an address, port 445, app:backup"},
	{"x  X", "take out the last choice, or all of them"},
	{"t", "choose the period"},
	{"d", "in and out, in only, out only"},
	{"m", "bits a second, bytes, packets, flows"},
	{"i", "about these numbers: what is missing or wrong, and why"},
	{"Space", "stop and start live updates"},
	{"r", "ask again now"},
	{"q", "leave"},
}

func (m *Model) press(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	if key == "ctrl+c" {
		return tea.Quit
	}
	if m.over != nil {
		if key == "esc" {
			m.over = nil
			return nil
		}
		return m.over.press(m, msg)
	}
	if cmd, ok := m.screen.press(m, key); ok {
		return cmd
	}
	for _, t := range tabs {
		if key == t.key && m.Me.Role.Allows(t.role) {
			s := m.selection
			return m.show(t.open(), s)
		}
	}
	return m.common(key)
}

func (m *Model) common(key string) tea.Cmd {
	own := m.own()
	choices := m.selection.choices
	switch key {
	case "q":
		return tea.Quit
	case "ctrl+z":
		return tea.Suspend
	case "esc":
		return m.goBack()
	case "/":
		m.over = new(search)
	case "x":
		if len(choices) > own {
			return m.change(choices[:len(choices)-1])
		}
	case "X":
		if len(choices) > own {
			return m.change(choices[:own])
		}
	case "t":
		if !m.ofNow() {
			m.over = periodPicker(m)
		}
	case "d":
		if m.ofNow() {
			return nil
		}
		m.selection.direction = after(directions, m.selection.direction, 1)
		return m.begin()
	case "m":
		if !m.measured() {
			return nil
		}
		m.selection.measure = after(measures, m.selection.measure, 1)
		return m.begin()
	case "i":
		m.over = &page{lines: m.about}
	case "?":
		m.over = &page{lines: m.help}
	case "space":
		m.live.paused = !m.live.paused
		return m.refresh()
	case "r":
		return m.ask(func(question, *answer) bool { return true })
	}
	return nil
}

// own is how many choices belong to the screen itself: the page of a host is about that host.
func (m *Model) own() int {
	switch m.screen.(type) {
	case *host, *router, *iface:
		return 1
	}
	return 0
}

func periodPicker(m *Model) overlay {
	p := &picker{title: "Period"}
	for i, x := range periods {
		p.items = append(p.items, x.words)
		if x.time == m.selection.time {
			p.list.cursor = i
		}
	}
	p.items = append(p.items, "Another period")
	p.chosen = func(m *Model, i int) tea.Cmd {
		if i < len(periods) {
			return m.during(periods[i].time)
		}
		m.over = &typed{title: "Period", help: "Write 90m, 6h or 7d, or a start and an end:\n2026-12-26 08:00 to 2026-12-26 10:00\n2026-12-24 to 2026-12-25 is one day.\n22:00 to 02:00 is the last time that the clock showed 22:00, and the 02:00 after it.",
			done: func(m *Model, text string) (tea.Cmd, error) {
				t, err := readPeriod(text, m.now(), m.Zone)
				if err != nil {
					return nil, err
				}
				return m.during(t), nil
			}}
		return nil
	}
	return p
}

func (m *Model) during(t apitypes.TimeRange) tea.Cmd {
	m.selection.time = t
	return m.begin()
}

// help is the page of the key ?.
func (m *Model) help(w int) []string {
	out := []string{strong("Keys on every screen")}
	columns := []column{{width: 15, look: strong}, {}}
	add := func(keys [][2]string) {
		for _, k := range keys {
			out = append(out, line(fitted(columns, w), k[:], "  ", true))
		}
	}
	add(everywhere)
	out = append(out, "", strong("Keys of one screen"))
	add([][2]string{
		{"Tab", "Overview, host, interface: go to the next list"},
		{"← →", "Rankings: show by the next thing"},
		{"g", "Rankings: choose what to show by"},
		{"c", "Rankings: compare with the period before, a day or a week ago"},
		{"s", "Rankings, conversations, flows, routers: another order"},
		{"n  b", "Conversations, flows: next page, page before"},
		{"Home", "Conversations, flows: to the top. A list with a marked row is held until then"},
		{"O", "Conversations, flows: open the host at the other end"},
		{"f", "Routers: find by name or address"},
		{"e", "Page of a router: its events, or its interfaces"},
		{"w", "Conversations: only those seen in one direction"},
		{"a", "Alerts: open ones, or all"},
	})
	return append(out, "", strong("Signs"), "  ≥ one direction has no data, so the truth is this or more", "  × no data at this time. It is never 0", "  ! something is missing or wrong")
}

// about is the page of the key i.
func (m *Model) about(w int) []string {
	out := []string{strong("About these numbers")}
	if m.ofRouters() {
		out = append(append(out, ""), wrap("This is all that the chosen routers saw, counted or not. Never add it to a total of the enterprise.", w)...)
	}
	seen := map[string]bool{}
	for _, info := range m.infos() {
		lines := append([]string{"", format.Covered(info.Coverage) + ", " + resolutionWords[info.Resolution] + ", " + m.period(info.From, info.To)}, m.why(info.Coverage)...)
		for i, text := range lines {
			if i > 0 && !seen[text] {
				out = append(out, wrap(text, w)...)
			}
			seen[text] = true
		}
	}
	if len(out) == 1 {
		out = append(out, "", "No numbers here.")
	}
	if s, _ := got[apitypes.Status](m, "status"); s != nil && len(s.Faults) > 0 {
		out = append(out, "", strong("Wrong now"))
		for _, f := range s.Faults {
			out = append(out, wrap("! "+f, w)...)
		}
	}
	if err := m.live.err; err != nil {
		out = append(append(out, "", strong("Not live")), wrap(err.Error(), w)...)
	}
	return out
}
