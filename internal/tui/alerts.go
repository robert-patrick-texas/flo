package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// alerts shows what is wrong now. The API leaves out what the role may not see.
type alerts struct {
	table
	all bool
}

func (a alerts) clone() screen { return &a }

func (a *alerts) state() string {
	if a.all {
		return "all"
	}
	return "open"
}

func (a *alerts) asks(selection) []question {
	return []question{get("alerts", "/alerts?limit=500&state="+a.state(), new(apitypes.AlertList), time.Minute)}
}

func (a *alerts) press(m *Model, key string) (tea.Cmd, bool) {
	if key == "a" {
		a.all, a.cursor = !a.all, 0
		return m.begin(), true
	}
	list, _ := got[apitypes.AlertList](m, "alerts")
	if list == nil || len(list.Items) == 0 {
		return nil, false
	}
	x := list.Items[a.at(len(list.Items))]
	switch key {
	case "enter":
		return m.trafficOf(x), true
	case "o":
		for _, r := range x.About {
			if cmd := m.open(r.Kind, r.Id, r.Name); cmd != nil {
				return cmd, true
			}
		}
		return nil, true
	}
	return nil, a.move(key, len(list.Items))
}

func (*alerts) keys() string { return "Enter its traffic  o open  a open or all" }

// trafficOf shows the traffic that an alert is about, in its period.
func (m *Model) trafficOf(x apitypes.Alert) tea.Cmd {
	s := m.selection
	s.choices, s.time = nil, x.Focus.Time
	for _, t := range x.Focus.Selection {
		s = s.with(choice{t, termWords(t, x.About)})
	}
	cmd := m.show(new(overview), s)
	if x.Focus.Search == "" {
		return cmd
	}
	box := new(search) // the API makes choices of its text, so nothing of the alert is left out
	box.box.set(x.Focus.Search)
	m.over = box
	return tea.Batch(cmd, box.send(m))
}

// termWords names a term, with the names that are known.
func termWords(t apitypes.Term, known []apitypes.Ref) string {
	values := slices.Clone(t.Values)
	for i, v := range values {
		for _, r := range known {
			if r.Id == v && r.Kind == strings.TrimPrefix(strings.TrimPrefix(t.Field, "near."), "far.") {
				values[i] = r.Name
			}
		}
	}
	words := t.Field + ":" + strings.Join(values, ",")
	if t.Op == apitypes.TermOpNot {
		return "not " + words
	}
	return words
}

func (a *alerts) draw(m *Model, w, h int) []string {
	a.active = true
	title := map[bool]string{false: "Open alerts", true: "All alerts, open ones first"}[a.all]
	list, words := got[apitypes.AlertList](m, "alerts")
	if list == nil {
		return append([]string{strong(left(title, w)), ""}, wrap(words, w)...)
	}
	if len(list.Items) == 0 {
		return []string{strong(left(title, w)), "", "  None"}
	}
	if int(list.Total) > len(list.Items) {
		title += fmt.Sprintf(", %d of %d", len(list.Items), list.Total)
	}
	var rows [][]string
	for _, x := range list.Items {
		rows = append(rows, []string{map[bool]string{true: "!"}[x.State == apitypes.AlertStateOpen], string(x.Severity), m.moment(x.OpenedAt), x.Title})
	}
	x := list.Items[a.at(len(rows))]
	foot := append(wrap(x.Why, w), "")
	switch {
	case !x.ClosedAt.IsZero():
		foot = append(foot, "Closed "+m.moment(x.ClosedAt))
	case x.SeenBy != "":
		foot = append(foot, cut(x.SeenBy+" looks at it.", w))
	default:
		foot = append(foot, "Nobody looks at it yet.")
	}
	foot = append(foot, cut("Rule: "+x.Rule.Name, w))
	return m.listAndFoot(&a.table, title, []column{{width: 1, look: alarm}, {title: "Severity", width: 9}, {title: "Since", width: 23}, {title: "What"}}, rows, foot, w, h)
}

func (m *Model) listAndFoot(t *table, title string, columns []column, rows [][]string, foot []string, w, h int) []string {
	return m.withDetail(t, title, columns, rows, false, apitypes.Info{}, w, h, func(int) []string { return foot })
}

// disabled lists what is out of use, oldest first, and what it still does. Only admins see it.
type disabled struct{ table }

func (d disabled) clone() screen { return &d }

func (*disabled) asks(selection) []question {
	return []question{get("rows", "/disabled", new(apitypes.DisabledList), 5*time.Minute)}
}

func (d *disabled) press(m *Model, key string) (tea.Cmd, bool) {
	list, _ := got[apitypes.DisabledList](m, "rows")
	return nil, list != nil && d.move(key, len(list.Items))
}

func (*disabled) keys() string { return "↑↓ move" }

func (d *disabled) draw(m *Model, w, h int) []string {
	d.active = true
	const title = "Disabled things, oldest first"
	list, words := got[apitypes.DisabledList](m, "rows")
	if list == nil {
		return append([]string{strong(left(title, w)), ""}, wrap(words, w)...)
	}
	if len(list.Items) == 0 {
		return []string{strong(left(title, w)), "", "  None"}
	}
	var rows [][]string
	for _, x := range list.Items {
		rows = append(rows, []string{m.day(x.At), x.Kind, x.Name, x.By, count(float64(x.Uses30Days))})
	}
	x := list.Items[d.at(len(rows))]
	var users []string
	for _, r := range x.UsedBy {
		users = append(users, r.Kind+" "+r.Name)
	}
	foot := []string{cut(cmp.Or(x.Still, "It does nothing now."), w), cut("Used by: "+cmp.Or(strings.Join(users, ", "), "nothing"), w)}
	columns := []column{{title: "Since", width: 12}, {title: "Kind", width: 13}, {title: "Name"}, {title: "By", width: 18, spare: true}, {title: "Uses, 30 days", width: 13, right: true}}
	return m.listAndFoot(&d.table, title, columns, rows, foot, w, h)
}
