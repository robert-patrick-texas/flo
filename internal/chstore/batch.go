package chstore

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/spread"
)

// table is one that gets rows of every batch, or that Tidy looks after.
type table struct {
	name string
	day  bool // one partition for each day, else for each month
	days func(Keep) int
	// apart: flo-worker writes it, some minutes behind (counts.go). Nobody may ask it which batches flod has stored: flod would wait for ever for
	// one that it never sent there.
	apart bool
}

func flowDays(k Keep) int      { return k.Flows }
func minuteDays(k Keep) int    { return k.Minutes }
func hourDays(k Keep) int      { return k.Hours }
func rangeHourDays(k Keep) int { return k.RangeHours }
func healthDays(k Keep) int    { return k.Health }
func pairDays(k Keep) int      { return k.Pairs }

// HostPairs is the table that has a limit of its own, and that a person can turn off.
const HostPairs = "host_pair_1h"

// tables have a batch number in each row.
var tables = []table{
	{name: "flow", day: true, days: flowDays},
	{name: "interface_1m", day: true, days: minuteDays}, {name: "interface_1h", days: hourDays},
	{name: "site_pair_1m", day: true, days: minuteDays}, {name: "site_pair_1h", days: hourDays},
	{name: "range_pair_5m", day: true, days: minuteDays}, {name: "range_pair_1h", days: rangeHourDays},
	{name: "outside_5m", day: true, days: minuteDays}, {name: "outside_1h", days: hourDays},
	{name: "host_5m", day: true, days: minuteDays},
	{name: "server_5m", day: true, days: minuteDays, apart: true}, {name: "server_1h", days: hourDays, apart: true},
	{name: "tunnel_5m", day: true, days: minuteDays, apart: true}, {name: "tunnel_1h", days: hourDays, apart: true},
	{name: HostPairs, day: true, days: pairDays, apart: true},
}

// partition gives the partition of a time in seconds, and where the condition that names it in a query.
func (t table) partition(seconds uint32) uint32 {
	at := time.Unix(int64(seconds), 0).UTC()
	month := uint32(at.Year()*100 + int(at.Month()))
	if t.day {
		return month*100 + uint32(at.Day())
	}
	return month
}

func (t table) where(partition uint32) string {
	if t.day {
		return fmt.Sprintf("toYYYYMMDD(time) = %d", partition)
	}
	return fmt.Sprintf("toYYYYMM(time) = %d", partition)
}

// piece is one insert: the rows of a batch for one partition of one table.
type piece struct {
	table     table
	partition uint32
	in        proto.Input
	stored    *proto.ColDateTime // of flow records: when they are sent
}

// cut makes the pieces of one table.
func cut[R any](t table, rows []R, seconds func(*R) uint32, fill func(*columns[R])) (out []piece) {
	parts := map[uint32][]R{}
	last, same := uint32(0), len(rows) > 0
	for i := range rows {
		p := t.partition(seconds(&rows[i]))
		same = same && (i == 0 || p == last)
		last = p
	}
	if same { // nearly always: then nothing is copied
		parts[last] = rows
	} else {
		for i := range rows {
			p := t.partition(seconds(&rows[i]))
			parts[p] = append(parts[p], rows[i])
		}
	}
	for p, rows := range parts {
		c := columns[R]{rows: rows}
		fill(&c)
		out = append(out, piece{table: t, partition: p, in: c.in})
	}
	return out
}

// summary makes the pieces of one summary.
func summary[K any](name string, rows []spread.Row[K], b *spool.Batch, seconds func(*K) uint32, fill func(*columns[spread.Row[K]])) []piece {
	return cut(named(name), rows, func(r *spread.Row[K]) uint32 { return seconds(&r.Key) }, func(c *columns[spread.Row[K]]) {
		c.origin(b.Collector, b.Number)
		c.time("time", func(r *spread.Row[K]) uint32 { return seconds(&r.Key) })
		c.u64("bytes", func(r *spread.Row[K]) uint64 { return r.Bytes })
		c.u64("packets", func(r *spread.Row[K]) uint64 { return r.Packets })
		c.u64("flows", func(r *spread.Row[K]) uint64 { return r.Flows })
		fill(c)
	})
}

func named(name string) table {
	for _, t := range tables {
		if t.name == name {
			return t
		}
	}
	panic("no table " + name) // the first test that runs the code finds it
}

// Prepare makes the rows of a batch, and gives the function that stores them. The measures go last: they call a minute
// complete, and that is true only when all its flows are stored. See spool.Database.
func (s *Store) Prepare(b *spool.Batch) func(ctx context.Context, ask bool) error {
	byTable := pieces(b)
	health := healthRows(b)
	return func(ctx context.Context, ask bool) error {
		db, err := s.db(ctx)
		if err != nil {
			return err
		}
		errs := make([]error, len(byTable))
		var all sync.WaitGroup
		for i, pieces := range byTable {
			all.Go(func() {
				for _, p := range pieces {
					if errs[i] == nil {
						errs[i] = s.send(ctx, db, b, p, ask)
					}
				}
			})
		}
		all.Wait() // the others end well also when one fails: then less is left for the next try
		if err := errors.Join(errs...); err != nil {
			return err
		}
		return s.sendHealth(ctx, db, b, health, ask)
	}
}

func (s *Store) send(ctx context.Context, db *chpool.Pool, b *spool.Batch, p piece, ask bool) error {
	if ask {
		there, err := has(ctx, db, p.table.name, p.table.where(p.partition), b.Collector, b.Number)
		if there || err != nil {
			return err
		}
	}
	if p.stored != nil {
		p.stored.Data = slices.Repeat([]proto.DateTime{proto.ToDateTime(s.o.Clock.Now())}, len(p.stored.Data))
	}
	return p.insert(ctx, db, p.table.name, s.insertName(b, p.table.name), b.Number)
}

// insert puts the rows into a table, with one insert. name begins its ID.
func (p piece) insert(ctx context.Context, db *chpool.Pool, table, name string, batch uint64) error {
	if err := db.Do(ctx, ch.Query{Body: p.in.Into(table), Input: p.in, QueryID: fmt.Sprintf("%s-%d", name, p.partition)}); err != nil {
		return fmt.Errorf("batch %d for the table %s: %w", batch, table, err)
	}
	return nil
}

// insertName is the ID of an insert, for Begin.
func (s *Store) insertName(b *spool.Batch, table string) string {
	return fmt.Sprintf("%s%d-%s", s.queryName(b.Collector), b.Number, table)
}

// pieces makes the rows of every table, each on a core of its own. They come from the batch alone: made again, they
// are the same.
func pieces(b *spool.Batch) [][]piece {
	if len(b.Flows) == 0 {
		return nil
	}
	lists := map[uint32]bool{}
	for _, number := range b.Lists {
		lists[number] = true
	}
	var flows []piece
	var all sync.WaitGroup
	all.Go(func() { flows = flowPieces(b) })
	out := summaryPieces(b, spread.Summarize(b.Flows, func(n uint32) bool { return lists[n] }))
	all.Wait()
	return append(out, flows)
}

func flowPieces(b *spool.Batch) []piece {
	from := func(f *model.Flow) uint32 { ms, _ := f.Span(); return uint32(ms / 1000) }
	pieces := cut(named("flow"), b.Flows, from, func(c *columns[model.Flow]) {
		c.origin(b.Collector, b.Number)
		c.time("time", from)
		c.ms("start", func(f *model.Flow) int64 { return f.Start })
		c.ms("end", func(f *model.Flow) int64 { return f.End })
		c.ms("exported", func(f *model.Flow) int64 { return f.Exported })
		c.ms("received", func(f *model.Flow) int64 { return f.Received })
		c.i64("clock_shift", func(f *model.Flow) int64 { return f.ClockShift })
		c.i64("clock", func(f *model.Flow) int64 { return f.Clock })
		c.i64("before_ms", func(f *model.Flow) int64 { return f.Before })
		recordColumns(c)
		endColumns(c, "src_", func(f *model.Flow) (netip.Addr, uint16, *model.Facts) { return f.Src, f.SrcPort, &f.SrcFacts })
		endColumns(c, "dst_", func(f *model.Flow) (netip.Addr, uint16, *model.Facts) { return f.Dst, f.DstPort, &f.DstFacts })
	})
	for i, p := range pieces {
		pieces[i].stored = &proto.ColDateTime{Data: make([]proto.DateTime, p.in[0].Data.Rows())}
		pieces[i].in = append(p.in, proto.InputColumn{Name: "stored", Data: pieces[i].stored})
	}
	return pieces
}

func recordColumns(c *columns[model.Flow]) {
	c.u32("router", func(f *model.Flow) uint32 { return f.Router })
	c.u32("domain", func(f *model.Flow) uint32 { return f.Domain })
	c.u8("ip_version", func(f *model.Flow) uint8 {
		if f.Src.Is4() {
			return 4
		}
		return 6
	})
	c.u8("protocol", func(f *model.Flow) uint8 { return f.Protocol })
	c.u16("tcp_flags", func(f *model.Flow) uint16 { return f.TCPFlags })
	c.u8("dscp", func(f *model.Flow) uint8 { return f.DSCP })
	c.u32("vrf", func(f *model.Flow) uint32 { return f.VRF })
	c.ip("next_hop", func(f *model.Flow) netip.Addr { return f.NextHop })
	c.u64("bytes", func(f *model.Flow) uint64 { return f.Bytes })
	c.u64("packets", func(f *model.Flow) uint64 { return f.Packets })
	c.u32("in_if", func(f *model.Flow) uint32 { return f.InIf })
	c.u32("out_if", func(f *model.Flow) uint32 { return f.OutIf })
	c.u8("in_role", func(f *model.Flow) uint8 { return uint8(f.InRole) })
	c.u16("category", func(f *model.Flow) uint16 { return f.Category })
	c.u32("rule", func(f *model.Flow) uint32 { return f.Rule })
	c.word("router_app", func(f *model.Flow) string { return f.App })
	c.u8("initiator", func(f *model.Flow) uint8 { return uint8(f.Initiator) })
	c.list("tags", func(f *model.Flow) []uint32 { return f.Tags })
	c.u8("mark", func(f *model.Flow) uint8 { return uint8(f.Mark) })
	c.u8("leaving", func(f *model.Flow) uint8 {
		if f.Leaving {
			return 1
		}
		return 0
	})
	c.u32("settings", func(f *model.Flow) uint32 { return f.Settings })
}

func endColumns(c *columns[model.Flow], end string, get func(*model.Flow) (netip.Addr, uint16, *model.Facts)) {
	facts := func(f *model.Flow) *model.Facts { _, _, facts := get(f); return facts }
	c.ip(end+"addr", func(f *model.Flow) netip.Addr { a, _, _ := get(f); return a })
	c.u16(end+"port", func(f *model.Flow) uint16 { _, p, _ := get(f); return p })
	c.u32(end+"range", func(f *model.Flow) uint32 { return facts(f).Range })
	c.u32(end+"site", func(f *model.Flow) uint32 { return facts(f).Site })
	c.u8(end+"scope", func(f *model.Flow) uint8 { return uint8(facts(f).Scope) })
	c.u8(end+"class", func(f *model.Flow) uint8 { return uint8(facts(f).Class) })
	c.u32(end+"as", func(f *model.Flow) uint32 { return facts(f).AS })
}
