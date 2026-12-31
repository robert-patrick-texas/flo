package tui

import (
	"cmp"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// dimension is a thing that traffic can be shown by.
type dimension struct {
	field string // in group_by
	title string
	chip  string // before the name of a value in the selection
}

// counted says that the numbers are those of the routers that count. The one that counts the traffic into a site stands in a data
// center, so a list by circuit or interface would leave most of it out. flo top refuses that too.
func (s selection) counted() bool {
	return s.query(apitypes.Query{}).View == apitypes.QueryViewCounted
}

func (d dimension) needsRouter(s selection) bool {
	return (d.field == "interface" || d.field == "circuit") && s.counted()
}

var dimensions = []dimension{
	{"app", "Applications", ""},
	{"near.site", "Sites", ""},
	{"near.host", "Hosts", ""},
	{"near.server", "Servers", "server "},
	{"far.host", "Hosts at the other end", "other end "},
	{"far.site", "Sites at the other end", "other end "},
	{"far.provider", "Clouds and providers", ""},
	{"far.as", "Networks by AS number", ""},
	{"service", "Ports", ""},
	{"group", "Traffic groups", ""},
	{"near.organization", "Organizations", ""},
	{"near.label", "Labels", ""},
	{"near.region", "Regions", ""},
	{"initiator", "Who started it", "started by "},
	{"protocol", "Protocols", ""},
	{"dscp", "DSCP", "DSCP "},
	{"tag", "Tags", "tag "},
	{"router", "Routers", ""},
	{"interface", "Interfaces", ""},
	{"circuit", "Circuits", ""},
}

// BothEnds stands below a list of hosts, sites or servers (contract/query.md, "both_ends"). The web pages say the same.
const BothEnds = "Each with all of its own traffic. What two of them exchange is in both rows."

func dimensionOf(field string) int {
	return slices.IndexFunc(dimensions, func(d dimension) bool { return d.field == field })
}

func nameOf(k apitypes.Key) string { return cmp.Or(k.Name, k.Id) }

// chosen makes the choice of one value. Without an end, a term is about the near one (contract/query.md).
func (d dimension) chosen(k apitypes.Key) choice {
	return choice{apitypes.Term{Field: strings.TrimPrefix(d.field, "near."), Values: []string{k.Id}}, d.chip + nameOf(k)}
}

// openRow opens the page of a row, when its kind of thing has one.
func (m *Model) openRow(field string, k apitypes.Key) tea.Cmd {
	return m.open(strings.TrimPrefix(strings.TrimPrefix(field, "near."), "far."), k.Id, nameOf(k))
}

// ranked is a short ranking: the names, and how much.
type ranked struct {
	name string // of the question
	dimension
	table
}

func newRanked(name, field, title string) ranked {
	d := dimensions[dimensionOf(field)]
	d.title = cmp.Or(title, d.title)
	return ranked{name: name, dimension: d}
}

func (r *ranked) question(s selection, limit int64) question {
	return s.chart(r.name, apitypes.Query{Kind: apitypes.QueryKindRanking, GroupBy: []string{r.field}, Limit: limit, BothEnds: model.OwnTraffic([]string{r.field})})
}

func (r *ranked) draw(m *Model, w, h int) []string {
	a, words := got[apitypes.Answer](m, r.name)
	if a == nil {
		return append([]string{strong(left(r.title, w))}, wrap(words, w)...)
	}
	r.table.at(idsOf(a.Rows, idOfRow)) // the mark goes with its row
	rest := restWords(m, a)
	var note []string
	if a.BothEnds && h >= roomForNote {
		note = wrap("What two of them exchange is in both rows.", w-2)
	}
	room := h - 1 - len(note)
	if rest != "" {
		room--
	}
	title := r.title
	if r.active {
		title = ">" + title
	}
	out := []string{r.heading(title, len(a.Rows), room, w)}
	var rows [][]string
	for _, row := range a.Rows {
		rows = append(rows, []string{nameOf(row.Key[0]), figure(row.In, row.Out, m.selection.direction, a.Measure)})
	}
	if len(rows) == 0 {
		out = append(out, nothing(a.Info))
	}
	out = append(out, r.table.draw([]column{{}, {width: 10, right: true}}, rows, w, room)...)
	if rest != "" {
		out = append(out, faint(left("  "+rest, w)))
	}
	for _, words := range note {
		out = append(out, faint(left("  "+words, w)))
	}
	return out
}

// roomForNote is the height from which on a short list has room for a note.
const roomForNote = 10

// nothing says why a list has no rows. Only a complete answer knows that there was no traffic.
func nothing(info apitypes.Info) string {
	if info.Coverage.Status == apitypes.CoverageStatusComplete {
		return "  No traffic"
	}
	return "  Nothing seen"
}

// restWords says how much has no row, or "".
func restWords(m *Model, a *apitypes.Answer) string {
	row := a.Rest.Row
	v, _ := both(row.In, row.Out, m.selection.direction)
	if a.Rest.Count == 0 && (v == nil || *v == 0) {
		return ""
	}
	name := "Other"
	if a.Rest.Count > 0 {
		name = format.Count(float64(a.Rest.Count)) + " more"
	}
	return name + ", " + figure(row.In, row.Out, m.selection.direction, a.Measure)
}

// lists are several rankings side by side. Tab goes from one to the next.
type lists struct {
	all []ranked
	at  int
}

func (l lists) clone() lists {
	l.all = slices.Clone(l.all)
	return l
}

func (*lists) keys() string { return "Tab next list  Enter narrow  o open host" }

func (l *lists) asks(s selection) []question {
	var out []question
	for i := range l.all {
		out = append(out, l.all[i].question(s, 20))
	}
	return out
}

func (l *lists) draw(m *Model, w, h int) []string {
	first, some := l.shown(w)
	widths := widthsOf(some, w)
	var blocks [][]string
	for i := range some {
		some[i].active = first+i == l.at
		blocks = append(blocks, some[i].draw(m, widths[i], h))
	}
	return beside(widths, blocks...)
}

// shown gives the lists that have room, always with the one that the keys move in.
func (l *lists) shown(w int) (first int, some []ranked) {
	const least = 24
	n := max(1, min(len(l.all), (w+len(gap))/(least+len(gap))))
	first = max(0, min(l.at, len(l.all)-n))
	return first, l.all[first : first+n]
}

// narrowNames are the things with short names: S01, tcp/443. Their list leaves room for the others.
var narrowNames = map[string]bool{"near.site": true, "service": true}

func widthsOf(some []ranked, w int) []int {
	const short = 20
	free, long := w-(len(some)-1)*len(gap), 0
	for _, r := range some {
		if narrowNames[r.field] {
			free -= short
		} else {
			long++
		}
	}
	shared := split(free+(long-1)*len(gap), long)
	out := make([]int, len(some))
	for i, r := range some {
		if out[i] = short; !narrowNames[r.field] {
			out[i], shared = shared[0], shared[1:]
		}
	}
	return out
}

func (l *lists) press(m *Model, key string) (tea.Cmd, bool) {
	step := map[string]int{"tab": 1, "right": 1, "shift+tab": -1, "left": -1}[key]
	if step != 0 {
		l.at = (l.at + step + len(l.all)) % len(l.all)
		return nil, true
	}
	r := &l.all[l.at]
	a, _ := got[apitypes.Answer](m, r.name)
	if a == nil || len(a.Rows) == 0 {
		return nil, false
	}
	ids := idsOf(a.Rows, idOfRow)
	switch key {
	case "enter":
		return m.change(m.selection.with(r.chosen(a.Rows[r.table.at(ids)].Key[0])).choices), true
	case "o":
		return m.openRow(r.field, a.Rows[r.table.at(ids)].Key[0]), true
	}
	return nil, r.move(key, ids)
}

func idOfRow(r apitypes.Row) string { return r.Key[0].Id }
