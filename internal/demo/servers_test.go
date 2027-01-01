package demo

import (
	"context"
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// clients gives what each address and port got, and what each one sent.
const clients = `SELECT dst_addr, dst_port, protocol, max(toInt64(from_ms)) AS at FROM flow WHERE mark = 1 GROUP BY ALL
	UNION ALL SELECT src_addr, src_port, protocol, max(toInt64(from_ms)) FROM flow WHERE mark = 1 GROUP BY ALL`

// TestTheServersOfTheDemo: about 40 servers at the data centers and at some field sites, each with traffic. Some are public by NAT, some at their own
// address, and the Internet reaches one that is not marked as public, and no other.
func TestTheServersOfTheDemo(t *testing.T) {
	t.Parallel()
	_, w := filled(t)
	all, _, err := w.Store.EveryServer(t.Context())
	must(t, err)
	if len(all) < 38 || len(all) > 45 {
		t.Errorf("the demo has %d servers", len(all))
	}
	table, _, err := w.Store.Servers(t.Context())
	must(t, err)
	names, public := map[uint32]string{0: ""}, map[string]map[string]int{}
	for _, x := range all {
		names[uint32(x.Id)] = x.Name
		public[x.Name] = map[string]int{}
		for _, e := range x.Entries {
			public[x.Name][string(e.Public)]++
		}
	}
	for name, want := range map[string]map[string]int{"Partner portal": {"other": 4}, "Software updates": {"other": 4, "no": 1}, "Open data": {"same": 2}, "Public DNS": {"same": 2}, "Payroll": {"no": 4}, "Backup": {"no": 4}, "Directory and DNS": {"no": 6}} {
		for _, kind := range []string{"no", "same", "other"} {
			if public[name][kind] != want[kind] {
				t.Errorf("%s has %v, want %v", name, public[name], want)
				break
			}
		}
	}
	var dst proto.ColIPv6
	var port proto.ColUInt16
	var protocol proto.ColUInt8
	var from proto.ColInt64
	used := map[string]bool{}
	must(t, w.Flows.Do(t.Context(), ch.Query{Body: clients,
		Result: proto.Results{{Name: "dst_addr", Data: &dst}, {Name: "dst_port", Data: &port}, {Name: "protocol", Data: &protocol}, {Name: "at", Data: &from}},
		OnResult: func(context.Context, proto.Block) error {
			for i := range dst.Rows() {
				a := netip.AddrFrom16(dst.Row(i)).Unmap()
				used[names[table.Find(a, protocol.Row(i), port.Row(i), from.Row(i))]] = true
			}
			return nil
		}}))
	for _, name := range names {
		if name != "" && !used[name] {
			t.Errorf("%s has no traffic", name)
		}
	}
	records, pairs := testdb.Text(t, w.Flows, "SELECT toString(sum(bytes)) AS n FROM flow WHERE mark = 1"), testdb.Text(t, w.Flows, "SELECT toString(sum(sent) + sum(received)) AS n FROM host_pair_1h")
	if records == "0" || pairs != records {
		t.Errorf("Host pairs have %s bytes, and the records that count %s", pairs, records)
	}
	asked := askReached(t, w)
	if len(asked) != len(all) {
		t.Errorf("flo knows of %d servers whether they were reached, of %d", len(asked), len(all))
	}
	for id, clients := range asked {
		if (clients > 0) != (names[id] == "Door control S05") {
			t.Errorf("%s was reached by %d", names[id], clients)
		}
	}
}

// askReached asks as the pages do, by what the demo counted. The count ended by the clock of this server, and the made-up day is older.
func askReached(t *testing.T, w *World) map[uint32]int64 {
	t.Helper()
	must(t, w.Flows.Do(t.Context(), ch.Query{Body: fmt.Sprintf("INSERT INTO server_counted SELECT * REPLACE (toDateTime(%d, 'UTC') AS until, version + 1 AS version) FROM server_counted FINAL", now.Unix())}))
	limits := query.LimitsFrom(settingsOf(t)())
	q := query.New(query.Options{Pool: w.Flows, Settings: w.Store, Directory: w.Store, Clock: fixed(now), Zone: func() *time.Location { return time.UTC }, Limits: func() query.Limits { return limits }})
	asked, err := q.ServersReached(t.Context(), model.Viewer{Key: "test", Role: model.ReadOnly})
	must(t, err)
	return asked
}
