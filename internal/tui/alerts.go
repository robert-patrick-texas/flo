package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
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
	return []question{get("alerts", "/alerts?limit=500&state="+a.state(), new(apitypes.AlertList), time.Minute),
		get("rules", "/alert-rules?limit=1000&state=all", new(apitypes.AlertRuleList), time.Minute)}
}

func (a *alerts) press(m *Model, key string) (tea.Cmd, bool) {
	if key == "a" {
		a.all, a.table = !a.all, table{}
		return m.begin(), true
	}
	list, _ := got[apitypes.AlertList](m, "alerts")
	if list == nil || len(list.Items) == 0 {
		return nil, false
	}
	ids := idsOf(list.Items, idOfAlert)
	x := list.Items[a.at(ids)]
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
	return nil, a.move(key, ids)
}

func idOfAlert(x apitypes.Alert) string { return fmt.Sprint(x.Id) }

func (*alerts) keys() string { return "Enter its traffic  o open  a open or all" }

// trafficOf shows the traffic that an alert is about, in its period and its direction.
func (m *Model) trafficOf(x apitypes.Alert) tea.Cmd {
	s := m.selection
	s.choices, s.time, s.direction = nil, x.Focus.Time, cmp.Or(apitypes.QueryDirection(x.Focus.Direction), apitypes.QueryDirectionBoth)
	for _, t := range x.Focus.Selection {
		s = s.with(choice{t, termWords(t, x.About)})
	}
	cmd := m.show(newOverview(), s)
	m.lent = true
	if x.Focus.Search == "" {
		return cmd
	}
	box := new(search) // the API makes choices of its text, so nothing of the alert is left out
	box.box.set(x.Focus.Search)
	m.over = box
	return tea.Batch(cmd, box.send(m))
}

// termWords names a term, with the names that are known. Nobody knows a thing by its number in the database, so that never
// stands there.
func termWords(t apitypes.Term, known []apitypes.Ref) string {
	values := slices.Clone(t.Values)
	_, field, _ := model.FindField(t.Field)
	for i, v := range values {
		if field.Kind == model.FieldID {
			values[i] = "(name not known)"
		}
		for _, r := range known {
			if r.Id == v && r.Kind == field.Name {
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

// blind says why the list of open alerts can lack one: flo cannot judge a rule, or the rules are not there yet.
func (a *alerts) blind(m *Model) string {
	rules, words := got[apitypes.AlertRuleList](m, "rules")
	switch {
	case a.all:
		return ""
	case rules == nil:
		return "Whether flo can judge its rules is not known: " + words
	}
	return format.CannotJudge(rules.Items)
}

func (a *alerts) draw(m *Model, w, h int) []string {
	a.active = true
	title := map[bool]string{false: "Open alerts", true: "All alerts, open ones first"}[a.all]
	list, words := got[apitypes.AlertList](m, "alerts")
	if list == nil {
		return append([]string{strong(left(title, w)), ""}, wrap(words, w)...)
	}
	blind := a.blind(m)
	if len(list.Items) == 0 {
		return append([]string{strong(left(title, w)), "", "  No " + map[bool]string{false: "open "}[a.all] + "alert to show here", ""}, wrap(blind, w)...)
	}
	if int(list.Total) > len(list.Items) {
		title += fmt.Sprintf(", %d of %d", len(list.Items), list.Total)
	}
	var rows [][]string
	for _, x := range list.Items {
		rows = append(rows, []string{map[bool]string{true: "!"}[x.State == apitypes.AlertStateOpen], string(x.Severity), m.moment(x.OpenedAt), x.Title})
	}
	ids := idsOf(list.Items, idOfAlert)
	x := list.Items[a.at(ids)]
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
	if blind != "" {
		foot = append(foot, wrap(blind, w)...)
	}
	return m.listAndFoot(&a.table, title, []column{{width: 1, look: alarm}, {title: "Severity", width: 9}, {title: "Since", width: 23}, {title: "What"}}, rows, ids, foot, w, h)
}

func (m *Model) listAndFoot(t *table, title string, columns []column, rows [][]string, ids, foot []string, w, h int) []string {
	return m.withDetail(t, title, columns, rows, ids, false, apitypes.Info{}, w, h, func(int) []string { return foot })
}

// disabled lists what is out of use, oldest first, and what it still does. Only admins see it.
type disabled struct{ table }

func (d disabled) clone() screen { return &d }

func (*disabled) asks(selection) []question {
	return []question{get("rows", "/disabled", new(apitypes.DisabledList), 5*time.Minute)}
}

func (d *disabled) press(m *Model, key string) (tea.Cmd, bool) {
	list, _ := got[apitypes.DisabledList](m, "rows")
	return nil, list != nil && d.move(key, idsOf(list.Items, idOfDisabled))
}

func idOfDisabled(x apitypes.Disabled) string { return x.Kind + " " + fmt.Sprint(x.Id) }

func (*disabled) keys() string { return "↑↓ move" }

func (d *disabled) draw(m *Model, w, h int) []string {
	d.active = true
	title := "Disabled things, oldest first"
	list, words := got[apitypes.DisabledList](m, "rows")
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
		rows = append(rows, []string{m.day(x.At), x.Kind, x.Name, x.By, format.Count(float64(x.Uses30Days))})
	}
	ids := idsOf(list.Items, idOfDisabled)
	x := list.Items[d.at(ids)]
	var users []string
	for _, r := range x.UsedBy {
		users = append(users, r.Kind+" "+r.Name)
	}
	foot := []string{cut(cmp.Or(x.Still, "It does nothing now."), w), cut("Used by: "+cmp.Or(strings.Join(users, ", "), "nothing"), w)}
	columns := []column{{title: "Since", width: 12}, {title: "Kind", width: 13}, {title: "Name"}, {title: "By", width: 18, spare: true}, {title: "Uses, 30 days", width: 13, right: true}}
	return m.listAndFoot(&d.table, title, columns, rows, ids, foot, w, h)
}
