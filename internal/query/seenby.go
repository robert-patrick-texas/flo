package query

import (
	"cmp"
	"context"
	"net/netip"
	"slices"
	"strings"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Limits of contract/openapi/query.yaml: the routers of one conversation, and those that would add a direction.
const (
	maxSeenBy = 50
	maxAdd    = 10
)

// seenBy adds to each conversation the routers that recorded it, whatever their mark. It gives the routers that would
// add a direction that the question did not see.
func (q *Querier) seenBy(ctx context.Context, qu *question, p *period, rows []joined, items []apitypes.Conversation) ([]apitypes.Ref, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	place, keys, addrs := map[talkKey]int{}, []string{}, []netip.Addr{}
	for i := range rows {
		k := rows[i].key
		place[k] = i
		addrs = append(addrs, k.first, k.second)
		keys = append(keys, "("+quote(mapped(k.first))+","+itoa(k.firstPort)+","+quote(mapped(k.second))+","+itoa(k.secondPort)+","+itoa(k.protocol)+")")
	}
	a := &args{}
	sql := qu.seenSQL(a, p, keys, addrs)
	ips := make([]proto.ColIPv6, 2)
	ports := make([]proto.ColUInt16, 2)
	u8 := make([]proto.ColUInt8, 3)
	u32 := make([]proto.ColUInt32, 3)
	u64 := make([]proto.ColUInt64, 3)
	var at proto.ColInt64
	result := proto.Results{{Name: "a1", Data: &ips[0]}, {Name: "q1", Data: &ports[0]}, {Name: "a2", Data: &ips[1]}, {Name: "q2", Data: &ports[1]}, {Name: "protocol", Data: &u8[0]}, {Name: "sf", Data: &u8[1]},
		{Name: "router", Data: &u32[0]}, {Name: "mark", Data: &u8[2]}, {Name: "in_if", Data: &u32[1]}, {Name: "out_if", Data: &u32[2]}, {Name: "bytes_all", Data: &u64[0]}, {Name: "packets_all", Data: &u64[1]}, {Name: "n", Data: &u64[2]}, {Name: "at", Data: &at}}
	err := q.ask(ctx, sql, a, result, func(n int) error {
		for r := range n {
			k := talkKey{netip.AddrFrom16(ips[0].Row(r)), netip.AddrFrom16(ips[1].Row(r)), ports[0].Row(r), ports[1].Row(r), u8[0].Row(r)}
			i, ok := place[k]
			if !ok {
				continue
			}
			router := u32[0].Row(r)
			s := apitypes.SeenBy{Router: qu.ix.ref("router", router), Site: qu.ix.ref("site", qu.ix.siteOfRouter(router)), Direction: apitypes.SeenByDirectionIn, Mark: apitypes.SeenByMark(model.Mark(u8[2].Row(r)).String()),
				InInterface: qu.ix.port(router, u32[1].Row(r), at.Row(r)), OutInterface: qu.ix.port(router, u32[2].Row(r), at.Row(r)), Bytes: int64(u64[0].Row(r)), Packets: int64(u64[1].Row(r)), Records: int64(u64[2].Row(r))}
			if (u8[1].Row(r) == 1) == rows[i].nearFirst() {
				s.Direction = apitypes.SeenByDirectionOut
			}
			items[i].SeenBy = append(items[i].SeenBy, s)
		}
		return nil
	})
	var add []apitypes.Ref
	for i := range items {
		inOrder(&items[i])
		for _, s := range items[i].SeenBy {
			missing := s.Direction == apitypes.SeenByDirectionIn && items[i].BytesIn == nil || s.Direction == apitypes.SeenByDirectionOut && items[i].BytesOut == nil
			if missing && len(add) < maxAdd && !slices.Contains(add, s.Router) {
				add = append(add, s.Router)
			}
		}
	}
	return add, err
}

// seenSQL reads the records of some conversations, whatever their mark. keys are the conversations, and addrs their ends.
func (q *question) seenSQL(a *args, p *period, keys []string, addrs []netip.Addr) string {
	all := &question{ix: q.ix, view: apitypes.QueryViewCounted, every: true, zone: q.zone}
	b := &builder{q: all, a: a, t: flow, p: p}
	q1, q2 := b.portOf("src_port", "dst_port"), b.portOf("dst_port", "src_port")
	key := "(" + firstAddr + ", " + q1 + ", " + secondAddr + ", " + q2 + ", protocol)"
	list := a.addresses(addrs)
	var parts []string
	for _, at := range b.stretches(p.span(), shape{}) {
		with, where := b.wholeOf(at)
		parts = append(parts, b.frame(with, firstAddr+" AS a1, "+q1+" AS q1, "+secondAddr+" AS a2, "+q2+" AS q2, protocol, c_sf AS sf, router, mark, in_if, out_if, "+
			at.amount("bytes")+" AS b, "+at.amount("packets")+" AS p, toInt64("+sent+") AS sent", and(where, in("src_addr", list), in("dst_addr", list), in(key, a.array("Tuple(IPv6, UInt16, IPv6, UInt16, UInt8)", keys)))))
	}
	return "SELECT a1, q1, a2, q2, protocol, toUInt8(sf) AS sf, router, toUInt8(mark) AS mark, in_if, out_if, sum(b) AS bytes_all, sum(p) AS packets_all, count() AS n, max(sent) AS at FROM (" + strings.Join(parts, " UNION ALL ") +
		") GROUP BY a1, q1, a2, q2, protocol, sf, router, mark, in_if, out_if ORDER BY bytes_all DESC, router, in_if, out_if LIMIT " + itoa(maxSeenBy) + " BY a1, q1, a2, q2, protocol"
}

// inOrder sorts the routers as the traffic passed them, as far as the marks and the sites tell: where it was counted,
// then those between, then the one at the site where it ended. What goes out comes before what comes in.
func inOrder(c *apitypes.Conversation) {
	step := func(s apitypes.SeenBy) int {
		end := c.Far.Site
		if s.Direction == apitypes.SeenByDirectionIn {
			end = c.Near.Site
		}
		switch {
		case s.Mark == apitypes.SeenByMarkCounted:
			return 0
		case s.Site.Id == end.Id:
			return 2
		}
		return 1
	}
	slices.SortStableFunc(c.SeenBy, func(a, b apitypes.SeenBy) int {
		return cmp.Or(-cmp.Compare(a.Direction, b.Direction), cmp.Compare(step(a), step(b)))
	})
}
