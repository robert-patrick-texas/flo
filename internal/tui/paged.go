package tui

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
)

// paged is a list that the API gives in pages.
type paged struct {
	table
	cursors []string // of each page after the first
	of      any      // the question that they belong to
}

// page gives the cursor for a question. It holds the period and the place in the order of its own question, so another
// question begins at the first page.
func (p *paged) page(question any) string {
	if !reflect.DeepEqual(p.of, question) {
		*p = paged{of: question}
	}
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
	p.table = table{}
	return m.begin(), true
}

// held says that the list stands still. A later page never moves under the reader, and neither does a row that a person has
// marked: on a busy network all 100 rows are other ones after 5 seconds.
func (p *paged) held() bool { return len(p.cursors) > 0 || p.mark != "" }

// words says which page it is, and how to let a list go on that stands still.
func (p *paged) words(s selection) string {
	switch {
	case len(p.cursors) > 0:
		return fmt.Sprintf(", page %d", len(p.cursors)+1)
	case p.held() && s.every() > 0:
		return ", held. Home: go on"
	}
	return ""
}

// conversations shows who talks to whom, with both directions in one row.
type conversations struct {
	paged
	order  apitypes.ConversationQueryOrder
	oneWay bool
}

func (c conversations) clone() screen { return &c }

var conversationOrders = []apitypes.ConversationQueryOrder{apitypes.ConversationQueryOrderLargest, apitypes.ConversationQueryOrderLongest, apitypes.ConversationQueryOrderNewest}

func (c *conversations) asks(s selection) []question {
	q := s.query(apitypes.Query{})
	in := apitypes.ConversationQuery{View: apitypes.ConversationQueryView(q.View), Selection: q.Selection, Time: q.Time,
		Direction: apitypes.ConversationQueryDirection(q.Direction), Order: cmp.Or(c.order, conversationOrders[0]), OneWay: c.oneWay, Limit: 100}
	in.Cursor = c.page(in)
	often := s.every()
	if c.held() {
		often = 0
	}
	return []question{post("rows", "/conversations", in, new(apitypes.ConversationPage), often)}
}

func (c *conversations) press(m *Model, key string) (tea.Cmd, bool) {
	switch key {
	case "s":
		c.order = after(conversationOrders, cmp.Or(c.order, conversationOrders[0]), 1)
		return m.begin(), true
	case "w":
		c.oneWay = !c.oneWay
		return m.begin(), true
	}
	a, _ := got[apitypes.ConversationPage](m, "rows")
	if a == nil {
		return nil, false
	}
	if cmd, ok := c.turn(m, key, a.Next); ok || len(a.Items) == 0 {
		return cmd, ok
	}
	ids := idsOf(a.Items, idOfConversation)
	x := a.Items[c.at(ids)]
	switch key {
	case "enter":
		// What was chosen stays: it says which routers' records the row is made of, and which end is near. But a size or a
		// duration would now test each record, and not the conversation.
		s := m.selection
		s.choices = slices.DeleteFunc(slices.Clone(s.choices), func(c choice) bool { return slices.Contains([]string{"bytes", "packets", "seconds"}, c.term.Field) })
		return m.show(new(flows), s.with(termsOf(x)...)), true
	case "o":
		return m.open("host", x.Near.Address, hostOf(x.Near)), true
	case "O":
		return m.open("host", x.Far.Address, hostOf(x.Far)), true
	}
	return nil, c.move(key, ids)
}

func idOfConversation(x apitypes.Conversation) string {
	return fmt.Sprint(x.Near.Address, x.Near.Port, x.Far.Address, x.Far.Port, x.Protocol)
}

// termsOf select one conversation: its two ends, and its protocol. ICMP has no ports.
func termsOf(x apitypes.Conversation) []choice {
	one := func(field, value, label string) choice {
		return choice{apitypes.Term{Field: field, Values: []string{value}}, label}
	}
	out := []choice{one("near.host", x.Near.Address, hostOf(x.Near)), one("far.host", x.Far.Address, "other end "+hostOf(x.Far)), one("protocol", fmt.Sprint(x.Protocol), x.ProtocolName)}
	if x.Near.Port != 0 {
		out = append(out, one("near.port", fmt.Sprint(x.Near.Port), fmt.Sprintf("port %d", x.Near.Port)))
	}
	if x.Far.Port != 0 {
		out = append(out, one("far.port", fmt.Sprint(x.Far.Port), fmt.Sprintf("port %d there", x.Far.Port)))
	}
	return out
}

func (*conversations) keys() string { return "Enter records  o O host  s order  w one way" }

func (c *conversations) draw(m *Model, w, h int) []string {
	c.active = true
	title := "Conversations, " + string(cmp.Or(c.order, conversationOrders[0])) + " first"
	if c.oneWay {
		title += ", only one direction seen"
	}
	title += c.words(m.current())
	a, words := got[apitypes.ConversationPage](m, "rows")
	if a == nil {
		return append([]string{strong(left(title, w)), ""}, wrap(words, w)...)
	}
	columns := []column{{title: "Near end"}, {title: "Other end", width: (w - 40) / 2}, {title: "Application", width: 14, spare: true}, {title: "In", width: 9, right: true}, {title: "Out", width: 9, right: true}}
	var rows [][]string
	for _, x := range a.Items {
		rows = append(rows, []string{endWords(x.Near), endWords(x.Far), x.Category.Name, seen(x.BytesIn), seen(x.BytesOut)})
	}
	return m.withDetail(&c.table, title, columns, rows, idsOf(a.Items, idOfConversation), a.Next != "", a.Info, w, h, func(i int) []string { return m.conversation(a.Items[i], w) })
}

// withDetail draws a list, and under it all that is known of the marked row, in half of the room at most.
func (m *Model) withDetail(t *table, title string, columns []column, rows [][]string, ids []string, more bool, info apitypes.Info, w, h int, detail func(i int) []string) []string {
	if len(rows) == 0 {
		return []string{strong(left(title, w)), "", nothing(info)}
	}
	foot := detail(t.at(ids))
	foot = foot[:min(len(foot), h/2)]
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
	return wrap(x.ProtocolName+", "+m.period(x.Start, x.End)+", lasted "+length(x.End.Sub(x.Start))+", "+cmp.Or(started, "not known who started it")+
		"\nNear end "+x.Near.Address+" in "+where(x.Near)+", other end "+x.Far.Address+" in "+where(x.Far)+
		"\nSeen by "+strings.Join(by, ", "), w)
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
	return cmp.Or(e.AsName, e.Site.Name, "a place that is not known")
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

func (f flows) clone() screen { return &f }

var flowOrders = []apitypes.FlowQueryOrder{apitypes.FlowQueryOrderNewest, apitypes.FlowQueryOrderLargest, apitypes.FlowQueryOrderLongest, apitypes.FlowQueryOrderOldest}

func (f *flows) asks(s selection) []question {
	q := s.query(apitypes.Query{})
	in := apitypes.FlowQuery{View: apitypes.FlowQueryView(q.View), Selection: q.Selection, Time: q.Time, Direction: apitypes.FlowQueryDirection(q.Direction),
		Order: cmp.Or(f.order, flowOrders[0]), Limit: 100}
	in.Cursor = f.page(in)
	often := s.every()
	switch {
	case f.held():
		often = 0
	case often > 0 && in.Order == apitypes.FlowQueryOrderNewest && s.length() <= time.Hour:
		often = 5 * time.Second // the live view of what arrives. Over a longer period it would read too much
	}
	return []question{post("rows", "/flows", in, new(apitypes.FlowPage), often)}
}

func (f *flows) press(m *Model, key string) (tea.Cmd, bool) {
	if key == "s" {
		f.order = after(flowOrders, cmp.Or(f.order, flowOrders[0]), 1)
		return m.begin(), true
	}
	a, _ := got[apitypes.FlowPage](m, "rows")
	if a == nil {
		return nil, false
	}
	if cmd, ok := f.turn(m, key, a.Next); ok || len(a.Items) == 0 {
		return cmd, ok
	}
	ids := idsOf(a.Items, idOfRecord)
	x := a.Items[f.at(ids)]
	switch key {
	case "o":
		return m.open("host", x.Src.Address, hostOf(x.Src)), true
	case "O":
		return m.open("host", x.Dst.Address, hostOf(x.Dst)), true
	}
	return nil, f.move(key, ids)
}

// idOfRecord tells records apart. They have no ID of their own.
func idOfRecord(x apitypes.FlowRecord) string {
	return fmt.Sprint(x.Router.Id, x.Start, x.End, x.Src.Address, x.Src.Port, x.Dst.Address, x.Dst.Port, x.Protocol, x.Bytes)
}

func (*flows) keys() string { return "o O host  s order  n b page" }

func (f *flows) draw(m *Model, w, h int) []string {
	f.active = true
	title := "Flow records, " + string(cmp.Or(f.order, flowOrders[0])) + " first" + f.words(m.current())
	a, words := got[apitypes.FlowPage](m, "rows")
	if a == nil {
		return append([]string{strong(left(title, w)), ""}, wrap(words, w)...)
	}
	end, app, when := column{title: "End", width: 8}, column{title: "Application", width: 14, spare: true}, m.seconds
	if m.overADay() {
		end.width, app.width, when = 13, 11, m.clockOrDay
	}
	free := w - 7 - end.width - 9 - 7 // for the two ends, and for the application when both still have room
	if free-app.width-1 >= 2*leastOpen {
		free -= app.width + 1
	}
	columns := []column{end, {title: "From"}, {title: "To", width: free / 2}, app, {title: "Bytes", width: 9, right: true}, {title: "Mark", width: 7}}
	var rows [][]string
	for _, x := range a.Items {
		rows = append(rows, []string{when(x.End), endWords(x.Src), endWords(x.Dst), x.Category.Name, seen(&x.Bytes), string(x.Mark)})
	}
	return m.withDetail(&f.table, title, columns, rows, idsOf(a.Items, idOfRecord), a.Next != "", a.Info, w, h, func(i int) []string { return m.record(a.Items[i], w) })
}

func (m *Model) record(x apitypes.FlowRecord, w int) []string {
	var tags []string
	for _, t := range x.Tags {
		tags = append(tags, t.Name)
	}
	facts := fmt.Sprintf("Ended %s, %s, lasted %s. %s %s, %s packets, DSCP %d", m.day(x.End), m.seconds(x.End), length(x.End.Sub(x.Start)), x.ProtocolName, x.TcpFlags, format.Count(float64(x.Packets)), x.Dscp)
	if len(tags) > 0 {
		facts += ", tags " + strings.Join(tags, ", ")
	}
	return wrap(strings.Join([]string{
		facts,
		fmt.Sprintf("From %s port %d to %s port %d", x.Src.Address, x.Src.Port, x.Dst.Address, x.Dst.Port),
		fmt.Sprintf("%s, in by %s (%s), out by %s", x.Router.Name, x.InInterface.Name, cmp.Or(x.InRole, "no role"), x.OutInterface.Name),
		"Count: " + string(x.Mark) + ". " + x.WhyMark,
		"Application: " + x.WhyCategory,
	}, "\n"), w)
}
