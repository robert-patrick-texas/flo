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
		r.byName, r.table = !r.byName, table{}
		return nil, true
	case "f":
		m.over = &typed{title: "Find a router", help: "A part of its name or address. Nothing shows all routers.", done: func(m *Model, text string) (tea.Cmd, error) {
			r.find, r.table = strings.TrimSpace(text), table{}
			return m.begin(), nil
		}}
		return nil, true
	}
	a, _ := got[apitypes.RouterList](m, "rows")
	if a == nil || len(a.Items) == 0 {
		return nil, false
	}
	items := r.sorted(a.Items)
	ids := idsOf(items, idOfRouter)
	if x := items[r.at(ids)]; key == "enter" || key == "o" {
		return m.open("router", idOfRouter(x), x.Name), true
	}
	return nil, r.move(key, ids)
}

func idOfRouter(x apitypes.Router) string       { return fmt.Sprint(x.Id) }
func idOfInterface(x apitypes.Interface) string { return fmt.Sprint(x.Id) }
func idOfEvent(x apitypes.RouterEvent) string   { return fmt.Sprint(x.At, x.Kind, x.Detail) }

func (*routers) keys() string { return "Enter open  f find  s order" }

func (r *routers) draw(m *Model, w, h int) []string {
	r.active = true
	out := append(m.state(w, 1), "")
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
		now := rate(x.Health.RecordsPerSecond)
		if x.Health.State == apitypes.RouterHealthStateUnknown { // the API gives 0 for what it does not know
			now = "-"
		}
		if x.Health.State == apitypes.RouterHealthStateReporting {
			lost = narrow(x.Health.Lost) // of a silent router nobody knows what it would have sent
		}
		rows = append(rows, []string{sign, x.Name, x.Site.Name, string(x.Health.State), now, lost, small(x.Health.Trend, columns[6].width), wrong})
	}
	foot := m.health(items[r.at(idsOf(items, idOfRouter))], w, 1)
	room := h - len(out) - len(foot) - 3
	out = append(out, r.heading(title, len(rows), room, w))
	out = append(out, r.table.draw(columns, rows, w, room+1)...)
	return append(append(out, faint(strings.Repeat("─", w))), foot...)
}

// health says how one router does, with most faults at most.
func (m *Model) health(r apitypes.Router, w, most int) []string {
	h := r.Health
	words := "Nothing ever came from " + r.Address
	if h.Last != nil {
		words = fmt.Sprintf("Last packet %s from %s. Past day: %s records/s, %s at most. Clock %s", m.moment(*h.Last), r.Address, rate(h.Average), rate(h.Peak), clockWords(h.ClockMs))
	}
	out := wrap(words, w)
	for i, f := range h.Faults {
		if i == most {
			out = append(out, alarm(fmt.Sprintf("! %d more", len(h.Faults)-most)))
			break
		}
		for _, line := range wrap("! "+f, w) {
			out = append(out, alarm(line))
		}
	}
	switch {
	case len(h.Faults) > 0:
	case h.State == apitypes.RouterHealthStateReporting:
		out = append(out, "Nothing is wrong that flo knows of.")
	default:
		for _, line := range wrap("! Nothing comes from it. Look at the router and at the way to flo.", w) {
			out = append(out, alarm(line))
		}
	}
	return out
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
		r.events, r.table = !r.events, table{}
		return nil, true
	}
	a, _ := got[apitypes.RouterPage](m, "page")
	switch {
	case a == nil:
		return nil, false
	case r.events:
		return nil, r.move(key, idsOf(a.Events, idOfEvent))
	case (key == "enter" || key == "o") && len(a.Interfaces) > 0:
		x := a.Interfaces[r.at(idsOf(a.Interfaces, idOfInterface))]
		return m.open("interface", idOfInterface(x), x.Router.Name+" "+x.Name), true
	}
	return nil, r.move(key, idsOf(a.Interfaces, idOfInterface))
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
	out = append(out, m.health(x, w, max(1, h/8))...)
	for i, d := range a.Report.Domains {
		if i == 2 {
			out = append(out, fmt.Sprintf("%d more parts of the router send. The web shows them.", len(a.Report.Domains)-2))
			break
		}
		out = append(out, wrap(sends(d, len(a.Report.MeasuredLeaving) > 0), w)...)
	}
	if t, words := got[apitypes.Answer](m, "time"); t != nil {
		out = append(out, m.traffic(t, w, max(2, h/6))...)
	} else {
		out = append(out, wrap(words, w)...)
	}
	out = append(out, "")
	out = out[:min(len(out), h-3)] // the list keeps its title, its columns and the marked row
	if r.events {
		return append(out, r.happened(m, a.Events, w, h-len(out))...)
	}
	return append(out, r.interfaces(a.Interfaces, w, h-len(out)-2)...)
}

// sends says what one part of a router sends. leaving: the settings ask for records of what leaves it.
func sends(d apitypes.RouterDomain, leaving bool) string {
	parts := []string{fmt.Sprintf("Sends %s, %s records/s", d.Format, rate(d.RecordsPerSecond))}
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
	switch {
	case d.Egress && !leaving:
		parts = append(parts, "! also measures what leaves")
	case leaving && !d.Egress:
		parts = append(parts, "! does not measure what leaves")
	}
	if len(d.Missing) > 0 {
		parts = append(parts, "! misses "+strings.Join(d.Missing, ", "))
	}
	return strings.Join(parts, ", ")
}

func (r *router) interfaces(items []apitypes.Interface, w, room int) []string {
	r.at(idsOf(items, idOfInterface)) // the mark goes with its row
	out := []string{r.heading("Interfaces", len(items), room, w)}
	columns := []column{{title: "Interface", width: 14}, {title: "Role", width: 10}, {title: "Circuit", width: 14, spare: true}, {title: "In, past day", width: 12, right: true}, {title: "Counted", width: 7, right: true}, {title: "Description"}}
	var rows [][]string
	for _, x := range items {
		counted := "-"
		if x.CountedDay != nil {
			counted = narrow(*x.CountedDay)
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

// happened lists the events, and under them all the words of the marked one: they are too long for a line.
func (r *router) happened(m *Model, items []apitypes.RouterEvent, w, h int) []string {
	if len(items) == 0 {
		return []string{strong(left("Events", w)), "  Nothing happened"}
	}
	var rows [][]string
	for _, x := range items {
		rows = append(rows, []string{m.moment(x.At), string(x.Kind), x.Detail})
	}
	columns := []column{{title: "When", width: 23}, {title: "What", width: 17}, {title: "Detail"}}
	return m.withDetail(&r.table, "Events", columns, rows, idsOf(items, idOfEvent), false, apitypes.Info{}, w, h, func(i int) []string { return wrap(items[i].Detail, w) })
}
