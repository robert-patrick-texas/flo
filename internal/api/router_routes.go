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
		for id, m := range seen {
			if gap := x.First.Sub(unix(m.Last)); !m.Reporting && m.Last > 0 && gap.Abs() < senderSwap {
				x.Gone = s.Questions.Ref("router", id)
			}
		}
	}
	return nil
}

// senderSwap is how near the end of one router and the start of a sender are when they are perhaps the same.
const senderSwap = 15 * time.Minute

// routerReport gives what flod learned from the router: its templates, its timeouts, and what is missing.
func (s *Server) routerReport(c *call) (any, error) {
	r, err := s.Settings.Routers.Get(c.ctx(), c.actor(), c.id())
	if err != nil {
		return nil, err
	}
	a := &query.Args{}
	states, err := rowsOf[struct{ State string }](c.ctx(), s, c.who.Viewer, "SELECT argMax(state, time) AS State FROM router_state WHERE router = "+a.Number(r.Id)+" GROUP BY domain ORDER BY domain", a)
	if err != nil {
		return nil, err
	}
	a = &query.Args{}
	rates, err := rowsOf[struct {
		Domain           int64
		Packets, Records float64
	}](c.ctx(), s, c.who.Viewer, "SELECT domain AS Domain, sum(packets) / 300 AS Packets, sum(records) / 300 AS Records FROM router_1m FINAL WHERE router = "+a.Number(r.Id)+" AND time >= "+a.Moment(s.Now().Truncate(time.Minute).Add(-5*time.Minute))+" GROUP BY domain", a)
	if err != nil {
		return nil, err
	}
	out := &apitypes.RouterReport{Router: apitypes.Ref{Kind: "router", Id: strconv.FormatInt(r.Id, 10), Name: r.Name}, Domains: []apitypes.RouterDomain{}}
	for _, row := range states {
		var st model.RouterState
		if err := json.Unmarshal([]byte(row.State), &st); err != nil {
			return nil, fmt.Errorf("the state of the router %d is damaged: %w", r.Id, err)
		}
		d := apitypes.RouterDomain{Domain: int64(st.Domain), Format: apitypes.RouterDomainFormat(st.Format), First: st.First.UTC(), Last: st.Last.UTC(), Sampling: int64(st.Sampling), Egress: st.Egress,
			ActiveSeconds: seconds(float64(st.ActiveMs) / 1000), IdleSeconds: seconds(float64(st.IdleMs) / 1000), TemplateSeconds: seconds(float64(st.TemplateS)),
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

// seconds is nil for 0: the router has not shown it yet.
func seconds(n float64) *float64 {
	if n == 0 {
		return nil
	}
	return &n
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
	place, err := c.place()
	if err != nil {
		return nil, err
	}
	skip := int64(place)
	rows, err := rowsOf[struct {
		Router, Domain uint32
		At, Total      int64
		Kind, Detail   string
	}](c.ctx(), s, c.who.Viewer, "SELECT router AS Router, domain AS Domain, toUnixTimestamp(time) AS At, kind AS Kind, detail AS Detail, count() OVER () AS Total FROM router_event FINAL WHERE "+where+
		" ORDER BY time DESC, router, domain, kind LIMIT "+a.Number(int64(limit))+" OFFSET "+a.Number(skip), a)
	if err != nil {
		return nil, err
	}
	out := &listOf[apitypes.RouterEvent]{Items: []apitypes.RouterEvent{}, Total: skip}
	for _, r := range rows {
		out.Total = r.Total
		out.Items = append(out.Items, apitypes.RouterEvent{Router: s.Questions.Ref("router", r.Router), At: unix(r.At), Kind: apitypes.RouterEventKind(r.Kind), Detail: strings.TrimSpace(r.Detail)})
	}
	if n := skip + int64(len(rows)); n < out.Total {
		out.Next = strconv.FormatInt(n, 10)
	}
	return out, nil
}

// roleNumber gives the number that a role has in the flow database.
func roleNumber(word string) uint8 {
	var r model.Role
	_ = r.UnmarshalText([]byte(word)) // the contract has checked it
	return uint8(r)
}

// otherwise says how many stored records of some interfaces a rebuild would count in another way.
func (s *Server) otherwise(c *call, e *apitypes.Effect, interfaces []int64, role string, from, to time.Time) {
	a, parts := &query.Args{}, []string{}
	for _, x := range s.Settings.Current().Interfaces {
		if !slices.Contains(interfaces, int64(x.ID)) {
			continue
		}
		for _, p := range x.Indexes {
			part := "router = " + a.Number(int64(x.Router)) + " AND in_if = " + a.Number(int64(p.Index)) + " AND time >= " + a.Moment(p.From)
			if p.To != nil {
				part += " AND time < " + a.Moment(*p.To)
			}
			parts = append(parts, "("+part+")")
		}
	}
	if len(parts) == 0 {
		return
	}
	rows, err := rowsOf[struct{ N int64 }](c.ctx(), s, c.who.Viewer, "SELECT count() AS N FROM flow WHERE time >= "+a.Moment(from)+" AND time < "+a.Moment(to)+" AND in_role != "+a.Number(int64(roleNumber(role)))+" AND ("+strings.Join(parts, " OR ")+")", a)
	if err != nil || len(rows) != 1 {
		s.figures.failed(err)
		e.Warnings = append(e.Warnings, "How many stored records change is not known now.")
		return
	}
	e.RecordsChanged = rows[0].N
}
