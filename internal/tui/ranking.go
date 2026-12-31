package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// ranking is one long list, that can be shown by another thing with a key: pick a row, and see what it is made of.
type ranking struct {
	by      dimension
	order   apitypes.QueryOrder
	compare apitypes.CompareWith
	table
}

func newRanking(field string) *ranking {
	return &ranking{by: dimensions[dimensionOf(field)], order: apitypes.QueryOrderBoth}
}

func (r ranking) clone() screen { return &r }

func (r *ranking) asks(s selection) []question {
	if r.by.needsRouter(s) {
		return nil
	}
	q := apitypes.Query{Kind: apitypes.QueryKindRanking, GroupBy: []string{r.by.field}, Limit: 40, Order: r.order, Trend: true, BothEnds: model.OwnTraffic([]string{r.by.field})}
	if r.compare != "" {
		q.Compare.With = r.compare
	}
	return []question{s.chart("rows", q)}
}

// deeper is what a chosen row is shown by next: the first of these that is not chosen yet.
var deeper = []string{"near.site", "app", "near.host", "far.host", "service"}

func (r *ranking) next(s selection) dimension {
	taken := map[string]bool{}
	for _, c := range s.choices {
		taken[c.term.Field] = true
	}
	for _, field := range deeper {
		d := dimensions[dimensionOf(field)]
		if !taken[d.chosen(apitypes.Key{}).term.Field] {
			return d
		}
	}
	return r.by
}

var orderWords = map[apitypes.QueryOrder]string{apitypes.QueryOrderBoth: "largest first", apitypes.QueryOrderIn: "most in first", apitypes.QueryOrderOut: "most out first", apitypes.QueryOrderName: "by name",
	apitypes.QueryOrderChange: "largest change first", apitypes.QueryOrderGrew: "largest growth first", apitypes.QueryOrderChangePercent: "largest change in percent first"}

var compares = []apitypes.CompareWith{"", apitypes.CompareWithPrevious, apitypes.CompareWithDayBefore, apitypes.CompareWithWeekBefore}

var compareWords = map[apitypes.CompareWith]string{apitypes.CompareWithPrevious: "against the period before", apitypes.CompareWithDayBefore: "against the day before", apitypes.CompareWithWeekBefore: "against the week before"}

func (r *ranking) orders() []apitypes.QueryOrder {
	if r.compare == "" {
		return []apitypes.QueryOrder{apitypes.QueryOrderBoth, apitypes.QueryOrderIn, apitypes.QueryOrderOut, apitypes.QueryOrderName}
	}
	return []apitypes.QueryOrder{apitypes.QueryOrderChange, apitypes.QueryOrderGrew, apitypes.QueryOrderChangePercent, apitypes.QueryOrderBoth}
}

func (r *ranking) press(m *Model, key string) (tea.Cmd, bool) {
	switch key {
	case "right", "tab":
		return r.showBy(m, after(dimensions, r.by, 1)), true
	case "left", "shift+tab":
		return r.showBy(m, after(dimensions, r.by, -1)), true
	case "g":
		p := &picker{title: "Show by", list: table{cursor: dimensionOf(r.by.field)}}
		for _, d := range dimensions {
			p.items = append(p.items, d.title)
		}
		p.chosen = func(m *Model, i int) tea.Cmd { return r.showBy(m, dimensions[i]) }
		m.over = p
		return nil, true
	case "s":
		r.order, r.table = after(r.orders(), r.order, 1), table{}
		return m.begin(), true
	case "c":
		r.compare = after(compares, r.compare, 1)
		r.order, r.table = r.orders()[0], table{}
		return m.begin(), true
	}
	a, _ := got[apitypes.Answer](m, "rows")
	if a == nil || len(a.Rows) == 0 {
		return nil, false
	}
	ids := idsOf(a.Rows, idOfRow)
	k := a.Rows[r.at(ids)].Key[0]
	switch key {
	case "enter":
		s, below := m.selection.with(r.by.chosen(k)), *r
		if len(s.choices) == len(m.selection.choices) {
			return nil, true // it was chosen before
		}
		below.by, below.table = r.next(s), table{}
		return m.show(&below, s), true
	case "o":
		return m.openRow(r.by.field, k), true
	}
	return nil, r.move(key, ids)
}

// showBy keeps the selection and shows it by another thing.
func (r *ranking) showBy(m *Model, d dimension) tea.Cmd {
	r.by, r.table = d, table{}
	return m.begin()
}

func (*ranking) keys() string { return "Enter narrow  ←→ g show by  c compare" }

func (r *ranking) draw(m *Model, w, h int) []string {
	r.active = true
	title := r.by.title + ", " + orderWords[r.order]
	if r.compare != "" {
		title += ", " + compareWords[r.compare]
	}
	a, words := got[apitypes.Answer](m, "rows")
	if r.by.needsRouter(m.selection) {
		a, words = nil, "Name a router first: press / and type router:s01-wan-r01, or role:wan for all of them. Without one, most of the traffic into the sites would be missing."
	}
	if a == nil {
		return append([]string{strong(left(title, w)), ""}, wrap(words, w)...)
	}
	var note []string
	if r.by.field == "router" && m.selection.counted() {
		note = wrap("Each flow stands in the row of the router that counted it. Traffic into a site is counted where it enters, often in a data center.", w)
	}
	if a.BothEnds {
		note = wrap(BothEnds, w)
	}
	r.table.at(idsOf(a.Rows, idOfRow)) // the mark goes with its row
	columns, cells := r.usual(m, a, w)
	if r.compare != "" {
		columns, cells = r.compared(m, a, w)
	}
	var rows [][]string
	for _, row := range a.Rows {
		rows = append(rows, cells(nameOf(row.Key[0]), row))
	}
	room := h - 4 - len(note)
	out := []string{r.heading(title, len(rows), room-1, w)}
	list := r.table.draw(columns, rows, w, room)
	total := strong(line(fitted(columns, w), cells("All of it", a.Total), "  ", false))
	out = append(out, list[0], total)
	out = append(out, list[1:]...)
	if len(rows) == 0 {
		out = append(out, nothing(a.Info))
	}
	if rest := restWords(m, a); rest != "" {
		out = append(out, faint(cut("  "+rest, w)))
	}
	return append(out, note...)
}

const (
	roomy    = 110 // the width from which on a list has more columns
	longName = 34
)

type cells func(name string, row apitypes.Row) []string

// usual has the columns of one period: how much, its share, each direction, and a small line.
func (r *ranking) usual(m *Model, a *apitypes.Answer, w int) ([]column, cells) {
	d := m.selection.direction
	columns := []column{{title: r.by.title}, {title: "Total", width: 10, right: true}, {title: "Share", width: 6, right: true}}
	used := 2 + 10 + 6 + 2
	two := d == apitypes.QueryDirectionBoth
	if two {
		columns = append(columns, column{title: "In", width: 10, right: true}, column{title: "Out", width: 10, right: true})
		used += 22
	}
	line := 14
	bars := 0
	if w >= roomy { // the bars take what is left
		line, columns[0].width = 30, longName
		bars = w - used - columns[0].width - line - 2
		columns = append(columns, column{width: bars, look: blue})
	}
	columns = append(columns, column{title: "Over time", width: line, look: cyan, spare: true})
	top := 0.0
	for _, row := range a.Rows {
		if v, _ := both(row.In, row.Out, d); v != nil {
			top = max(top, *v)
		}
	}
	return columns, func(name string, row apitypes.Row) []string {
		out := []string{name, figure(row.In, row.Out, d, a.Measure), part(row, a.Total, d)}
		if two {
			out = append(out, amount(row.In, a.Measure), amount(row.Out, a.Measure))
		}
		if v, _ := both(row.In, row.Out, d); bars > 0 {
			if len(row.Key) == 0 {
				v = nil // a bar for the total would be longer than its room
			}
			out = append(out, bar(v, top, bars))
		}
		return append(out, small(row.Trend, line))
	}
}

// compared has the columns of two periods. A change is not sure when enough is missing in one of them to matter.
func (r *ranking) compared(m *Model, a *apitypes.Answer, w int) ([]column, cells) {
	d := m.selection.direction
	change := "Change"
	if format.Unsure(a.Info.Coverage, a.Before.Coverage) {
		change = "Not sure"
	}
	name, line := 0, 10
	if w >= roomy {
		name, line = longName, w-longName-2-10-10-11-7-5
	}
	columns := []column{{title: r.by.title, width: name}, {title: "Now", width: 10, right: true}, {title: "Before", width: 10, right: true}, {title: change, width: 11, right: true}, {title: "", width: 7, right: true}, {title: "Over time", width: line, look: cyan, spare: true}}
	return columns, func(name string, row apitypes.Row) []string {
		by, percent := changed(row, d)
		return []string{name, figure(row.In, row.Out, d, a.Measure), figure(row.BeforeIn, row.BeforeOut, d, a.Measure), signed(by, a.Measure), percent, small(row.Trend, line)}
	}
}

// changed gives the change of a row, and in percent. Without a number in each period there is no change to tell.
func changed(row apitypes.Row, d apitypes.QueryDirection) (*float64, string) {
	now, known := both(row.In, row.Out, d)
	before, knownBefore := both(row.BeforeIn, row.BeforeOut, d)
	if !known || !knownBefore {
		return nil, "-"
	}
	by := *now - *before
	switch {
	case *before == 0 && *now == 0:
		return &by, "0%"
	case *before == 0:
		return &by, "new"
	case by < 0:
		return &by, "-" + narrow(-by / *before)
	}
	return &by, "+" + narrow(by / *before)
}
