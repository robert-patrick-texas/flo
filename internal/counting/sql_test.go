package counting_test

import (
	"fmt"
	"math/rand/v2"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

var noon = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

func some(r *rand.Rand, list ...string) string { return list[r.IntN(len(list))] }

// renumbered are three routers that give the indexes of their interfaces to others at noon.
func renumbered(r *rand.Rand) *model.Settings {
	s := &model.Settings{Sites: []model.Site{{ID: 101, Kind: model.FieldSite}}}
	for router := uint32(301); router <= 303; router++ {
		s.Routers = append(s.Routers, model.Router{ID: router, Site: 101})
		for i, second := range r.Perm(4) {
			x := model.Interface{ID: router*10 + uint32(i), Router: router, Role: []model.Role{model.RoleHosts, model.RoleTunnel, model.RoleFirewall, model.RoleFirewall}[i], Measured: some(r, "", model.MeasuredLeaving),
				Indexes: []model.IndexPeriod{{Index: uint32(i + 1), From: noon.Add(-6 * time.Hour), To: &noon}, {Index: uint32(second + 1), From: noon}}}
			if router == 303 && i == 3 {
				x.Indexes = nil // no index of it is known
			}
			s.Interfaces = append(s.Interfaces, x)
		}
	}
	return s
}

// anyRecord is one of the hours around noon, and one in ten of the moment itself.
func anyRecord(r *rand.Rand, n uint32) model.Record {
	at := noon.Add(time.Duration(r.IntN(16*3600)-8*3600) * time.Second)
	if n%10 == 0 {
		at = noon.Add(time.Duration(r.IntN(3)-1) * time.Millisecond) // around the change
	}
	x := model.Record{Router: 301 + uint32(r.IntN(4)), InIf: uint32(r.IntN(6)), OutIf: uint32(r.IntN(6)), Leaving: r.IntN(2) == 0, Exported: at.UnixMilli(), Received: at.UnixMilli(), Clock: 0, Bytes: 1000, Packets: 2,
		Dst: netip.MustParseAddr(some(r, "198.18.1.9", "239.1.1.1", "203.0.113.255", "240.0.0.1", "2001:db8::1", "ff02::5", "feff::1", "224.0.0.0", "239.255.255.255"))}
	if r.IntN(20) == 0 {
		x.Bytes = 1
	}
	return x
}

// TestTheConditionsSayWhatMarkSays: for random records, and a router that gives the indexes of its interfaces to others at noon, the conditions in SQL
// find those whose mark would be another one, and those that had one of some interfaces.
func TestTheConditionsSayWhatMarkSays(t *testing.T) {
	db := testdb.ClickHouse(t)
	r := rand.New(rand.NewPCG(7, 70))
	was, now := renumbered(r), renumbered(r)
	now.Routers = was.Routers
	for i := range now.Interfaces {
		now.Interfaces[i].Indexes = was.Interfaces[i].Indexes
	}
	before, after := counting.New(was), counting.New(now)
	outer := model.Facts{Site: model.SiteOutside, Scope: model.ScopeInternet}
	want := map[string]map[uint32]bool{"turned": {}, "leaves": {}, "out": {}}
	var rows []string
	for n := range uint32(4000) {
		x := anyRecord(r, n)
		in, role := before.Input(&x)
		mark := before.Mark(&x, in, role, outer, model.Facts{})
		port, _ := after.Input(&x)
		wide := netip.AddrFrom16(x.Dst.As16()).String()
		rows = append(rows, fmt.Sprintf("(%d, %d, %d, %d, %d, %d, %d, %d, %d, %d, '%s')", n, x.Received, x.Router, x.InIf, x.OutIf, map[bool]int{true: 1}[x.Leaving], mark, role, x.Bytes, x.Packets, wide))
		want["turned"][n] = (mark == model.Extra) != (after.Mark(&x, port, role, outer, model.Facts{}) == model.Extra)
		want["leaves"][n] = port.Leaving()
		out := after.Interface(x.Router, x.OutIf, x.Sent())
		want["out"][n] = out.Leaving()
	}
	for some := range slices.Chunk(rows, 1000) {
		testdb.Must(t, chdb.Exec(t.Context(), db, `INSERT INTO flow (batch, time, received, exported, router, in_if, out_if, leaving, mark, in_role, bytes, packets, dst_addr) SELECT n, toDateTime(intDiv(at, 1000)), fromUnixTimestamp64Milli(at), fromUnixTimestamp64Milli(at), r, i, o, l, m, x, b, p, toIPv6(d)
			FROM VALUES('n UInt32, at Int64, r UInt32, i UInt32, o UInt32, l UInt8, m UInt8, x UInt8, b UInt64, p UInt64, d String', `+strings.Join(some, ", ")+")"))
	}
	var list []*model.Interface
	for i := range now.Interfaces {
		if now.Interfaces[i].Leaving() {
			list = append(list, &now.Interfaces[i])
		}
	}
	for what, sql := range map[string]string{"turned": counting.OtherWay(counting.At("in_if", list...)), "leaves": counting.At("in_if", list...), "out": counting.At("out_if", list...)} {
		found := map[bool]int{}
		got := testdb.Text(t, db, "SELECT arrayStringConcat(arrayMap(x -> toString(x.2), arraySort(groupArray((batch, toUInt8("+sql+"))))), '') AS n FROM flow")
		for n, c := range got {
			is := c == '1'
			if found[is]++; is != want[what][uint32(n)] {
				t.Errorf("%s: record %d is %t in SQL, and %t in Go", what, n, is, !is)
			}
		}
		if len(got) != 4000 || found[true] < 100 || found[false] < 100 {
			t.Errorf("%s: %v of %d records", what, found, len(got))
		}
	}
	if got := testdb.Text(t, db, "SELECT toString(count()) AS n FROM flow WHERE "+counting.At("in_if")); got != "0" {
		t.Errorf("of no interface: %s records", got)
	}
}

// severalWays are two data centers with one server network, a third one, a DMZ behind the first one and a pool behind the first two, by some settings:
// roles, sites of an interface and gateways are drawn. Addresses can be on two kinds of interface, and at two sites.
func severalWays(r *rand.Rand) *model.Settings {
	gateways := func(some ...uint32) (out []uint32) {
		for _, id := range some {
			if r.IntN(3) > 0 {
				out = append(out, id)
			}
		}
		return out
	}
	s := &model.Settings{Sites: []model.Site{{ID: 101, Kind: model.Gateway}, {ID: 102, Kind: model.Gateway}, {ID: 103, Kind: model.Gateway}, {ID: 104, Kind: model.DataCenter, Gateways: gateways(101)},
		{ID: 105, Kind: model.FieldSite, Gateways: gateways(101, 102)}, {ID: 106, Kind: model.FieldSite}}}
	for i := range uint32(6) {
		router := 301 + i
		s.Routers = append(s.Routers, model.Router{ID: router, Site: 101 + i/2, Retired: r.IntN(8) == 0})
		for index := uint32(1); index <= 4; index++ {
			x := model.Interface{ID: router*10 + index, Router: router, Role: []model.Role{model.RoleHosts, model.RoleHosts, model.RoleCloud, model.RoleFirewall, model.RoleRouter}[r.IntN(5)], Indexes: []model.IndexPeriod{{Index: index}}}
			if r.IntN(3) == 0 {
				x.Only = gateways(101, 102, 103, 106, 105)
			}
			for range r.IntN(3) {
				x.Addresses = append(x.Addresses, netip.MustParseAddr(some(r, hops...)))
			}
			s.Interfaces = append(s.Interfaces, x)
		}
	}
	return s
}

var hops = []string{"198.19.0.1", "198.19.0.2", "198.19.0.3", "198.19.0.4", "2001:db8::1", "2001:db8::2", "fe80::1", "fe80::2", "fe80::3"}

// same holds a condition in SQL against what Go says of each record, by its number. It gives how many records it finds.
func same(t *testing.T, db *chpool.Pool, what, sql string, want map[int]bool) (found int) {
	t.Helper()
	for n, c := range testdb.Text(t, db, "SELECT arrayStringConcat(arrayMap(x -> toString(x.2), arraySort(groupArray((batch, toUInt8("+sql+"))))), '') AS n FROM flow") {
		if is := c == '1'; is != want[n] {
			t.Fatalf("%s: record %d is %t in SQL, and %t in Go", what, n, is, want[n])
		} else if is {
			found++
		}
	}
	return found
}

// TestTheMarkInSQL: for random settings of the ways in, the condition finds the records whose role or mark would be another one by other settings,
// among those that came in by some interfaces. And TurnedBack finds what TurnsBack says.
func TestTheMarkInSQL(t *testing.T) {
	db, turned := testdb.ClickHouse(t), 0
	for seed := range uint64(6) {
		r := rand.New(rand.NewPCG(seed, 86))
		was, now := severalWays(r), severalWays(r)
		before, after := counting.New(was), counting.New(now)
		var list []*model.Interface
		for i := range now.Interfaces {
			if seed == 0 || r.IntN(2) == 0 {
				list = append(list, &now.Interfaces[i])
			}
		}
		want, back, rows := map[int]bool{}, map[int]bool{}, []string{}
		for n := range 4000 {
			x := model.Record{Router: 301 + uint32(r.IntN(6)), InIf: 1 + uint32(r.IntN(4)), OutIf: 1 + uint32(r.IntN(5)), Exported: noon.UnixMilli(), Received: noon.UnixMilli(), Bytes: 1000, Packets: 2, Dst: netip.MustParseAddr("198.18.1.9")}
			hop := "::"
			if r.IntN(4) > 0 {
				x.NextHop = netip.MustParseAddr(some(r, hops...))
				hop = netip.AddrFrom16(x.NextHop.As16()).String()
			}
			facts := func() model.Facts {
				if r.IntN(5) == 0 {
					return model.Facts{Site: model.SiteOutside, Scope: model.ScopeInternet}
				}
				return model.Facts{Site: 101 + uint32(r.IntN(6)), Scope: []model.Scope{model.ScopePrivate, model.ScopeFirewallNAT}[r.IntN(2)]}
			}
			src, dst := facts(), facts()
			in, role := before.Input(&x)
			mark := before.Mark(&x, in, role, src, dst)
			port, is := after.Input(&x)
			want[n] = slices.Contains(list, port) && (role != is || mark != after.Mark(&x, port, is, src, dst))
			back[n] = src.Site > model.SiteOutside && counting.TurnsBack(now.Sites[src.Site-101].Gateways, 101+(x.Router-301)/2, dst)
			rows = append(rows, fmt.Sprintf("(%d, %d, %d, %d, %d, %d, %d, %d, %d, %d, '%s')", n, x.Router, x.InIf, x.OutIf, mark, role, src.Site, src.Scope, dst.Site, dst.Scope, hop))
		}
		testdb.Must(t, chdb.Exec(t.Context(), db, "TRUNCATE TABLE flow"))
		for some := range slices.Chunk(rows, 1000) {
			testdb.Must(t, chdb.Exec(t.Context(), db, fmt.Sprintf(`INSERT INTO flow (batch, time, received, exported, router, in_if, out_if, mark, in_role, src_site, src_scope, dst_site, dst_scope, bytes, packets, dst_addr, next_hop)
				SELECT n, toDateTime(%[1]d), fromUnixTimestamp64Milli(%[1]d000), fromUnixTimestamp64Milli(%[1]d000), r, i, o, m, x, a, b, c, d, 1000, 2, toIPv6('::ffff:198.18.1.9'), toIPv6(h)
				FROM VALUES('n UInt32, r UInt32, i UInt32, o UInt32, m UInt8, x UInt8, a UInt32, b UInt8, c UInt32, d UInt8, h String', `, noon.Unix())+strings.Join(some, ", ")+")"))
		}
		if found := same(t, db, "changed", after.Otherwise(list...), want); found < 200 || found > 3800 || len(want) != 4000 {
			t.Errorf("network %d: %d of %d records change", seed, found, len(want))
		}
		turned += same(t, db, "turned back", after.TurnedBack("(101 + intDiv(router - 301, 2))"), back)
		if got := testdb.Text(t, db, "SELECT toString(count()) AS n FROM flow WHERE "+after.Otherwise()); got != "0" {
			t.Errorf("of no interface: %s records", got)
		}
	}
	if turned < 200 {
		t.Errorf("only %d records are turned back", turned)
	}
}
