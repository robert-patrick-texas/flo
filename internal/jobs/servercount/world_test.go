package servercount

import (
	"context"
	"fmt"
	"maps"
	"math/big"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/servers"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/spread"
	"github.com/robert-patrick-texas/flo/internal/spread/madeup"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

var must = testdb.Must

// newYear is the end of a day, of a month and of a year.
var newYear = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

const (
	payroll, files, backup, portal, old = 101, 102, 103, 104, 105
	tcp                                 = 6
)

// network has servers in the addresses of package madeup: one address with a port, ranges in ranges, IPv6, and one with a begin and an end.
func network(t testing.TB, more ...servers.Entry) *servers.Table {
	t.Helper()
	in := netip.MustParsePrefix
	table, err := servers.New(append([]servers.Entry{
		{Server: payroll, Range: in("198.18.1.5/32"), Protocol: tcp, Ports: []servers.PortRange{{From: 443, To: 443}}, Own: true},
		{Server: payroll, Range: in("2001:db8:1::/64"), Own: true},
		{Server: files, Range: in("198.18.0.0/19"), Own: true},
		{Server: backup, Range: in("198.18.1.0/24"), Protocol: tcp, Ports: []servers.PortRange{{From: 443, To: 443}, {From: 49_152, To: 55_000}}, Own: true},
		{Server: portal, Range: in("2001:db8::/36"), Protocol: tcp, Ports: []servers.PortRange{{From: 50_000, To: 65_535}}, Own: true},
		{Server: old, Range: in("198.18.32.0/20"), Own: true, From: newYear.Add(-20 * time.Second).UnixMilli(), To: newYear.Add(time.Second).UnixMilli()},
	}, more...))
	must(t, err)
	return table
}

// world is a flow database with what flod stored in it, and the settings beside it.
type world struct {
	t       testing.TB
	db      *chpool.Pool
	reach   chdb.Options
	pg      *pgxpool.Pool
	store   *chstore.Store
	clock   *model.TestClock
	flod    *collector
	servers *settings
	flows   map[uint16]map[uint64][]model.Flow // by collector and batch
	c       *Counter
}

type settings struct {
	table *servers.Table
	since []time.Time
	by    []*servers.Table
	from  []time.Time
}

func (s *settings) Servers(context.Context) (*servers.Table, uint64, error) { return s.table, 1, nil }
func (s *settings) ServersCounted(_ context.Context, by *servers.Table, since time.Time) error {
	s.since, s.by = append(s.since, since), append(s.by, by)
	return nil
}
func (s *settings) ServersCountedFrom(_ context.Context, since time.Time) error {
	s.from = append(s.from, since)
	return nil
}

// collector is a flod that says what is stored whole.
type collector struct {
	fake.Collector
	status control.Status
	away   bool
	asked  func() // nil: nothing happens
}

func (f *collector) Status(context.Context) (*control.Status, error) {
	if f.asked != nil {
		f.asked()
	}
	if f.away {
		return nil, context.DeadlineExceeded
	}
	s := f.status
	return &s, nil
}

func newWorld(t testing.TB) *world {
	t.Helper()
	w := &world{t: t, db: testdb.ClickHouse(t), pg: testdb.Postgres(t), clock: new(model.TestClock), flod: new(collector), servers: &settings{table: network(t)}, flows: map[uint16]map[uint64][]model.Flow{}}
	w.reach = testdb.Reach(t, w.db)
	w.clock.Set(newYear.Add(time.Hour))
	w.store = chstore.New(chstore.Options{Options: w.reach, Name: "main", Clock: w.clock, WithoutTables: true, Keep: keep})
	t.Cleanup(w.store.Close)
	w.flod.status = control.Status{Collector: 1, Spool: control.SpoolStatus{Limit: 100, Databases: []control.Feed{{Name: "main"}}}}
	w.restart()
	return w
}

func keep() chstore.Keep {
	return chstore.Keep{Flows: 10, Minutes: 30, Hours: 400, RangeHours: 90, Health: 400, DiskPercent: 95}
}

func (w *world) options() Options {
	return Options{Flows: func(context.Context) (*chpool.Pool, error) { return w.db, nil }, DB: w.pg, Servers: w.servers, Collector: w.flod, Clock: w.clock, poll: time.Millisecond}
}

// restart is a new flo-worker.
func (w *world) restart() { w.c = New(w.options()) }

// put stores a batch whole, as flod does.
func (w *world) put(collector uint16, number uint64, flows []model.Flow) {
	w.t.Helper()
	b := &spool.Batch{Number: number, Collector: collector, Flows: flows, Health: []model.Health{{Collector: model.CollectorMinute{Time: w.clock.Now().Unix() / 60 * 60}}}}
	must(w.t, w.store.Prepare(b)(w.t.Context(), false))
	w.know(collector, number, flows)
}

func (w *world) know(collector uint16, number uint64, flows []model.Flow) {
	if w.flows[collector] == nil {
		w.flows[collector] = map[uint64][]model.Flow{}
	}
	w.flows[collector][number] = flows
	if collector == w.flod.status.Collector {
		w.flod.status.Spool.Databases[0].Stored = number
	}
}

func (w *world) tick() {
	w.t.Helper()
	must(w.t, w.c.Tick(w.t.Context()))
}

// count runs the job.
func (w *world) count() {
	w.t.Helper()
	_, err := w.c.stored(w.t.Context(), func(float64) {})
	must(w.t, err)
	_, err = w.pg.Exec(w.t.Context(), "UPDATE job SET state = 'done', started_at = now(), ended_at = now() WHERE state = 'waiting'")
	must(w.t, err)
}

func (w *world) jobs() (n int) {
	w.t.Helper()
	must(w.t, w.pg.QueryRow(w.t.Context(), "SELECT count(*) FROM job WHERE kind = $1 AND state = 'waiting'", Kind).Scan(&n))
	return n
}

func (w *world) states() map[uint16]*state {
	w.t.Helper()
	all, err := states(w.t.Context(), w.db)
	must(w.t, err)
	return all
}

type rows map[string]map[spread.Server]model.Amount

// and gives the rows of both.
func (r rows) and(more rows) rows {
	for table := range r {
		maps.Copy(r[table], more[table])
	}
	return r
}

// plain counts the flows a second time: by running totals in whole numbers of any size, and with nothing of the package spread.
func (w *world) plain(by *servers.Table, day func(time.Time) bool) rows {
	out := rows{"server_5m": {}, "server_1h": {}}
	for _, batches := range w.flows {
		for _, flows := range batches {
			for i := range flows {
				if flows[i].Mark == model.Counted {
					w.record(out, by, &flows[i])
				}
			}
		}
	}
	for _, t := range out {
		maps.DeleteFunc(t, func(k spread.Server, _ model.Amount) bool {
			return day != nil && !day(time.Unix(int64(k.Time), 0).UTC())
		})
	}
	return out
}

func (w *world) record(out rows, by *servers.Table, f *model.Flow) {
	from, to := f.Span()
	src, dst := by.Find(f.Src, f.Protocol, f.SrcPort, from), by.Find(f.Dst, f.Protocol, f.DstPort, from)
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
	for table, step := range map[string]int64{"server_5m": 300_000, "server_1h": 3_600_000} {
		for at := from / step * step; at == from/step*step || at < to; at += step {
			part := model.Amount{Bytes: upTo(f.Bytes, at+step) - upTo(f.Bytes, at), Packets: upTo(f.Packets, at+step) - upTo(f.Packets, at)}
			if from == to {
				part = model.Amount{Bytes: f.Bytes, Packets: f.Packets}
			}
			if at <= from {
				part.Flows = 1
			}
			for _, k := range []spread.Server{
				{Server: src, Direction: 2, Site: f.SrcFacts.Site, FarServer: dst, FarSite: f.DstFacts.Site},
				{Server: dst, Direction: 1, Site: f.DstFacts.Site, FarServer: src, FarSite: f.SrcFacts.Site},
			} {
				if k.Server == 0 {
					continue
				}
				k.Time, k.Category, k.Initiator = uint32(at/1000), f.Category, f.Initiator
				sum := out[table][k]
				sum.Add(part)
				out[table][k] = sum
			}
		}
	}
}

// stored reads a table by server.
func (w *world) stored(table string) map[spread.Server]model.Amount {
	w.t.Helper()
	out := map[spread.Server]model.Amount{}
	var at, server, site, farServer, farSite proto.ColUInt32
	var direction, initiator proto.ColUInt8
	var category proto.ColUInt16
	var bytes, packets, flows proto.ColUInt64
	must(w.t, w.db.Do(w.t.Context(), ch.Query{
		Body: "SELECT toUnixTimestamp(time) AS at, server, direction, site, far_server, far_site, category, initiator, sum(bytes) AS b, sum(packets) AS p, sum(flows) AS f FROM " + table + " GROUP BY ALL",
		Result: proto.Results{{Name: "at", Data: &at}, {Name: "server", Data: &server}, {Name: "direction", Data: &direction}, {Name: "site", Data: &site}, {Name: "far_server", Data: &farServer}, {Name: "far_site", Data: &farSite},
			{Name: "category", Data: &category}, {Name: "initiator", Data: &initiator}, {Name: "b", Data: &bytes}, {Name: "p", Data: &packets}, {Name: "f", Data: &flows}},
		OnResult: func(context.Context, proto.Block) error {
			for i := range at {
				out[spread.Server{Time: at[i], Server: server[i], Direction: model.Direction(direction[i]), Site: site[i], FarServer: farServer[i], FarSite: farSite[i], Category: category[i], Initiator: model.Initiator(initiator[i])}] = model.Amount{Bytes: bytes[i], Packets: packets[i], Flows: flows[i]}
			}
			return nil
		}}))
	return out
}

// right holds both tables against a plain count of every flow, row by row and to the byte.
func (w *world) right(what string, want rows) {
	w.t.Helper()
	for table, want := range want {
		got := w.stored(table)
		var bad []string
		for k, a := range want {
			if got[k] != a {
				bad = append(bad, fmt.Sprintf("%+v: %+v, want %+v", k, got[k], a))
			}
		}
		for k, a := range got {
			if _, ok := want[k]; !ok {
				bad = append(bad, fmt.Sprintf("%+v: %+v, want no row", k, a))
			}
		}
		if len(bad) > 0 {
			slices.Sort(bad)
			w.t.Fatalf("%s: %s has %d rows, and %d of %d are wrong, such as\n%s", what, table, len(got), len(bad), len(want), bad[0])
		}
	}
}

// several makes flows around a moment, with many of them between the servers.
func several(seed uint64, n int, at time.Time) []model.Flow {
	flows := madeup.Flows(seed, n, at)
	for i := range flows {
		f := &flows[i]
		f.Mark = model.Mark(1 + i%8/6) // most of them count
		if i%5 == 0 {                  // the sites with servers get more than their share
			f.Src, f.SrcFacts.Site = netip.AddrFrom4([4]byte{198, 18, byte(i % 3), byte(i % 7)}), uint32(100+i%3)
		}
		if i%40 == 0 {
			f.Dst, f.DstFacts.Site = netip.AddrFrom16([16]byte{0x20, 1, 0xd, 0xb8, 5: 1, 15: byte(i)}), 101
			f.Src = netip.AddrFrom16([16]byte{0x20, 1, 0xd, 0xb8, 5: 2, 15: byte(i)})
		}
		if i%50 == 0 { // an hour or nearly so, over whatever border is near
			f.Start = f.End - 3_500_000 - int64(i%100_000)
		}
	}
	return flows
}
