package tui

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// paged is a list that the API gives in pages.
type paged struct {
	table
	cursors []string // of each page after the first
}

func (p *paged) cursor() string {
	if len(p.cursors) == 0 {
		return ""
	}
	return p.cursors[len(p.cursors)-1]
}

// turn takes the keys n and b. next is the cursor that the API gave, or "" on the last page.
func (p *paged) turn(m *Model, key, next string) (tea.Cmd, bool) {
	switch {
	case key == "n" && next != "":
		p.cursors = append(p.cursors[:len(p.cursors):len(p.cursors)], next)
	case key == "b" && len(p.cursors) > 0:
		p.cursors = p.cursors[:len(p.cursors)-1]
	default:
		return nil, key == "n" || key == "b"
	}
	p.table.cursor = 0
	return m.begin(), true
}

func (p *paged) first(m *Model) (tea.Cmd, bool) {
	p.cursors, p.table.cursor = nil, 0
	return m.begin(), true
}

// often is how much newer the data must be before a list is asked again. A later page never moves under the reader.
func (p *paged) often(s selection, newest time.Duration) time.Duration {
	if len(p.cursors) > 0 || s.every() == 0 {
		return 0
	}
	return newest
}

// conversations shows who talks to whom, with both directions in one row.
type conversations struct {
	paged
	order  apitypes.ConversationQueryOrder
	oneWay bool
}

func (c conversations) clone() screen { c.paged = paged{}; return &c }

var conversationOrders = []apitypes.ConversationQueryOrder{apitypes.ConversationQueryOrderLargest, apitypes.ConversationQueryOrderLongest, apitypes.ConversationQueryOrderNewest}

func (c *conversations) asks(s selection) []question {
	q := s.query(apitypes.Query{})
	return []question{post("rows", "/conversations", apitypes.ConversationQuery{View: apitypes.ConversationQueryView(q.View), Selection: q.Selection, Time: q.Time,
		Direction: apitypes.ConversationQueryDirection(q.Direction), Order: cmp.Or(c.order, conversationOrders[0]), OneWay: c.oneWay, Cursor: c.cursor(), Limit: 100},
		new(apitypes.ConversationPage), c.often(s, s.every()))}
}

func (c *conversations) press(m *Model, key string) (tea.Cmd, bool) {
	switch key {
	case "s":
		c.order = after(conversationOrders, cmp.Or(c.order, conversationOrders[0]), 1)
		return c.first(m)
	case "w":
		c.oneWay = !c.oneWay
		return c.first(m)
	}
	a, _ := got[apitypes.ConversationPage](m, "rows")
	if a == nil {
		return nil, false
	}
	if cmd, ok := c.turn(m, key, a.Next); ok || len(a.Items) == 0 {
		return cmd, ok
	}
	x := a.Items[c.at(len(a.Items))]
	switch key {
	case "enter":
		pair := []choice{{apitypes.Term{Field: "near.host", Values: []string{x.Near.Address}}, hostOf(x.Near)}, {apitypes.Term{Field: "far.host", Values: []string{x.Far.Address}}, "other end " + hostOf(x.Far)}}
		s := m.selection
		s.choices = pair
		return m.show(new(flows), s), true
	case "o":
		return m.open("host", x.Near.Address, hostOf(x.Near)), true
	case "O":
		return m.open("host", x.Far.Address, hostOf(x.Far)), true
	}
	return nil, c.move(key, len(a.Items))
}

func (*conversations) keys() string { return "Enter records  o O host  s order  w one way" }

func (c *conversations) draw(m *Model, w, h int) []string {
	c.active = true
	title := "Conversations, " + string(cmp.Or(c.order, conversationOrders[0])) + " first"
	if c.oneWay {
		title += ", only one direction seen"
	}
	title += pageWords(len(c.cursors))
	a, words := got[apitypes.ConversationPage](m, "rows")
	if a == nil {
		return append([]string{strong(left(title, w)), ""}, wrap(words, w)...)
	}
	columns := []column{{title: "Near end"}, {title: "Other end", width: (w - 40) / 2}, {title: "Application", width: 14, spare: true}, {title: "In", width: 9, right: true}, {title: "Out", width: 9, right: true}}
	var rows [][]string
	for _, x := range a.Items {
		rows = append(rows, []string{endWords(x.Near), endWords(x.Far), x.Category.Name, seen(x.BytesIn), seen(x.BytesOut)})
	}
	return m.withDetail(&c.table, title, columns, rows, a.Next != "", a.Info, w, h, func(i int) []string { return m.conversation(a.Items[i], w) })
}

// withDetail draws a list, and under it all that is known of the marked row.
func (m *Model) withDetail(t *table, title string, columns []column, rows [][]string, more bool, info apitypes.Info, w, h int, detail func(i int) []string) []string {
	if len(rows) == 0 {
		return []string{strong(left(title, w)), "", nothing(info)}
	}
	foot := detail(t.at(len(rows)))
	room := h - len(foot) - 3
	if more {
		title += ", n next page"
	}
	out := append([]string{t.heading(title, len(rows), room, w)}, t.draw(columns, rows, w, room+1)...)
	out = append(out, faint(strings.Repeat("─", w)))
	return append(out, foot...)
}

func (m *Model) conversation(x apitypes.Conversation, w int) []string {
	started := map[apitypes.ConversationInitiator]string{apitypes.ConversationInitiatorNear: "started at the near end", apitypes.ConversationInitiatorFar: "started at the other end"}[x.Initiator]
	var by []string
	for _, s := range x.SeenBy {
		by = append(by, fmt.Sprintf("%s %s (%s)", s.Router.Name, s.Direction, s.Mark))
	}
	return []string{
		cut(x.ProtocolName+", "+m.exact(x.Start)+" to "+m.exact(x.End)+", "+cmp.Or(started, "not known who started it")+", "+x.Near.Site.Name+" to "+where(x.Far), w),
		cut("Near end "+x.Near.Address+"   other end "+x.Far.Address, w),
		cut("Seen by "+strings.Join(by, ", "), w),
	}
}

func hostOf(e apitypes.FlowEnd) string { return cmp.Or(e.Name, e.Address) }

func endWords(e apitypes.FlowEnd) string {
	host := hostOf(e)
	if name, _, found := strings.Cut(e.Name, "."); found {
		host = name // the domain is on the page of the host
	}
	if e.Port == 0 {
		return host
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return fmt.Sprintf("%s:%d", host, e.Port)
}

// where is the place of an end: its site, or the network outside.
func where(e apitypes.FlowEnd) string {
	return cmp.Or(e.AsName, e.Site.Name)
}

// seen writes the bytes of one direction. nil: no router saw it.
func seen(bytes *int64) string {
	if bytes == nil {
		return "not seen"
	}
	n := float64(*bytes)
	return amount(&n, apitypes.MeasureBytes)
}

// flows shows the stored records, newest first, and why each one counts or not.
type flows struct {
	paged
	order apitypes.FlowQueryOrder
}

func (f flows) clone() screen { f.paged = paged{}; return &f }

var flowOrders = []apitypes.FlowQueryOrder{apitypes.FlowQueryOrderNewest, apitypes.FlowQueryOrderLargest, apitypes.FlowQueryOrderLongest, apitypes.FlowQueryOrderOldest}

func (f *flows) asks(s selection) []question {
	q := s.query(apitypes.Query{})
	often := s.every()
	if cmp.Or(f.order, flowOrders[0]) == apitypes.FlowQueryOrderNewest {
		often = 5 * time.Second // the live view of what arrives
	}
	return []question{post("rows", "/flows", apitypes.FlowQuery{View: apitypes.FlowQueryView(q.View), Selection: q.Selection, Time: q.Time, Direction: apitypes.FlowQueryDirection(q.Direction),
		Order: cmp.Or(f.order, flowOrders[0]), Cursor: f.cursor(), Limit: 100}, new(apitypes.FlowPage), f.often(s, often))}
}

func (f *flows) press(m *Model, key string) (tea.Cmd, bool) {
	if key == "s" {
		f.order = after(flowOrders, cmp.Or(f.order, flowOrders[0]), 1)
		return f.first(m)
	}
	a, _ := got[apitypes.FlowPage](m, "rows")
	if a == nil {
		return nil, false
	}
	if cmd, ok := f.turn(m, key, a.Next); ok || len(a.Items) == 0 {
		return cmd, ok
	}
	x := a.Items[f.at(len(a.Items))]
	switch key {
	case "o":
		return m.open("host", x.Src.Address, hostOf(x.Src)), true
	case "O":
		return m.open("host", x.Dst.Address, hostOf(x.Dst)), true
	}
	return nil, f.move(key, len(a.Items))
}

func (*flows) keys() string { return "o O host  s order  n b page" }

func (f *flows) draw(m *Model, w, h int) []string {
	f.active = true
	title := "Flow records, " + string(cmp.Or(f.order, flowOrders[0])) + " first" + pageWords(len(f.cursors))
	a, words := got[apitypes.FlowPage](m, "rows")
	if a == nil {
		return append([]string{strong(left(title, w)), ""}, wrap(words, w)...)
	}
	columns := []column{{title: "End", width: 8}, {title: "From"}, {title: "To", width: (w - 41) / 2}, {title: "Application", width: 14, spare: true}, {title: "Bytes", width: 9, right: true}, {title: "Mark", width: 7}}
	var rows [][]string
	for _, x := range a.Items {
		rows = append(rows, []string{m.exact(x.End), endWords(x.Src), endWords(x.Dst), x.Category.Name, seen(&x.Bytes), string(x.Mark)})
	}
	return m.withDetail(&f.table, title, columns, rows, a.Next != "", a.Info, w, h, func(i int) []string { return m.record(a.Items[i], w) })
}

func (m *Model) record(x apitypes.FlowRecord, w int) []string {
	var tags []string
	for _, t := range x.Tags {
		tags = append(tags, t.Name)
	}
	facts := fmt.Sprintf("%s %s, %s packets, DSCP %d, lasted %s", x.ProtocolName, x.TcpFlags, count(float64(x.Packets)), x.Dscp, length(x.End.Sub(x.Start)))
	if len(tags) > 0 {
		facts += ", tags " + strings.Join(tags, ", ")
	}
	return []string{
		cut(facts, w),
		cut(fmt.Sprintf("From %s port %d to %s port %d", x.Src.Address, x.Src.Port, x.Dst.Address, x.Dst.Port), w),
		cut(fmt.Sprintf("%s, in by %s (%s), out by %s", x.Router.Name, x.InInterface.Name, cmp.Or(x.InRole, "no role"), x.OutInterface.Name), w),
		cut("Count: "+string(x.Mark)+". "+x.WhyMark, w),
		cut("Application: "+x.WhyCategory, w),
	}
}
