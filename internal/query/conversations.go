package query

import (
	"cmp"
	"context"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// talkKey names a conversation: two ends in a fixed order, and the protocol. "First" and "second" below are these ends.
type talkKey struct {
	first, second         netip.Addr
	firstPort, secondPort uint16
	protocol              uint8
}

// joined is one conversation as the database gives it: the numbers are in the order of talkNumbers. An export holds
// very many of these.
type joined struct {
	key     talkKey
	numbers [22]int64
}

func (j *joined) n(name string) int64 { return j.numbers[slices.Index(talkNumbers[:], name)] }

func (j *joined) nearFirst() bool { return j.n("near_first") == 1 }

// talkNumbers are the numbers of a conversation. b, p and n are the bytes, packets and records from the first end (1) and
// from the second (2). started says which end began: 1, 2, or 3 for unknown.
var talkNumbers = [22]string{"near_first", "started", "b1", "b2", "p1", "p2", "n1", "n2", "begun", "ended", "cat",
	"range1", "range2", "site1", "site2", "scope1", "scope2", "class1", "class2", "as1", "as2", "one_ways"}

// Conversations joins both directions of each conversation. The bytes are those inside the period. In and out are seen
// from the near end in every view.
func (q *Querier) Conversations(ctx context.Context, v model.Viewer, in model.ConversationQuery) (*model.ConversationPage, error) {
	begin := time.Now()
	limit := int(cmp.Or(in.Limit, 50))
	if limit < 1 || limit > 500 {
		return nil, apitypes.Invalid("The limit is not possible.", "Use 1 to 500.")
	}
	qu, p, m, err := q.talking(ctx, v, in)
	if err != nil {
		return nil, err
	}
	page := &model.ConversationPage{Items: []apitypes.Conversation{}}
	err = q.gated(ctx, v, 0, func(ctx context.Context) error {
		k, err := q.open(ctx, &listing{qu: qu, p: p})
		if err != nil {
			return err
		}
		skip := 0
		if m != nil {
			skip = m.skip
		}
		rows, err := q.joinedRows(ctx, qu, p, in, limit+1, skip)
		if err != nil {
			return err
		}
		if len(rows) > 0 {
			page.OneWay = rows[0].n("one_ways")
		}
		more, last := len(rows) > limit, skip+limit > maxSkip
		if more {
			rows = rows[:limit]
			if !last {
				page.Next = mark{from: p.from, to: p.to, skip: skip + limit}.String()
			}
		}
		page.Items = q.talksOf(ctx, qu, rows)
		page.Info = q.info(qu.ix, p, k)
		if more && last {
			page.Info.Coverage.Notes = append(slices.Clone(page.Info.Coverage.Notes), "The list ends here, after "+itoa(skip+limit)+" conversations, and there are more. Select less, or export them.")
		}
		page.AddRouter, err = q.seenBy(ctx, qu, p, rows, page.Items)
		return err
	})
	if err != nil {
		return nil, err
	}
	page.Info.TookMs = time.Since(begin).Milliseconds()
	return page, nil
}

// talking checks a ConversationQuery.
func (q *Querier) talking(ctx context.Context, v model.Viewer, in model.ConversationQuery) (*question, *period, *mark, error) {
	view := cmp.Or(apitypes.QueryView(in.View), apitypes.QueryViewCounted)
	if err := checkView(view, "Use counted, interface or outside."); err != nil {
		return nil, nil, nil, err
	}
	qu, err := q.question(ctx, v, model.Question{View: view, Whole: true}, in.Selection, in.Search)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := qu.prepare(); err != nil {
		return nil, nil, nil, err
	}
	// Two routers can have seen the same packets, also at one site: the hub and the inside router of a gateway.
	qu.joined = qu.chosen != nil && len(qu.chosen.routers) > 1
	p, m, err := q.stretch(in.Time, in.Cursor)
	return qu, p, m, err
}

// joinedRows runs the SELECT that joins the two directions.
func (q *Querier) joinedRows(ctx context.Context, qu *question, p *period, in model.ConversationQuery, limit, skip int) ([]joined, error) {
	if p.from >= p.to {
		return nil, nil
	}
	a := &args{}
	b := &builder{q: qu, a: a, t: flow, p: p, once: true}
	ends := []string{"range", "site", "scope", "class", "as"}
	columns := []string{firstAddr + " AS a1", secondAddr + " AS a2", b.portOf("src_port", "dst_port") + " AS q1", b.portOf("dst_port", "src_port") + " AS q2", "protocol", "c_sf AS sf", "(c_o = c_sf) AS nf",
		part("bytes") + " AS b", part("packets") + " AS p", "from_ms AS s", "to_ms AS e", "received AS r", "category", "multiIf(initiator = 1, if(c_sf, 1, 2), initiator = 2, if(c_sf, 2, 1), 3) AS st"}
	groups := []string{"argMax(st, r) AS started", "toInt64(if(min(nf) = max(nf), min(nf), started != 2)) AS near_first", "sumIf(b, sf) AS b1", "sumIf(b, NOT sf) AS b2", "sumIf(p, sf) AS p1", "sumIf(p, NOT sf) AS p2",
		"countIf(sf) AS n1", "countIf(NOT sf) AS n2", "min(s) AS begun", "max(e) AS ended", "argMax(category, b) AS cat"}
	for _, f := range ends {
		columns = append(columns, "if(c_sf, src_"+f+", dst_"+f+") AS "+f+"_1", "if(c_sf, dst_"+f+", src_"+f+") AS "+f+"_2")
		groups = append(groups, "argMax("+f+"_1, r) AS "+f+"1", "argMax("+f+"_2, r) AS "+f+"2")
	}
	with, where := b.whole()
	inner := b.frame(with, strings.Join(columns, ", "), where)
	tests := qu.sizeTests(map[string]string{"bytes": "b1 + b2", "packets": "p1 + p2", "seconds": "intDiv(ended - begun, 1000)"})
	size := "b1 + b2"
	if d := directionOf(string(in.Direction)); d != 0 {
		// The direction chooses the conversations that have one, and ranks by it. Both amounts still show.
		first := "near_first = " + itoa(d-1) // out of the near end, when the first end is near
		size = "if(" + first + ", b1, b2)"
		tests = append(tests, "if("+first+", n1, n2) > 0")
	}
	having := ""
	if len(tests) > 0 {
		having = " HAVING " + strings.Join(tests, " AND ")
	}
	order := map[apitypes.ConversationQueryOrder]string{apitypes.ConversationQueryOrderLongest: "ended - begun", apitypes.ConversationQueryOrderNewest: "ended"}[in.Order]
	oneWay := ""
	if in.OneWay {
		oneWay = " WHERE n1 = 0 OR n2 = 0"
	}
	var list []string
	for _, n := range talkNumbers {
		list = append(list, "toInt64("+n+") AS "+n)
	}
	sql := "SELECT a1, a2, q1, q2, protocol, " + strings.Join(list, ", ") + " FROM (SELECT *, countIf(n1 = 0 OR n2 = 0) OVER () AS one_ways FROM (SELECT a1, a2, q1, q2, protocol, " + strings.Join(groups, ", ") +
		" FROM (" + inner + ") GROUP BY a1, a2, q1, q2, protocol" + having + "))" + oneWay + " ORDER BY " + cmp.Or(order, size) + " DESC, a1, a2, q1, q2, protocol LIMIT " + itoa(limit) + " OFFSET " + itoa(skip)
	return q.readTalks(ctx, sql, a)
}

func (q *Querier) readTalks(ctx context.Context, sql string, a *args) ([]joined, error) {
	addrs := make([]proto.ColIPv6, 2)
	ports := make([]proto.ColUInt16, 2)
	var protocol proto.ColUInt8
	nums := make([]proto.ColInt64, len(talkNumbers))
	result := proto.Results{{Name: "a1", Data: &addrs[0]}, {Name: "a2", Data: &addrs[1]}, {Name: "q1", Data: &ports[0]}, {Name: "q2", Data: &ports[1]}, {Name: "protocol", Data: &protocol}}
	for i, n := range talkNumbers {
		result = append(result, proto.ResultColumn{Name: n, Data: &nums[i]})
	}
	var out []joined
	err := q.ask(ctx, sql, a, result, func(n int) error {
		for r := range n {
			j := joined{key: talkKey{first: netip.AddrFrom16(addrs[0].Row(r)), second: netip.AddrFrom16(addrs[1].Row(r)), firstPort: ports[0].Row(r), secondPort: ports[1].Row(r), protocol: protocol.Row(r)}}
			for i := range nums {
				j.numbers[i] = nums[i].Row(r)
			}
			out = append(out, j)
		}
		return nil
	})
	return out, err
}

// The addresses of the two ends in SQL.
const firstAddr, secondAddr = "if(c_sf, src_addr, dst_addr)", "if(c_sf, dst_addr, src_addr)"

// portOf gives the port of an end: one when the source is the first end, else the other. A protocol without ports has 0: ICMP has its type
// and code there, and an answer has others than the question.
func (b *builder) portOf(one, other string) string {
	return "if(protocol IN " + b.a.ids(portProtocols()) + ", if(c_sf, " + one + ", " + other + "), toUInt16(0))"
}

// whole gives the names and the condition of a SELECT over the whole period. c_sf: the source is the first end.
func (b *builder) whole() (with []string, where string) { return b.wholeOf(secondsOf(b.p.span())) }

func (p *period) span() span { return span{p.from, p.to} }

// wholeOf is whole for the records that begin in a stretch of time.
func (b *builder) wholeOf(at seconds) (with []string, where string) {
	side, chosen := b.side()
	begun, lasting := "intDiv(greatest(from_ms, c_lo), 1000)", b.lasting(b.p.span())
	if at.inner {
		begun, lasting = "toInt64(toUnixTimestamp(time))", ""
	}
	with = []string{b.a.number(b.p.from) + " AS c_lo", b.a.number(b.p.to) + " AS c_hi", begun + " AS c_t", "((src_addr, src_port) <= (dst_addr, dst_port)) AS c_sf"}
	where = and(b.beginning(at), lasting, b.marks(), chosen)
	if b.q.joined {
		where = and(where, b.best())
	}
	return append(with, side...), where
}

// amount is the part of an amount that is in the period.
func (at seconds) amount(column string) string {
	if at.inner {
		return column
	}
	return part(column)
}

// talksOf turns the rows into conversations of the API.
func (q *Querier) talksOf(ctx context.Context, qu *question, rows []joined) []apitypes.Conversation {
	var addrs []netip.Addr
	var as []uint32
	for i := range rows {
		addrs = append(addrs, rows[i].key.first.Unmap(), rows[i].key.second.Unmap())
		as = append(as, uint32(rows[i].n("as1")), uint32(rows[i].n("as2")))
	}
	hosts, numbers := q.lookup(ctx, addrs, as)
	out := make([]apitypes.Conversation, len(rows))
	for i := range rows {
		j := &rows[i]
		side := func(first bool) apitypes.FlowEnd {
			n, a, port := "2", j.key.second, j.key.secondPort
			if first {
				n, a, port = "1", j.key.first, j.key.firstPort
			}
			f := model.Facts{Range: uint32(j.n("range" + n)), Site: uint32(j.n("site" + n)), Scope: model.Scope(j.n("scope" + n)), Class: model.Class(j.n("class" + n)), AS: uint32(j.n("as" + n))}
			return qu.end(a.Unmap(), port, f, hosts, numbers)
		}
		c := apitypes.Conversation{Near: side(j.nearFirst()), Far: side(!j.nearFirst()), Protocol: int64(j.key.protocol), ProtocolName: protocolName(j.key.protocol), Category: qu.ix.ref("category", uint32(j.n("cat"))),
			Start: time.UnixMilli(j.n("begun")).UTC(), End: time.UnixMilli(j.n("ended")).UTC(), Initiator: apitypes.ConversationInitiatorUnknown, SeenBy: []apitypes.SeenBy{}}
		from, to := "1", "2"
		if !j.nearFirst() {
			from, to = to, from
		}
		c.BytesOut, c.PacketsOut = j.seen(from)
		c.BytesIn, c.PacketsIn = j.seen(to)
		switch s := j.n("started"); {
		case s == 3:
		case (s == 1) == j.nearFirst():
			c.Initiator = apitypes.ConversationInitiatorNear
		default:
			c.Initiator = apitypes.ConversationInitiatorFar
		}
		out[i] = c
	}
	return out
}

// seen gives the amounts of one direction. nil: no record of it, which is not 0.
func (j *joined) seen(from string) (bytes, packets *int64) {
	if j.n("n"+from) == 0 {
		return nil, nil
	}
	b, p := j.n("b"+from), j.n("p"+from)
	return &b, &p
}
