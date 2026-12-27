package query

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	mostPorts = 500
	rareHosts = 5 // a port that more hosts use is not rare
)

// RarePorts lists the ports that somebody answers on and that few hosts use. What nobody answers is a scan: see FanOut.
func (q *Querier) RarePorts(ctx context.Context, v model.Viewer, in apitypes.Focus) (*apitypes.RarePorts, error) {
	out := &apitypes.RarePorts{Items: []apitypes.RarePort{}}
	var err error
	out.Info, err = q.look(ctx, v, in, sighting{dir: directionOf(string(in.Direction))}, func(ctx context.Context, s *sight) error {
		a := &args{}
		rows, err := rowsBy[struct {
			Protocol       uint8
			Port           uint16
			Hosts, S       int64
			Bytes          float64
			Client, Server netip.Addr
			one
			two
		}](ctx, q, s.portsSQL(a), a)
		if err != nil {
			return err
		}
		if len(rows) > mostPorts {
			rows = rows[:mostPorts]
			s.note("There are more than " + itoa(mostPorts) + " rare ports, and these are the rarest. Choose a shorter period, or select less.")
		}
		var ends []place
		for _, r := range rows {
			ends = append(ends, r.one.at(r.Client, 0), r.two.at(r.Server, r.Port))
		}
		named := s.named(ctx, ends)
		for i, r := range rows {
			out.Items = append(out.Items, apitypes.RarePort{Protocol: int64(r.Protocol), ProtocolName: protocolName(r.Protocol), Port: int64(r.Port), Hosts: r.Hosts, Bytes: r.Bytes,
				First: time.UnixMilli(r.S).UTC(), Client: named[2*i], Server: named[2*i+1]})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// portsSQL adds up what each client and server exchanged by a port, and then what the port has in all. An answer counts as one also where
// the selection leaves it out: another router counts it, and its ends are the other way round. The hosts are those of the whole network:
// else each port of one host would be rare. The rest of a row is about the selection.
func (s *sight) portsSQL(a *args) string {
	b := s.builder(a, s.qu, s.p.from, s.p.to)
	client := func(src, dst string) string { return "if(" + began + ", " + src + ", " + dst + ")" }
	server := func(src, dst string) string { return client(dst, src) }
	columns := append([]string{"protocol AS pr", server("src_port", "dst_port") + " AS sp", client("src_addr", "dst_addr") + " AS cl", server("src_addr", "dst_addr") + " AS se", began + " AS asks", refusal + " AS no",
		"greatest(from_ms, c_lo) AS s", part("bytes") + " AS b"}, slices.Concat(b.facts("1", client), b.facts("2", server))...)
	where := and(b.during(span{s.p.from, s.p.to}), b.marks(), "initiator IN (1, 2)", in("protocol", a.ids(portProtocols())))
	pairs := slices.Concat([]string{"pr", "sp", "cl", "se", "max(asks) AS uses", "max(asks AND sel) AS asked", "max(NOT asks AND NOT no) AS answered", "minIf(s, sel) AS first", "sumIf(b, sel) AS total", "countIf(sel) AS n"}, choose("1", "b"), choose("2", "b"))
	ports := []string{"toUInt8(pr) AS protocol", "toUInt16(sp) AS port", "toInt64(uniqExactIf(cl, uses)) AS hosts", "toInt64(minIf(first, n > 0)) AS s", "toFloat64(sum(total)) AS bytes", "argMaxIf(cl, total, n > 0) AS client", "argMaxIf(se, total, n > 0) AS server"}
	for _, n := range []string{"1", "2"} {
		for _, f := range endFacts {
			ports = append(ports, "argMaxIf("+f+n+", total, n > 0) AS "+f+n)
		}
	}
	return "SELECT " + strings.Join(ports, ", ") + " FROM (SELECT " + strings.Join(pairs, ", ") + " FROM (" + b.marked(b.span(), columns, where) + ") GROUP BY pr, sp, cl, se) GROUP BY pr, sp" +
		" HAVING hosts <= " + itoa(rareHosts) + " AND max(asked) = 1 AND maxIf(answered, n > 0) = 1 ORDER BY hosts, bytes DESC, protocol, port LIMIT " + itoa(mostPorts+1)
}
