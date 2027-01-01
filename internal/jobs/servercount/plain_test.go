package servercount

import (
	"bytes"
	"context"
	"maps"
	"math/big"
	"net/netip"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/servers"
	"github.com/robert-patrick-texas/flo/internal/spread"
	"github.com/robert-patrick-texas/flo/internal/tunnels"
)

// rows are those of each table, by their keys of package spread. The pairs have no packets.
type rows map[string]map[any]model.Amount

func (r rows) add(table string, key any, part model.Amount) {
	sum := r[table][key]
	sum.Add(part)
	r[table][key] = sum
}

// and gives the rows of both.
func (r rows) and(more rows) rows {
	for table := range r {
		maps.Copy(r[table], more[table])
	}
	return r
}

func timeOf(key any) time.Time {
	at := uint32(0)
	switch k := key.(type) {
	case spread.Server:
		at = k.Time
	case spread.Pair:
		at = k.Time
	case spread.Tunnel:
		at = k.Time
	}
	return time.Unix(int64(at), 0).UTC()
}

// plain counts the flows a second time: by running totals in whole numbers of any size, and with nothing of the package spread but the form of the keys.
func (w *world) plain(by *servers.Table, day func(time.Time) bool) rows {
	out := rows{"server_5m": {}, "server_1h": {}, "host_pair_1h": {}, "tunnel_5m": {}, "tunnel_1h": {}}
	for _, batches := range w.flows {
		for _, flows := range batches {
			for i := range flows {
				switch f := &flows[i]; f.Mark {
				case model.Counted:
					byServer(out, by, f)
					byPair(out, f)
				case model.Outside:
					byTunnel(out, w.tunnels, f)
				}
			}
		}
	}
	for _, t := range out {
		maps.DeleteFunc(t, func(k any, _ model.Amount) bool { return day != nil && !day(timeOf(k)) })
	}
	return out
}

// steps gives the part of a flow in each step that it touches.
func steps(f *model.Flow, step int64, add func(at uint32, part model.Amount)) {
	from, to := f.Span()
	upTo := func(total uint64, at int64) uint64 {
		switch {
		case at >= to:
			return total
		case at <= from:
			return 0
		}
		x := new(big.Int).Mul(new(big.Int).SetUint64(total), big.NewInt(max(0, at-from)))
		return x.Div(x, big.NewInt(to-from)).Uint64()
	}
	for at := from / step * step; at == from/step*step || at < to; at += step {
		part := model.Amount{Bytes: upTo(f.Bytes, at+step) - upTo(f.Bytes, at), Packets: upTo(f.Packets, at+step) - upTo(f.Packets, at)}
		if from == to {
			part = model.Amount{Bytes: f.Bytes, Packets: f.Packets}
		}
		if at <= from {
			part.Flows = 1
		}
		add(uint32(at/1000), part)
	}
}

const fiveMinutes, anHour = 300_000, 3_600_000

func byServer(out rows, by *servers.Table, f *model.Flow) {
	from, _ := f.Span()
	src, dst := by.Find(f.Src, f.Protocol, f.SrcPort, from), by.Find(f.Dst, f.Protocol, f.DstPort, from)
	for table, step := range map[string]int64{"server_5m": fiveMinutes, "server_1h": anHour} {
		steps(f, step, func(at uint32, part model.Amount) {
			for _, k := range []spread.Server{
				{Server: src, Direction: 2, Site: f.SrcFacts.Site, FarServer: dst, FarSite: f.DstFacts.Site},
				{Server: dst, Direction: 1, Site: f.DstFacts.Site, FarServer: src, FarSite: f.SrcFacts.Site},
			} {
				if k.Server != 0 {
					k.Time, k.Category, k.Initiator = at, f.Category, f.Initiator
					out.add(table, k, part)
				}
			}
		})
	}
}

func byPair(out rows, f *model.Flow) {
	end := func(a netip.Addr, facts model.Facts) spread.PairEnd {
		return spread.PairEnd{Host: a.As16(), Site: facts.Site, Range: facts.Range, AS: facts.AS, Scope: facts.Scope, Class: facts.Class}
	}
	src, dst := end(f.Src, f.SrcFacts), end(f.Dst, f.DstFacts)
	sent := spread.Pair{Client: src, Server: dst, Category: f.Category, Known: true, Direction: 2}
	got := spread.Pair{Client: dst, Server: src, Category: f.Category, Known: true, Direction: 1}
	k := sent
	switch f.Initiator {
	case 2:
		k = got
	case 3:
		if bytes.Compare(dst.Host[:], src.Host[:]) < 0 {
			k = got
		}
		k.Known = false
	}
	steps(f, anHour, func(at uint32, part model.Amount) {
		k.Time = at
		out.add("host_pair_1h", k, model.Amount{Bytes: part.Bytes, Flows: 1})
	})
}

func byTunnel(out rows, by *tunnels.Table, f *model.Flow) {
	tunnel, in, wrap := by.Find(f.Src, f.Dst, f.Protocol, f.SrcPort, f.DstPort)
	if tunnel == 0 {
		return
	}
	k := spread.Tunnel{Tunnel: tunnel, Direction: 2, Wrap: uint8(wrap), IPVersion: 6}
	if in {
		k.Direction = 1
	}
	if f.Src.Is4() {
		k.IPVersion = 4
	}
	for table, step := range map[string]int64{"tunnel_5m": fiveMinutes, "tunnel_1h": anHour} {
		steps(f, step, func(at uint32, part model.Amount) {
			k.Time = at
			out.add(table, k, part)
		})
	}
}

// gateways has three tunnels: people on a VPN at two addresses, a partner at one of them, and one over IPv6.
func gateways(t testing.TB, more ...tunnels.Tunnel) *tunnels.Table {
	t.Helper()
	at, in := netip.MustParseAddr, netip.MustParsePrefix
	table, err := tunnels.New(append([]tunnels.Tunnel{
		{Number: 501, Outside: []netip.Addr{at("198.51.100.1"), at("198.51.100.2")}, Anybody: true},
		{Number: 502, Outside: []netip.Addr{at("198.51.100.1")}, Other: []netip.Prefix{in("203.0.113.0/28")}},
		{Number: 503, Outside: []netip.Addr{at("2001:db8:5::1")}, Anybody: true},
	}, more...))
	must(t, err)
	return table
}

// encrypted makes a flow outside the firewall: with each way of wrapping, to each gateway, and some that belong to no tunnel.
func encrypted(f *model.Flow, i int) {
	gateway, other := netip.AddrFrom4([4]byte{198, 51, 100, byte(1 + i%3)}), netip.AddrFrom4([4]byte{203, 0, 113, byte(i % 40)})
	if i%7 == 0 {
		gateway, other = netip.MustParseAddr("2001:db8:5::1"), netip.AddrFrom16([16]byte{0x20, 1, 0xd, 0xb8, 5: 9, 15: byte(i)})
	}
	port := uint16(50_000 + i%100)
	way := []struct {
		protocol uint8
		port     uint16
	}{{50, 0}, {17, 4500}, {17, 443}, {6, 443}, {17, 500}, {17, 33_000}}[i%6]
	f.Protocol, f.Src, f.SrcPort, f.Dst, f.DstPort = way.protocol, gateway, way.port, other, port
	if i%2 == 0 {
		f.Src, f.SrcPort, f.Dst, f.DstPort = other, port, gateway, way.port
	}
	if i%50 == 0 {
		f.Start = f.End - 3_500_000 - int64(i%100_000)
	}
}

// stored reads a table.
func (w *world) stored(table string) map[any]model.Amount {
	w.t.Helper()
	out := map[any]model.Amount{}
	var numbers [11]proto.ColUInt32
	var client, server proto.ColIPv6
	var amounts [4]proto.ColUInt64
	columns := map[string][]string{
		"server_5m":    {"server", "direction", "site", "far_server", "far_site", "category", "initiator"},
		"tunnel_5m":    {"tunnel", "direction", "wrap", "ip_version"},
		"host_pair_1h": {"category", "known", "client_site", "server_site", "client_range", "server_range", "client_as", "server_as", "client_scope * 256 + client_class", "server_scope * 256 + server_class"},
	}
	columns["server_1h"], columns["tunnel_1h"] = columns["server_5m"], columns["tunnel_5m"]
	sql, results := "SELECT toUnixTimestamp(time) AS n0", proto.Results{{Name: "n0", Data: &numbers[0]}}
	column := func(what, name string, data proto.ColResult) {
		sql, results = sql+", "+what+" AS "+name, append(results, proto.ResultColumn{Name: name, Data: data})
	}
	for i, name := range columns[table] {
		column("toUInt32("+name+")", "n"+string(rune('b'+i)), &numbers[i+1])
	}
	sums := []string{"bytes", "packets", "flows", "0"}
	if table == "host_pair_1h" {
		column("client", "c", &client)
		column("server", "s", &server)
		sums = []string{"sent", "sent_records", "received", "received_records"}
	}
	for i, name := range sums {
		column("toUInt64(sum("+name+"))", "a"+string(rune('b'+i)), &amounts[i])
	}
	must(w.t, w.db.Do(w.t.Context(), ch.Query{Body: sql + " FROM " + table + " GROUP BY ALL", Result: results, OnResult: func(context.Context, proto.Block) error {
		for i := range numbers[0] {
			n := func(at int) uint32 { return numbers[at][i] }
			sum := model.Amount{Bytes: amounts[0][i], Packets: amounts[1][i], Flows: amounts[2][i]}
			switch table {
			case "host_pair_1h":
				k := spread.Pair{Time: n(0), Category: uint16(n(1)), Known: n(2) == 1,
					Client: spread.PairEnd{Host: client[i], Site: n(3), Range: n(5), AS: n(7), Scope: model.Scope(n(9) >> 8), Class: model.Class(n(9))},
					Server: spread.PairEnd{Host: server[i], Site: n(4), Range: n(6), AS: n(8), Scope: model.Scope(n(10) >> 8), Class: model.Class(n(10))}}
				for way, a := range map[model.Direction]model.Amount{2: {Bytes: amounts[0][i], Flows: amounts[1][i]}, 1: {Bytes: amounts[2][i], Flows: amounts[3][i]}} {
					if k.Direction = way; a.Flows > 0 || a.Bytes > 0 {
						out[k] = a
					}
				}
			case "tunnel_5m", "tunnel_1h":
				out[spread.Tunnel{Time: n(0), Tunnel: n(1), Direction: model.Direction(n(2)), Wrap: uint8(n(3)), IPVersion: uint8(n(4))}] = sum
			default:
				out[spread.Server{Time: n(0), Server: n(1), Direction: model.Direction(n(2)), Site: n(3), FarServer: n(4), FarSite: n(5), Category: uint16(n(6)), Initiator: model.Initiator(n(7))}] = sum
			}
		}
		return nil
	}}))
	return out
}
