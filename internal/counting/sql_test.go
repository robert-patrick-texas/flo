package counting_test

import (
	"fmt"
	"math/rand/v2"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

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
		mark := before.Mark(&x, in, role, outer)
		port, _ := after.Input(&x)
		wide := netip.AddrFrom16(x.Dst.As16()).String()
		rows = append(rows, fmt.Sprintf("(%d, %d, %d, %d, %d, %d, %d, %d, %d, %d, '%s')", n, x.Received, x.Router, x.InIf, x.OutIf, map[bool]int{true: 1}[x.Leaving], mark, role, x.Bytes, x.Packets, wide))
		want["turned"][n] = (mark == model.Extra) != (after.Mark(&x, port, role, outer) == model.Extra)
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
