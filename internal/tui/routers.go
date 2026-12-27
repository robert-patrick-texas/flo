package tui

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

const statusEvery = 30 * time.Second

// routers is the health of each router, the worst first.
type routers struct {
	table
	find   string
	byName bool
}

func (r routers) clone() screen { return &r }

func (r *routers) asks(selection) []question {
	return []question{get("rows", "/routers?limit=1000&find="+url.QueryEscape(r.find), new(apitypes.RouterList), time.Minute), get("status", "/status", new(apitypes.Status), statusEvery)}
}

// trouble says how bad it is. 0: nothing is wrong.
func trouble(r apitypes.Router) int {
	switch {
	case r.Health.State == apitypes.RouterHealthStateSilent:
		return 3
	case len(r.Health.Faults) > 0:
		return 2
	case r.Health.State == apitypes.RouterHealthStateNever:
		return 1
	}
	return 0
}

func (r *routers) sorted(items []apitypes.Router) []apitypes.Router {
	return slices.SortedStableFunc(slices.Values(items), func(a, b apitypes.Router) int {
		if !r.byName {
			if c := cmp.Compare(trouble(b), trouble(a)); c != 0 {
				return c
			}
		}
		return cmp.Compare(a.Name, b.Name)
	})
}

func (r *routers) press(m *Model, key string) (tea.Cmd, bool) {
	switch key {
	case "s":
		r.byName, r.cursor = !r.byName, 0
		return nil, true
	case "f":
		m.over = &typed{title: "Find a router", help: "A part of its name or address. Nothing shows all routers.", done: func(m *Model, text string) (tea.Cmd, error) {
			r.find, r.cursor = strings.TrimSpace(text), 0
			return m.begin(), nil
		}}
		return nil, true
	}
	a, _ := got[apitypes.RouterList](m, "rows")
	if a == nil || len(a.Items) == 0 {
		return nil, false
	}
	if x := r.sorted(a.Items)[r.at(len(a.Items))]; key == "enter" || key == "o" {
		return m.open("router", fmt.Sprint(x.Id), x.Name), true
	}
	return nil, r.move(key, len(a.Items))
}

func (*routers) keys() string { return "Enter open  f find  s order" }

func (r *routers) draw(m *Model, w, h int) []string {
	r.active = true
	out := append(m.state(w, 1)[:1], "")
	title := "Routers, those with trouble first"
	if r.byName {
		title = "Routers by name"
	}
	if r.find != "" {
		title += ", with " + r.find
	}
	a, words := got[apitypes.RouterList](m, "rows")
	if a == nil {
		return append(append(out, strong(left(title, w))), wrap(words, w)...)
	}
	if int(a.Total) > len(a.Items) {
		title += fmt.Sprintf(", %d of %d", len(a.Items), a.Total)
	}
	if len(a.Items) == 0 {
		return append(out, strong(left(title, w)), "  No router. An admin adds them on the web, or by CSV.")
	}
	columns := []column{{width: 1, look: alarm}, {title: "Router", width: 15}, {title: "Site", width: 6, spare: true}, {title: "State", width: 9}, {title: "Rec/s", width: 7, right: true}, {title: "Lost", width: 6, right: true}, {title: "Past day", width: 12, look: cyan, spare: true}, {title: "Wrong"}}
	if w >= roomy {
		columns[1].width, columns[6].width = 24, 30
	}
	items := r.sorted(a.Items)
	var rows [][]string
	for _, x := range items {
		sign, lost, wrong := "", "-", strings.Join(x.Health.Faults, " ")
		if trouble(x) > 0 {
			sign = "!"
		}
		if x.Health.State == apitypes.RouterHealthStateReporting {
			lost = percent(x.Health.Lost) // of a silent router nobody knows what it would have sent
		}
		rows = append(rows, []string{sign, x.Name, x.Site.Name, string(x.Health.State), count(x.Health.RecordsPerSecond), lost, small(x.Health.Trend, columns[6].width), wrong})
	}
	room := h - len(out) - 5
	out = append(out, r.heading(title, len(rows), room, w))
	out = append(out, r.table.draw(columns, rows, w, room+1)...)
	return append(append(out, faint(strings.Repeat("─", w))), m.health(items[r.at(len(items))], w, 2)...)
}

// health says how one router does, in lines lines at most.
func (m *Model) health(r apitypes.Router, w, lines int) []string {
	h := r.Health
	words := "Nothing ever came from " + r.Address
	if h.Last != nil {
		words = fmt.Sprintf("Last packet %s from %s. Past day: %s records/s, %s at most. Clock %s", m.moment(*h.Last), r.Address, count(h.Average), count(h.Peak), clockWords(h.ClockMs))
	}
	out := []string{cut(words, w)}
	for _, f := range h.Faults {
		out = append(out, alarm(left("! "+f, w)))
	}
	switch {
	case len(h.Faults) > 0:
	case h.State == apitypes.RouterHealthStateReporting:
		out = append(out, "Nothing is wrong that flo knows of.")
	default:
		out = append(out, alarm("! Nothing comes from it. Look at the router and at the way to flo."))
	}
	return out[:min(len(out), lines)]
}

func clockWords(ms int64) string {
	d := time.Duration(ms) * time.Millisecond
	switch {
	case d.Abs() < time.Second:
		return "right"
	case d < 0:
		return length(-d) + " ahead"
	}
	return length(d) + " behind"
}

// router is the page of one router: how it does, what it sends, its interfaces, and what happened to it.
type router struct {
	table
	id     string
	events bool // in place of the interfaces
}

func (r router) clone() screen { return &r }

func (r *router) asks(s selection) []question {
	return []question{post("page", "/routers/"+url.PathEscape(r.id)+"/page", s.focus(), new(apitypes.RouterPage), s.every()), s.chart("time", apitypes.Query{Kind: apitypes.QueryKindSeries})}
}

func (r *router) press(m *Model, key string) (tea.Cmd, bool) {
	if key == "e" {
		r.events, r.cursor = !r.events, 0
		return nil, true
	}
	a, _ := got[apitypes.RouterPage](m, "page")
	switch {
	case a == nil:
		return nil, false
	case r.events:
		return nil, r.move(key, len(a.Events))
	case (key == "enter" || key == "o") && len(a.Interfaces) > 0:
		x := a.Interfaces[r.at(len(a.Interfaces))]
		return m.open("interface", fmt.Sprint(x.Id), x.Router.Name+" "+x.Name), true
	}
	return nil, r.move(key, len(a.Interfaces))
}

func (*router) keys() string { return "Enter open interface  e events" }

func (r *router) draw(m *Model, w, h int) []string {
	r.active = true
	a, words := got[apitypes.RouterPage](m, "page")
	if a == nil {
		return append([]string{strong("Router"), ""}, wrap(words, w)...)
	}
	x := a.Router
	out := []string{strong(cut("Router "+x.Name+" at "+x.Site.Name+", "+string(x.Health.State), w))}
	out = append(out, m.health(x, w, 3)...)
	for i, d := range a.Report.Domains {
		if i == 2 {
			out = append(out, fmt.Sprintf("%d more parts of the router send. The web shows them.", len(a.Report.Domains)-2))
			break
		}
		out = append(out, cut(m.sends(d), w))
	}
	if t, words := got[apitypes.Answer](m, "time"); t != nil {
		out = append(out, m.traffic(t, w, max(2, h/6))...)
	} else {
		out = append(out, wrap(words, w)...)
	}
	out = append(out, "")
	room := h - len(out) - 2
	if r.events {
		return append(out, r.happened(m, a.Events, w, room)...)
	}
	return append(out, r.interfaces(a.Interfaces, w, room)...)
}

// sends says what one part of a router sends.
func (m *Model) sends(d apitypes.RouterDomain) string {
	parts := []string{fmt.Sprintf("Sends %s, %s records/s", d.Format, count(d.RecordsPerSecond))}
	if d.ActiveSeconds != nil {
		parts = append(parts, fmt.Sprintf("active timeout %.0f s", *d.ActiveSeconds))
	}
	switch d.Sampling {
	case 0:
		parts = append(parts, "does not say if it samples")
	case 1:
		parts = append(parts, "not sampled")
	default:
		parts = append(parts, fmt.Sprintf("! SAMPLED 1 in %d: totals are wrong", d.Sampling))
	}
	if d.Egress {
		parts = append(parts, "! also meters what leaves")
	}
	if len(d.Missing) > 0 {
		parts = append(parts, "! misses "+strings.Join(d.Missing, ", "))
	}
	return strings.Join(parts, ", ")
}

func (r *router) interfaces(items []apitypes.Interface, w, room int) []string {
	out := []string{r.heading("Interfaces", len(items), room, w)}
	columns := []column{{title: "Interface", width: 14}, {title: "Role", width: 10}, {title: "Circuit", width: 14, spare: true}, {title: "In, past day", width: 12, right: true}, {title: "Counted", width: 7, right: true}, {title: "Description"}}
	var rows [][]string
	for _, x := range items {
		counted := "-"
		if x.CountedDay != nil {
			counted = percent(*x.CountedDay)
		}
		rows = append(rows, []string{x.Name, roleWords(x.Role), x.Circuit.Name, amount(x.BytesDay, apitypes.MeasureBytes), counted, x.Description})
	}
	if len(rows) == 0 {
		return append(out, "  None is known yet")
	}
	return append(out, r.table.draw(columns, rows, w, room+1)...)
}

func roleWords(r apitypes.InterfaceRole) string {
	if r == apitypes.InterfaceRoleNotSet {
		return "not set"
	}
	return string(r)
}

func (r *router) happened(m *Model, items []apitypes.RouterEvent, w, room int) []string {
	out := []string{r.heading("Events", len(items), room, w)}
	var rows [][]string
	for _, x := range items {
		rows = append(rows, []string{m.moment(x.At), string(x.Kind), x.Detail})
	}
	if len(rows) == 0 {
		return append(out, "  Nothing happened")
	}
	return append(out, r.table.draw([]column{{title: "When", width: 23}, {title: "What", width: 17}, {title: "Detail"}}, rows, w, room+1)...)
}
