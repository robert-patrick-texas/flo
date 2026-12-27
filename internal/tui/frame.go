package tui

import (
	"cmp"
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// The least size that the screens are made for.
const (
	leastWidth  = 60
	leastHeight = 16
)

type tab struct {
	key, name string
	role      apitypes.AccountRole
	open      func() screen
}

var tabs = []tab{
	{"1", "Overview", apitypes.AccountRoleReadOnly, func() screen { return new(overview) }},
	{"2", "Rankings", apitypes.AccountRoleReadOnly, func() screen { return newRanking("app") }},
	{"3", "Conversations", apitypes.AccountRoleReadOnly, func() screen { return new(conversations) }},
	{"4", "Flows", apitypes.AccountRoleReadOnly, func() screen { return new(flows) }},
	{"5", "Routers", apitypes.AccountRoleReadOnly, func() screen { return new(routers) }},
	{"6", "Alerts", apitypes.AccountRoleReadOnly, func() screen { return new(alerts) }},
	{"7", "Disabled", apitypes.AccountRoleAdmin, func() screen { return new(disabled) }},
}

// render gives the whole screen: four lines on top, the body, and the keys on the last line.
func (m *Model) render() string {
	w, h := m.width, m.height
	if w < leastWidth || h < leastHeight {
		return strings.Join(wrap(fmt.Sprintf("Make the window larger. flo needs %d by %d, and this is %d by %d.", leastWidth, leastHeight, w, h), max(w, 1)), "\n")
	}
	var body []string
	room := h - 5
	keys := ""
	if m.over != nil {
		body, keys = m.over.draw(m, w, room), m.over.keys()
	} else {
		body, keys = m.screen.draw(m, w, room), m.foot(w)
	}
	out := []string{m.tabs(w), m.how(w), m.chosen(w), m.note(w)}
	for i := range room {
		if i < len(body) {
			out = append(out, body[i])
		} else {
			out = append(out, "")
		}
	}
	return strings.Join(append(out, faint(cut(keys, w))), "\n")
}

func (m *Model) foot(w int) string {
	own := m.screen.keys()
	for i, rest := range []string{"/ search  t period  Esc back  ? all keys  q quit", "/ search  Esc back  ? all keys  q quit", "? all keys  q quit"} {
		if i == 0 && m.ofNow() {
			continue
		}
		if lipgloss.Width(own)+2+lipgloss.Width(rest) <= w {
			return strings.TrimSpace(own + "  " + rest)
		}
	}
	return "? all keys  q quit"
}

// tabs is the first line. The sign > stands before the open one.
func (m *Model) tabs(w int) string {
	for _, long := range []bool{true, false} {
		out := "flo"
		for _, t := range tabs {
			here := fmt.Sprintf("%T", t.open()) == fmt.Sprintf("%T", m.screen)
			switch {
			case !m.Me.Role.Allows(t.role):
			case here:
				out += ">" + strong(t.key+" "+t.name)
			case long:
				out += " " + t.key + " " + t.name
			default:
				out += " " + t.key
			}
		}
		if lipgloss.Width(out) <= w {
			return out
		}
	}
	return "flo"
}

// ofNow says that the screen shows a state. It has no period, no direction and no measure, and the selection does not narrow it.
func (m *Model) ofNow() bool {
	switch m.screen.(type) {
	case *routers, *alerts, *disabled:
		return true
	}
	return false
}

// measured says that the person can choose the measure. Conversations and records have bytes.
func (m *Model) measured() bool {
	switch m.screen.(type) {
	case *conversations, *flows:
		return false
	}
	return !m.ofNow()
}

// ofRouters says that the numbers are all that the chosen routers saw, and no part of a total (contract/query.md).
func (m *Model) ofRouters() bool {
	return !m.ofNow() && m.selection.query(apitypes.Query{}).View == apitypes.QueryViewInterface
}

// how is the second line: the period, the direction, the measure, and how live the screen is.
func (m *Model) how(w int) string {
	s := m.selection
	rest := gap + directionWords[s.direction]
	if m.ofNow() {
		return ends("As it is now", m.live.words(m), w)
	}
	if m.measured() {
		rest += gap + measureWords[s.measure]
	}
	words, period := periodWords(s.time), ""
	if infos := m.infos(); len(infos) > 0 {
		period = m.period(infos[0].From, infos[0].To)
	}
	now := m.live.words(m)
	long := words
	if period != "" {
		long += ": " + period
	}
	if lipgloss.Width(long+rest)+1+lipgloss.Width(now) > w {
		long = cmp.Or(period, words)
	}
	return ends(long+rest, now, w)
}

func (m *Model) chosen(w int) string {
	words, more := m.selection.words(), ""
	switch {
	case m.ofNow() && len(m.selection.choices) == 0:
		words = ""
	case m.ofNow():
		words += " does not narrow this list"
	case m.ofRouters():
		more = "as routers saw it"
	}
	infos := m.infos()
	if m.Demo || len(infos) > 0 && infos[0].Demo {
		more = strings.TrimSpace(more + gap + "DEMO NETWORK")
	}
	return strong(ends(words, more, w))
}

// note is the fourth line. It says how complete the numbers are, and it is always there.
func (m *Model) note(w int) string {
	if err := m.old(); err != nil {
		return alarm(left("! Old numbers. "+err.Error(), w))
	}
	infos := m.infos()
	if len(infos) == 0 {
		return ""
	}
	worst := infos[0]
	for _, i := range infos {
		if rank(i.Coverage) < rank(worst.Coverage) {
			worst = i
		}
	}
	read := resolutionWords[infos[0].Resolution]
	if newest := infos[0].Newest; !newest.IsZero() {
		read += ", data to " + m.exact(newest)
	}
	words := covered(worst.Coverage)
	if why := m.why(worst.Coverage); len(why) > 0 {
		words += ": " + why[0]
		if len(why) > 1 {
			words += fmt.Sprintf(" (%d more, press i)", len(why)-1)
		}
	}
	if lipgloss.Width(words)+2+lipgloss.Width(read) <= w {
		words = ends(words, read, w)
	}
	if worst.Coverage.Status == apitypes.CoverageStatusComplete {
		return left(words, w)
	}
	return alarm(left("! "+words, w))
}

// rank puts the least complete one first.
func rank(c apitypes.Coverage) float64 {
	switch {
	case c.Status == apitypes.CoverageStatusNone:
		return -1
	case c.Status == apitypes.CoverageStatusComplete:
		return 2
	case c.Share == nil:
		return 0
	}
	return *c.Share
}

var resolutionWords = map[apitypes.InfoResolution]string{apitypes.InfoResolutionMinute: "by the minute", apitypes.InfoResolutionN5Minutes: "by 5 minutes",
	apitypes.InfoResolutionHour: "by the hour", apitypes.InfoResolutionRecords: "from the records"}

// covered says how complete an answer is. 100% is only there when nothing is missing.
func covered(c apitypes.Coverage) string {
	switch {
	case c.Status == apitypes.CoverageStatusNone:
		return "No data"
	case c.Share == nil:
		return "Coverage not known"
	case *c.Share < 1:
		return partly(*c.Share) + " covered"
	case c.Status == apitypes.CoverageStatusComplete:
		return "100% covered"
	}
	return "Not complete"
}

// why gives each reason for a gap.
func (m *Model) why(c apitypes.Coverage) []string {
	var out []string
	for _, s := range c.Silent {
		out = append(out, m.silence(s))
	}
	if c.Lost > 0 {
		out = append(out, percent(c.Lost)+" of the records were lost")
	}
	return append(out, c.Notes...)
}

func (m *Model) silence(s apitypes.Silence) string {
	if s.To.IsZero() {
		return s.Router.Name + " silent since " + m.moment(s.From)
	}
	return s.Router.Name + " silent " + m.period(s.From, s.To)
}
