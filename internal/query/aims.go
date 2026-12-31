package query

import (
	"cmp"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/servers"
)

// aim is a place that Internet clients may have come to: the entries of a server, or one of its addresses. The last two parts hold for single
// addresses. A range is asked for the whole period, wherever the question looks.
type aim struct {
	n        uint32 // its number in the answer
	pieces   []servers.Piece
	mark     model.Mark // where a flow was seen. 0: anywhere that the question looks
	from, to int64      // ms: what counts of a flow is its part in this time
}

// aimed gives the SELECTs for the flows between some aims and the Internet, in both directions: the number n of the aim, and the columns in more,
// where client is the other end. A flow that fits two pieces of one address is there twice. began: only those that the client began, and that is no
// partner: one behind a VPN to the firewall is outside too, and the Internet did not come through it.
//
// The database looks up all single addresses at once, by a JOIN. With a condition for each one it would test every flow against every address, and
// 900 of them are a longer statement than it takes. Ranges have such a condition: there are few of them, and they can have thousands of exceptions.
func aimed(a *args, x span, list []aim, marks string, began bool, more string) (parts []string) {
	var hosts []netip.Addr
	var rows []string
	var wide []aim
	columns, fits := aimColumns, aimFits
	for _, at := range list {
		var ranges []servers.Piece
		for _, p := range at.pieces {
			if !p.Range.IsSingleIP() {
				ranges = append(ranges, p)
				continue
			}
			hosts = append(hosts, p.Range.Addr())
			rows = append(rows, at.rows(&p)...)
			if len(p.Not) > 0 || p.From != 0 || p.To != 0 { // most have none of these, and a column less is time won
				columns, fits = aimColumns+aimMore, aimFits+aimLess
			}
		}
		if at.pieces = ranges; len(ranges) > 0 {
			wide = append(wide, at)
		}
	}
	b := &builder{a: a, t: flow}
	for _, way := range []struct{ ours, theirs, began string }{{"dst", "src", "initiator = 1"}, {"src", "dst", "initiator = 2"}} { // what the client sent, and what it got
		if way.began += " AND bitAnd(" + way.theirs + "_class, " + itoa(model.ClassExtranet) + ") = 0"; !began {
			way.began = ""
		}
		all := func(where string) string { return and(b.during(x), where, marks, way.theirs+"_scope = 5", way.began) }
		gives := " AS n, " + way.theirs + "_addr AS client, " + more
		if len(rows) > 0 {
			// The records stand in a SELECT of their own, so that the memory sees that nothing after the period is read.
			records := "SELECT " + way.ours + "_addr, " + way.ours + "_port, " + way.theirs + "_addr, mark, protocol, bytes, from_ms, to_ms FROM flow WHERE " + all(in(way.ours+"_addr", a.addresses(hosts)))
			parts = append(parts, "WITH s_from AS c_lo, s_to AS c_hi SELECT s_n"+gives+" FROM ("+records+") AS f INNER JOIN (SELECT "+columns+" FROM (SELECT arrayJoin("+a.array(aimRow, rows)+") AS s)) AS s ON "+
				way.ours+"_addr = s_addr WHERE "+strings.ReplaceAll(fits, "c_port", way.ours+"_port"))
		}
		if len(wide) > 0 {
			c := &builder{a: a, t: flow}
			which, any := "multiIf(", []string{}
			for _, at := range wide {
				here := c.atServer(at.pieces, way.ours)
				which, any = which+here+", toUInt32("+itoa(at.n)+"), ", append(any, here)
			}
			parts = append(parts, "WITH "+strings.Join(append(c.names(), a.number(x.from)+" AS c_lo", a.number(x.to)+" AS c_hi"), ", ")+" SELECT "+which+"toUInt32(0))"+gives+" FROM flow WHERE "+all(or(any...)))
		}
	}
	return parts
}

// The table of single addresses that the records are joined to: one row for each range of ports.
const (
	aimRow     = "Tuple(UInt32, IPv6, UInt8, UInt8, UInt16, UInt16, Int64, Int64, Int64, Int64, Array(Tuple(UInt8, UInt16, UInt16, Int64, Int64)))"
	aimColumns = "s.1 AS s_n, s.2 AS s_addr, s.3 AS s_mark, s.4 AS s_protocol, s.5 AS s_first, s.6 AS s_last, s.7 AS s_from, s.8 AS s_to"
	aimFits    = "(s_mark = 0 OR mark = s_mark) AND (s_protocol = 0 OR protocol = s_protocol) AND c_port >= s_first AND c_port <= s_last AND s_from < s_to AND from_ms < s_to AND (to_ms > s_from OR from_ms >= s_from)"
	aimMore    = ", s.9 AS s_since, s.10 AS s_until, s.11 AS s_not" // when an entry holds, and what wins over it
	aimLess    = " AND from_ms >= s_since AND from_ms < s_until AND NOT arrayExists(x -> (x.1 = 0 OR x.1 = protocol) AND c_port >= x.2 AND c_port <= x.3 AND from_ms >= x.4 AND from_ms < x.5, s_not)"
)

// rows writes an entry of one address for that table. What wins over it is at the same address, because nothing smaller lies in one.
func (x *aim) rows(p *servers.Piece) (out []string) {
	until := func(e *servers.Entry) int64 { return cmp.Or(e.To, math.MaxInt64) }
	var except []string
	for i := range p.Not {
		e := &p.Not[i]
		for _, r := range portsApart(e.Ports) {
			except = append(except, fmt.Sprintf("(%d,%d,%d,%d,%d)", e.Protocol, r.From, r.To, e.From, until(e)))
		}
	}
	for _, r := range portsApart(p.Ports) {
		out = append(out, fmt.Sprintf("(%d,%s,%d,%d,%d,%d,%d,%d,%d,%d,[%s])", x.n, quote(mapped(p.Range.Addr())), x.mark, p.Protocol, r.From, r.To, x.from, x.to, p.From, until(&p.Entry), strings.Join(except, ",")))
	}
	return out
}

// portsApart gives the same ports in ranges that do not overlap, so that a flow fits one of them. No port at all means each one.
func portsApart(list []servers.PortRange) (out []servers.PortRange) {
	for _, r := range slices.SortedFunc(slices.Values(list), func(a, b servers.PortRange) int { return cmp.Compare(a.From, b.From) }) {
		if n := len(out); n > 0 && r.From <= out[n-1].To {
			out[n-1].To = max(out[n-1].To, r.To)
			continue
		}
		out = append(out, r)
	}
	if out == nil {
		out = []servers.PortRange{{To: math.MaxUint16}}
	}
	return out
}
