package api

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// guess adds to each sender that waits which router it could be: one of another tool with this address, or one that went silent
// when it began.
func (s *Server) guess(c *call, items []apitypes.Sender) error {
	if len(items) == 0 {
		return nil
	}
	rows, err := s.DB.Query(c.ctx(), "SELECT host(coalesce(snmp_address, address)), id, name FROM router WHERE deleted_at IS NULL AND state <> 'ignored' AND name IS NOT NULL AND snmp_address IS NOT NULL")
	if err != nil {
		return err
	}
	defer rows.Close()
	at := map[string]apitypes.Ref{}
	for rows.Next() {
		var address, name string
		var id int64
		if err := rows.Scan(&address, &id, &name); err != nil {
			return err
		}
		at[address] = apitypes.Ref{Kind: "router", Id: strconv.FormatInt(id, 10), Name: name}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	to := s.Now().Truncate(time.Minute)
	seen, err := s.measures(c.ctx(), c.who.Viewer, nil, to.Add(-day), to)
	if err != nil {
		return err
	}
	for i := range items {
		x := &items[i]
		x.Propose = at[x.Address]
		var gone []uint32
		for id, m := range seen {
			if gap := x.First.Sub(unix(m.Last)); !m.reports(to) && m.Last > 0 && gap.Abs() < senderSwap {
				gone = append(gone, id)
			}
		}
		if len(gone) == 1 { // of several, nobody knows which one it was
			x.Gone = s.Questions.Ref("router", gone[0])
		}
	}
	return nil
}

// senderSwap is how near the end of one router and the start of a sender are when they are perhaps the same.
const senderSwap = 15 * time.Minute

const maxNamedPorts = 100 // of a report, as in the contract

// routerReport gives what flod learned from the router: its templates, its timeouts, and what is missing.
func (s *Server) routerReport(c *call) (any, error) {
	r, err := s.Settings.Routers.Get(c.ctx(), c.actor(), c.id())
	if err != nil {
		return nil, err
	}
	a := &query.Args{}
	states, err := query.Rows[struct{ State string }](c.ctx(), s.Questions, c.who.Viewer, "SELECT argMax(state, time) AS State FROM router_state WHERE router = "+a.Number(r.Id)+" GROUP BY domain ORDER BY domain", a)
	if err != nil {
		return nil, err
	}
	a = &query.Args{}
	since := " FROM router_1m FINAL WHERE router = " + a.Number(r.Id) + " AND time >= " + a.Moment(s.Now().Truncate(time.Minute).Add(-5*time.Minute))
	rates, err := query.Rows[struct {
		Domain           int64
		Packets, Records float64
	}](c.ctx(), s.Questions, c.who.Viewer, "SELECT domain AS Domain, sum(packets) / minutes / 60 AS Packets, sum(records) / minutes / 60 AS Records FROM (SELECT *, (SELECT uniqExact(time)"+since+") AS minutes"+since+") GROUP BY domain, minutes", a)
	if err != nil {
		return nil, err
	}
	out := &apitypes.RouterReport{Router: apitypes.Ref{Kind: "router", Id: strconv.FormatInt(r.Id, 10), Name: r.Name}, Domains: []apitypes.RouterDomain{}, MeasuredLeaving: []apitypes.Ref{}}
	for _, x := range s.Settings.Current().Interfaces {
		if int64(x.Router) == r.Id && x.Leaving() && len(out.MeasuredLeaving) < maxNamedPorts {
			out.MeasuredLeaving = append(out.MeasuredLeaving, s.Questions.Ref("interface", x.ID))
		}
	}
	for _, row := range states {
		var st model.RouterState
		if err := json.Unmarshal([]byte(row.State), &st); err != nil {
			return nil, fmt.Errorf("the state of the router %d is damaged: %w", r.Id, err)
		}
		d := apitypes.RouterDomain{Domain: int64(st.Domain), Format: apitypes.RouterDomainFormat(st.Format), First: st.First.UTC(), Last: st.Last.UTC(), Sampling: int64(st.Sampling), Egress: st.Egress,
			ActiveSeconds: model.OrNil(float64(st.ActiveMs) / 1000), IdleSeconds: model.OrNil(float64(st.IdleMs) / 1000), TemplateSeconds: model.OrNil(float64(st.TemplateS)),
			Missing: orEmpty(st.Missing), Options: orEmpty(st.Options), Unknown: fieldNames(st.Unknown), Templates: []apitypes.TemplateReport{}}
		for _, t := range st.Templates {
			d.Templates = append(d.Templates, apitypes.TemplateReport{Id: int64(t.ID), Since: t.Since.UTC(), Fields: fieldNames(t.Fields)})
		}
		for _, x := range rates {
			if x.Domain == d.Domain {
				d.PacketsPerSecond, d.RecordsPerSecond = x.Packets, x.Records
			}
		}
		out.Domains = append(out.Domains, d)
	}
	return out, nil
}

func fieldNames(fields []model.FieldSeen) []string {
	out := []string{}
	for _, f := range fields {
		name := fmt.Sprintf("%d/%d", f.Vendor, f.Number)
		if f.Name != "" {
			name = f.Name
		}
		out = append(out, name)
	}
	return out
}

// routerEvents gives what happened to routers, the newest first.
func (s *Server) routerEvents(c *call) (any, error) {
	from, to := c.moment("from"), c.moment("to")
	if to.IsZero() {
		to = s.Now()
	}
	if from.IsZero() {
		from = to.Add(-7 * day)
	}
	limit := int(c.number("limit"))
	if limit < 1 {
		limit = usualPage
	}
	a := &query.Args{}
	where := "time >= " + a.Moment(from) + " AND time < " + a.Moment(to)
	if id := c.number("router"); id != 0 {
		where += " AND router = " + a.Number(id)
	}
	after, err := c.afterEvent(a)
	if err != nil {
		return nil, err
	}
	rows, err := query.Rows[struct {
		Router, Domain  uint32
		Collector       uint32
		At, Left, Total int64
		Kind, Detail    string
	}](c.ctx(), s.Questions, c.who.Viewer, "SELECT router AS Router, domain AS Domain, toUnixTimestamp(time) AS At, kind AS Kind, detail AS Detail, collector AS Collector, count() OVER () AS Left, (SELECT count() FROM router_event FINAL WHERE "+where+") AS Total FROM router_event FINAL WHERE "+where+after+
		" ORDER BY time DESC, router, domain, kind, collector LIMIT "+a.Number(int64(limit)), a)
	if err != nil {
		return nil, err
	}
	out := &listOf[apitypes.RouterEvent]{Items: []apitypes.RouterEvent{}}
	for _, r := range rows {
		out.Total = r.Total
		out.Items = append(out.Items, apitypes.RouterEvent{Router: s.Questions.Ref("router", r.Router), At: unix(r.At), Kind: apitypes.RouterEventKind(r.Kind), Detail: strings.TrimSpace(r.Detail)})
	}
	if n := len(rows); n > 0 && int64(n) < rows[0].Left {
		x := rows[n-1]
		out.Next = fmt.Sprintf("%d.%d.%d.%d.%s", x.At, x.Router, x.Domain, x.Collector, x.Kind)
	}
	return out, nil
}

// afterEvent reads a cursor of the list of events: the last event of the page before. A count would show one twice when a new
// event comes in between.
func (c *call) afterEvent(a *query.Args) (string, error) {
	text := c.text("cursor")
	if text == "" {
		return "", nil
	}
	parts, n := strings.SplitN(text, ".", 5), [4]uint32{}
	for i := range n {
		x, err := strconv.ParseUint(parts[min(i, len(parts)-1)], 10, 32)
		if err != nil || len(parts) != 5 {
			return "", apitypes.BadCursor()
		}
		n[i] = uint32(x)
	}
	at := a.Moment(unix(int64(n[0])))
	return " AND (time < " + at + " OR time = " + at + " AND (router, domain, kind, collector) > (" + a.Number(int64(n[1])) + ", " + a.Number(int64(n[2])) + ", " + a.Text(parts[4]) + ", " + a.Number(int64(n[3])) + "))", nil
}

// roleNumber gives the number that a role has in the flow database.
func roleNumber(word string) uint8 {
	var r model.Role
	_ = r.UnmarshalText([]byte(word)) // the contract has checked it
	return uint8(r)
}

// turned are the records whose mark goes by the other way of measuring than that of now: of those that the router made as traffic left, the ones
// that count or are kept, and of the others those with the mark extra. Multicast that leaves never counts.
var turned = map[bool]string{
	false: "(leaving = 1) != (mark = 4) AND NOT " + model.ImpossibleSQL,
	true:  "(leaving = 1) = (mark = 4) AND NOT " + model.ImpossibleSQL + " AND NOT (leaving = 1 AND dst_scope = 6)",
}

// otherwise says how many stored records a rebuild until a time would count in another way after a change of roles.
func (s *Server) otherwise(c *call, e *apitypes.Effect, in apitypes.RoleChange, to time.Time) {
	a, parts := &query.Args{}, []string{}
	for _, x := range s.Settings.Current().Interfaces {
		if !slices.Contains(in.Interfaces, int64(x.ID)) {
			continue
		}
		leaves := x.Leaving()
		if in.Measured != "" {
			leaves = in.Measured == model.MeasuredLeaving
		}
		for _, p := range x.Indexes {
			part := "router = " + a.Number(int64(x.Router)) + " AND in_if = " + a.Number(int64(p.Index)) + " AND time >= " + a.Moment(p.From)
			if p.To != nil {
				part += " AND time < " + a.Moment(*p.To)
			}
			parts = append(parts, "("+part+" AND (in_role != "+a.Number(int64(roleNumber(string(in.Role))))+" OR "+turned[leaves]+"))")
		}
	}
	if len(parts) == 0 {
		return
	}
	rows, err := query.Rows[struct{ N int64 }](c.ctx(), s.Questions, c.who.Viewer, "SELECT count() AS N FROM flow WHERE time >= "+a.Moment(in.RebuildFrom)+" AND time < "+a.Moment(to)+" AND ("+strings.Join(parts, " OR ")+")", a)
	if err != nil || len(rows) != 1 {
		s.figures.failed(err)
		e.Warnings = append(e.Warnings, "How many stored records change is not known now.")
		return
	}
	e.RecordsChanged = &rows[0].N
}
