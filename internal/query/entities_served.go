package query

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Serving asks who used which server. The client is the end that started a conversation, and the server is the other one,
// whichever of the two is near. A Query cannot tell: of two sites, each one is near for what it sends, so the clients of one
// server would stand on both sides.
type Serving struct {
	Focus          model.Focus
	Server, Client netip.Addr // only this one. The zero address: any
	// The same for an enterprise server, by its number, with all of its addresses. What two of them exchange is not its use. 0: any.
	ServerOf, ClientOf uint32
	ClientSite         uint32     // only clients at this site, and servers at other sites of the enterprise. 0: any
	By                 []ServedBy // what a row is about. None: one row for all
	Limit              int
}

// ServedBy is one column of the answer to Serving.
type ServedBy string

const (
	ByServer     ServedBy = "server"
	ByService    ServedBy = "service"
	ByApp        ServedBy = "app"
	ByClientSite ServedBy = "client_site"
)

// Served is one row. What the rows are not about is empty.
type Served struct {
	Server     apitypes.FlowEnd // its port is that of the service
	Protocol   int64
	Category   apitypes.Ref
	ClientSite apitypes.Ref
	Clients    int64 // different enterprise hosts
	Outside    int64 // different clients outside
	Sites      int64 // where the enterprise hosts are, as far as it is known
	Bytes      float64
	Flows      int64
	Last       time.Time
}

// ServedPage has the largest rows. More says that there are others. Traffic of which nobody knows who started it is in none.
type ServedPage struct {
	Rows []Served
	More bool
	Info model.Info
}

// ServiceName writes a service as the search box takes it, such as tcp/443. A protocol without ports has only its name.
func ServiceName(protocol, port int64) string {
	return serviceName(uint32(uint8(protocol))<<16 | uint32(uint16(port)))
}

// Serving answers from the records: no summary has both hosts.
func (q *Querier) Serving(ctx context.Context, v model.Viewer, in Serving) (*ServedPage, error) {
	begin := time.Now()
	view := model.ViewFor(apitypes.QueryViewCounted, in.Focus.Selection)
	qu, err := q.question(ctx, v, model.Question{View: view}, in.Focus.Selection, in.Focus.Search)
	if err != nil {
		return nil, err
	}
	if qu.ix.servers == nil && in.ServerOf+in.ClientOf != 0 {
		r, err := q.roster(ctx)
		if err != nil {
			return nil, err
		}
		qu.ix = qu.ix.with(r)
	}
	qu.dir = directionOf(string(in.Focus.Direction))
	if err := qu.prepare(); err != nil {
		return nil, err
	}
	qu.joined = qu.chosen != nil && len(qu.chosen.routers) > 1 // as for conversations
	p, err := q.settledPeriod(in.Focus.Time)
	if err != nil {
		return nil, err
	}
	out := &ServedPage{Rows: []Served{}}
	err = q.gated(ctx, v, 0, func(ctx context.Context) error {
		k, err := q.open(ctx, &listing{qu: qu, p: p})
		if err != nil {
			return err
		}
		out.Info = q.info(qu.ix, p, k)
		if p.from >= p.to {
			return nil
		}
		out.Rows, err = q.served(ctx, qu, p, in)
		if len(out.Rows) > in.Limit {
			out.Rows, out.More = out.Rows[:in.Limit], true
		}
		return err
	})
	out.Info.TookMs = time.Since(begin).Milliseconds()
	return out, err
}

// settledPeriod is the period of an amount: it ends with the newest full minute.
func (q *Querier) settledPeriod(t model.TimeRange) (*period, error) {
	full := model.Settled(q.o.Clock.Now())
	from, to, err := model.Resolve(t, full, q.o.Zone())
	if to.After(full) {
		to = full
	}
	return &period{from: from.UnixMilli(), to: max(from.UnixMilli(), to.UnixMilli())}, err
}

// served runs the SELECT, with one row more than the limit. With many servers, it finds the largest ones first and counts the
// clients of those alone: the clients of every server would not fit into the memory of a question. Those of one site do, nearly always.
func (q *Querier) served(ctx context.Context, qu *question, p *period, in Serving) ([]Served, error) {
	twice := slices.Contains(in.By, ByServer)
	if twice && (in.ClientSite != 0 || in.ClientOf != 0 || in.Client.IsValid()) {
		list, err := q.servedBy(ctx, qu, p, in, false)
		if e, ok := errors.AsType[*ch.Exception](err); !ok || !e.IsCode(proto.ErrMemoryLimitExceeded) {
			return list, err
		}
	}
	return q.servedBy(ctx, qu, p, in, twice)
}

func (q *Querier) servedBy(ctx context.Context, qu *question, p *period, in Serving, twice bool) ([]Served, error) {
	a := &args{}
	b := &builder{q: qu, a: a, t: flow, p: p, once: true}
	server := func(fact string) string { return "if(initiator = 1, dst_" + fact + ", src_" + fact + ")" }
	client := func(fact string) string { return "if(initiator = 1, src_" + fact + ", dst_" + fact + ")" }
	where := and("initiator IN (1, 2)", server("site")+" != "+itoa(model.SiteNone)) // a multicast group serves nobody
	if in.Server.IsValid() {
		where = and(where, server("addr")+" = "+a.address(in.Server))
	}
	if in.Client.IsValid() {
		where = and(where, client("addr")+" = "+a.address(in.Client))
	}
	if id := in.ServerOf + in.ClientOf; id != 0 { // one of the two
		pieces, _ := qu.ix.servers.piecesOf([]uint32{id})
		src, dst := b.atServer(pieces, "src"), b.atServer(pieces, "dst")
		began, answered := "("+src+" AND NOT "+dst+")", "("+dst+" AND NOT "+src+")"
		if in.ServerOf != 0 {
			began, answered = answered, began
		}
		where = and(where, "if(initiator = 1, "+began+", "+answered+")")
	}
	if in.ClientSite != 0 {
		here := a.number(int64(in.ClientSite))
		where = and(where, client("site")+" = "+here, server("site")+" != "+here, server("site")+" >= "+itoa(model.FirstNumber))
	}
	key := func(by ServedBy, sql, none string) string {
		if slices.Contains(in.By, by) {
			return sql
		}
		return none
	}
	columns := key(ByServer, server("addr"), "toIPv6('::')") + " AS k_server, " + key(ByService, b.fact("service"), "toUInt32(0)") + " AS k_service, toUInt32(" + key(ByApp, "category", "0") + ") AS k_app, toUInt32(" + key(ByClientSite, client("site"), "0") + ") AS k_site, " +
		client("addr") + " AS c, " + client("site") + " AS cs, received AS r"
	facts := ""
	for _, f := range servedFacts {
		columns += ", toUInt32(" + server(f) + ") AS x_" + f
		facts += ", argMax(x_" + f + ", r) AS s_" + f
	}
	const keys = "k_server, k_service, k_app, k_site"
	var parts []string
	for _, at := range b.stretches(p.span(), shape{}) {
		with, all := b.wholeOf(at)
		begins, ends := "from_ms >= c_lo AND from_ms < c_hi", "least(to_ms, c_hi)"
		if at.inner {
			begins, ends = "1", "to_ms"
		}
		parts = append(parts, b.frame(with, columns+", "+at.amount("bytes")+" AS b, toUInt64("+begins+") AS f, "+ends+" AS e", and(all, where)))
	}
	rows := "(" + strings.Join(parts, " UNION ALL ") + ")"
	order := " ORDER BY sum(b) DESC, " + keys + " LIMIT " + itoa(in.Limit+1)
	largest := ""
	if twice {
		largest = " WHERE (" + keys + ") IN (SELECT " + keys + " FROM " + rows + " GROUP BY " + keys + order + ")"
	}
	return q.readServed(ctx, qu, a, "SELECT "+keys+", max(e) AS last, uniqExactIf(c, cs != 1) AS clients, uniqExactIf(c, cs = 1) AS outside, uniqExactIf(cs, cs >= "+itoa(model.FirstNumber)+") AS sites, sum(b) AS bytes_all, sum(f) AS flows_all"+facts+
		" FROM "+rows+largest+" GROUP BY "+keys+order)
}

var servedFacts = [5]string{"range", "site", "scope", "class", "as"}

func (q *Querier) readServed(ctx context.Context, qu *question, a *args, sql string) ([]Served, error) {
	var server proto.ColIPv6
	var last proto.ColInt64
	var keys [3]proto.ColUInt32
	var sums [5]proto.ColUInt64
	var facts [len(servedFacts)]proto.ColUInt32
	result := proto.Results{{Name: "k_server", Data: &server}, {Name: "k_service", Data: &keys[0]}, {Name: "k_app", Data: &keys[1]}, {Name: "k_site", Data: &keys[2]}, {Name: "last", Data: &last}}
	for i, n := range []string{"clients", "outside", "sites", "bytes_all", "flows_all"} {
		result = append(result, proto.ResultColumn{Name: n, Data: &sums[i]})
	}
	for i, n := range servedFacts {
		result = append(result, proto.ResultColumn{Name: "s_" + n, Data: &facts[i]})
	}
	type found struct {
		Served
		at    netip.Addr
		facts model.Facts
	}
	var all []found
	err := q.ask(ctx, sql, a, result, func(n int) error {
		for i := range n {
			x := found{at: netip.AddrFrom16(server.Row(i)).Unmap(), facts: model.Facts{Range: facts[0].Row(i), Site: facts[1].Row(i), Scope: model.Scope(facts[2].Row(i)), Class: model.Class(facts[3].Row(i)), AS: facts[4].Row(i)}}
			service, app, site := keys[0].Row(i), keys[1].Row(i), keys[2].Row(i)
			x.Protocol, x.Server.Port = int64(service>>16), int64(service&0xffff)
			if app != 0 {
				x.Category = qu.ix.ref("category", app)
			}
			if site != 0 {
				x.ClientSite = qu.ix.ref("site", site)
			}
			x.Clients, x.Outside, x.Sites, x.Bytes, x.Flows = int64(sums[0].Row(i)), int64(sums[1].Row(i)), int64(sums[2].Row(i)), float64(sums[3].Row(i)), int64(sums[4].Row(i))
			x.Last = time.UnixMilli(last.Row(i)).UTC()
			all = append(all, x)
		}
		return nil
	})
	var addrs []netip.Addr
	var as []uint32
	for _, x := range all {
		if !x.at.IsUnspecified() {
			addrs, as = append(addrs, x.at), append(as, x.facts.AS)
		}
	}
	hosts, numbers := q.lookup(ctx, addrs, as)
	out := make([]Served, len(all))
	for i, x := range all {
		out[i] = x.Served
		if !x.at.IsUnspecified() {
			out[i].Server = qu.end(x.at, uint16(x.Server.Port), x.facts, hosts, numbers)
		}
	}
	return out, err
}
