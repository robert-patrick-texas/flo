package fake

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Flows gives up to 300 made-up records, in pages.
func (q Querier) Flows(ctx context.Context, v model.Viewer, in model.FlowQuery) (*model.FlowPage, error) {
	info, err := q.listing(ctx, v, apitypes.QueryView(in.View), in.Selection, in.Search, in.Time)
	if err != nil {
		return nil, err
	}
	from, to, next := page(in.Cursor, int(in.Limit), 100, 300)
	p := &model.FlowPage{Info: info, Next: next}
	for i := from; i < to; i++ {
		p.Items = append(p.Items, q.flow(i, info.To.Add(-time.Duration(i+1)*time.Second)))
	}
	return p, nil
}

// listing holds the question of a list against the rules, and gives the info of its answer.
func (q Querier) listing(ctx context.Context, v model.Viewer, view apitypes.QueryView, terms []model.Term, search string, t model.TimeRange) (model.Info, error) {
	if err := q.check(ctx, v, model.Question{View: view, Terms: terms, Whole: true}, search); err != nil {
		return model.Info{}, err
	}
	info, err := q.info(t, q.Clock.Now())
	info.Resolution = apitypes.InfoResolutionRecords
	return info, err
}

// page reads a cursor that is only a number.
func page(cursor string, limit, usual, all int) (from, to int, next string) {
	_, _ = fmt.Sscan(cursor, &from) // no cursor: the first page
	if limit == 0 {
		limit = usual
	}
	to = min(from+limit, all)
	if to < all {
		next = fmt.Sprint(to)
	}
	return from, to, next
}

func (q Querier) category(i int) apitypes.Ref {
	c := q.S.Categories[i%len(q.S.Categories)]
	return ref("category", int64(c.ID), c.Name)
}

func (q Querier) router(site int) (router, wan, hosts apitypes.Ref) {
	n := site % len(q.S.Routers)
	return ref("router", int64(q.S.Routers[n].ID), q.S.Routers[n].Name), ref("interface", int64(501+2*n), "Te0/0/0"), ref("interface", int64(502+2*n), "Te0/0/1")
}

func (q Querier) flow(i int, end time.Time) apitypes.FlowRecord {
	src, dst := q.host(i), outsideHost(i)
	src.Port = int64(49152 + i)
	router, wan, hosts := q.router(i)
	return apitypes.FlowRecord{Start: end.Add(-40 * time.Second), End: end, Exported: end.Add(time.Second), Received: end.Add(1020 * time.Millisecond), Stored: end.Add(4 * time.Second),
		Router: router, Src: src, Dst: dst, Protocol: 6, ProtocolName: "TCP", TcpFlags: "SAF", NextHop: "198.18.255.1",
		Bytes: int64(900_000 / (i + 1)), Packets: int64(900/(i+1) + 1), InInterface: hosts, OutInterface: wan, InRole: "hosts",
		Mark: apitypes.FlowRecordMarkCounted, WhyMark: "It arrived on an interface that faces hosts.", Category: q.category(i), WhyCategory: "Port 443 in the category Web browsing",
		Initiator: apitypes.FlowRecordInitiatorSource, SettingsVersion: int64(q.S.Version)}
}

// Conversations gives up to 120 made-up conversations. Every ninth shows one direction only.
func (q Querier) Conversations(ctx context.Context, v model.Viewer, in model.ConversationQuery) (*model.ConversationPage, error) {
	info, err := q.listing(ctx, v, apitypes.QueryView(in.View), in.Selection, in.Search, in.Time)
	if err != nil {
		return nil, err
	}
	from, to, next := page(in.Cursor, int(in.Limit), 50, 120)
	p := &model.ConversationPage{Info: info, Next: next, OneWay: 13}
	for i := from; i < to; i++ {
		p.Items = append(p.Items, q.conversation(i, info.To))
	}
	return p, nil
}

func (q Querier) conversation(i int, end time.Time) apitypes.Conversation {
	near, far := q.host(i), outsideHost(i)
	near.Port = int64(49152 + i)
	bytesIn, bytesOut, packetsIn, packetsOut := int64(90_000_000/(i+1)), int64(4_000_000/(i+1)), int64(90_000/(i+1)+1), int64(40_000/(i+1)+1)
	c := apitypes.Conversation{Near: near, Far: far, Protocol: 6, ProtocolName: "TCP", Category: q.category(i), Initiator: apitypes.ConversationInitiatorNear,
		Start: end.Add(-6 * time.Minute), End: end.Add(-time.Minute), BytesOut: &bytesOut, PacketsOut: &packetsOut}
	router, wan, hosts := q.router(i)
	center, centerWAN, inside := q.router(fieldSites)
	site, dc := near.Site, ref("site", firstCenter, "DC1")
	c.SeenBy = []apitypes.SeenBy{
		{Router: router, Site: site, Direction: apitypes.SeenByDirectionOut, Mark: apitypes.SeenByMarkCounted, InInterface: hosts, OutInterface: wan, Bytes: bytesOut, Packets: packetsOut, Records: 5},
		{Router: center, Site: dc, Direction: apitypes.SeenByDirectionOut, Mark: apitypes.SeenByMarkKept, InInterface: centerWAN, OutInterface: inside, Bytes: bytesOut, Packets: packetsOut, Records: 5}}
	if i%9 != 8 {
		c.BytesIn, c.PacketsIn = &bytesIn, &packetsIn
		c.SeenBy = append(c.SeenBy, apitypes.SeenBy{Router: center, Site: dc, Direction: apitypes.SeenByDirectionIn, Mark: apitypes.SeenByMarkCounted, InInterface: inside, OutInterface: centerWAN, Bytes: bytesIn, Packets: packetsIn, Records: 6})
	}
	return c
}

// Parse knows "field:value", site codes and the slugs of servers. Any other word is a mistake.
func (q Querier) Parse(_ context.Context, _ model.Viewer, text string) (*model.Parsed, error) {
	p := new(model.Parsed)
	place := func(i int) int64 { return int64(utf8.RuneCountInString(text[:i])) } // in characters, as flo-api
	at := 0
	for _, w := range strings.Fields(text) {
		start := at + strings.Index(text[at:], w)
		at = start + len(w)
		field, value, found := strings.Cut(w, ":")
		if !found {
			field, value = "site", w
		}
		name, id := value, value
		if _, f, _ := model.FindField(field); f.Name == "server" {
			id = ""
			for _, s := range Servers() {
				if s.Slug == strings.ToLower(value) {
					id, name = fmt.Sprint(s.Id), s.Name
				}
			}
		}
		if field == "site" {
			id = ""
			for _, s := range q.S.Sites {
				if strings.EqualFold(s.Code, value) {
					id, name = fmt.Sprint(s.ID), s.Code+" "+s.Name
				}
			}
		}
		if _, _, known := model.FindField(field); !known || id == "" {
			p.Mistakes = append(p.Mistakes, apitypes.SearchMistake{Start: place(start), End: place(at), Message: fmt.Sprintf("flo does not know %q.", w)})
			continue
		}
		p.Terms = append(p.Terms, model.Term{Field: field, Values: []string{id}})
		p.Chips = append(p.Chips, apitypes.Chip{Field: field, Label: name})
	}
	return p, nil
}

// Suggest gives the sites whose code begins with the last word, and the servers whose name does.
func (q Querier) Suggest(_ context.Context, _ model.Viewer, text string) (*model.Suggestions, error) {
	s := new(model.Suggestions)
	at := strings.LastIndex(text, " ") + 1
	last := strings.ToLower(text[at:])
	for _, x := range q.S.Sites {
		if last != "" && strings.HasPrefix(strings.ToLower(x.Code), last) && len(s.Items) < 20 {
			r := ref("site", int64(x.ID), x.Code)
			r.Detail = x.Name
			s.Items = append(s.Items, apitypes.Suggestion{Ref: r, Text: "site:" + x.Code, Start: int64(utf8.RuneCountInString(text[:at]))})
		}
	}
	for _, x := range Servers() {
		if last != "" && strings.HasPrefix(x.Slug, last) && len(s.Items) < 20 {
			s.Items = append(s.Items, apitypes.Suggestion{Ref: ref("server", x.Id, x.Name), Text: "server:" + x.Slug, Start: int64(utf8.RuneCountInString(text[:at]))})
		}
	}
	return s, nil
}

// ExplainAddress says the same of every address but its site.
func (q Querier) ExplainAddress(_ context.Context, _ model.Viewer, a netip.Addr) (*model.AddressExplained, error) {
	out := &model.AddressExplained{Notes: []string{}, Address: a.String(), Site: ref("site", int64(model.SiteUnknown), "Not known"), Range: ref("range", int64(model.RangeUnassigned), "Private, in no range"),
		Scope: "private", Class: "internal", Server: serverOf(a)}
	for _, r := range q.S.Ranges {
		if r.Prefix.Contains(a) {
			site := q.S.Sites[r.Site-firstSite]
			out.Site, out.Range = ref("site", int64(site.ID), site.Code), ref("range", int64(r.Number), r.Prefix.String())
			out.Ranges = []string{r.Prefix.String()}
			out.Facts = []apitypes.Fact{{Field: "site", Value: site.Code, Prefix: r.Prefix.String(), Source: "CSV", Won: true, Why: "The smallest range with a site"}}
		}
	}
	return out, nil
}

// ExplainInterface explains any interface of the network.
func (q Querier) ExplainInterface(_ context.Context, _ model.Viewer, id int64, at time.Time) (*model.InterfaceExplained, error) {
	for _, i := range q.S.Interfaces {
		if int64(i.ID) == id {
			r := q.S.Routers[i.Router-q.S.Routers[0].ID]
			return &model.InterfaceExplained{Interface: ref("interface", id, i.Name), Router: ref("router", int64(r.ID), r.Name), At: at, Index: int64(i.Indexes[0].Index),
				Role: i.Role.String(), Counts: "Every record that arrives here is counted.", Source: "router", CountedShare: new(1.0)}, nil
		}
	}
	return nil, apitypes.Problem{Code: "not_found", Status: 404, Title: "There is no such interface.", Next: "Look in the list of interfaces."}
}
