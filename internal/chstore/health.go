package chstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"sync"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spool"
)

// measures is one insert into a table where a row that is written twice replaces itself. So nobody asks first.
type measures struct {
	table string
	in    proto.Input
}

// rowsOf gives the insert for one table, or nothing when it has no rows. The rows keep their order: of two with one key
// the later one stays.
func rowsOf[R any](table string, collector uint16, rows []R, fill func(*columns[R])) []measures {
	if len(rows) == 0 {
		return nil
	}
	c := columns[R]{rows: rows}
	c.add("collector", proto.ColUInt16(repeat(collector, len(rows))))
	fill(&c)
	return []measures{{table, c.in}}
}

// healthRows makes the rows of all measures of a batch.
func healthRows(b *spool.Batch) (out []measures) {
	var all model.Health
	var collectors []model.CollectorMinute
	for _, h := range b.Health {
		collectors = append(collectors, h.Collector)
		all.Routers = append(all.Routers, h.Routers...)
		all.Coverage = append(all.Coverage, h.Coverage...)
		all.Senders = append(all.Senders, h.Senders...)
		all.States = append(all.States, h.States...)
		all.Events = append(all.Events, h.Events...)
		all.Interfaces = append(all.Interfaces, h.Interfaces...)
	}
	out = append(out, rowsOf("collector_1m", b.Collector, collectors, collectorColumns)...)
	out = append(out, rowsOf("router_1m", b.Collector, all.Routers, routerColumns)...)
	out = append(out, rowsOf("coverage_1m", b.Collector, all.Coverage, coverageColumns)...)
	out = append(out, rowsOf("sender_1m", b.Collector, all.Senders, func(c *columns[model.Sender]) {
		c.time("time", func(r *model.Sender) uint32 { return uint32(r.Time) })
		c.ip("address", func(r *model.Sender) netip.Addr { return r.Address })
		c.u32("domain", func(r *model.Sender) uint32 { return r.Domain })
		c.word("format", func(r *model.Sender) string { return r.Format })
		c.u64("packets", func(r *model.Sender) uint64 { return r.Packets })
	})...)
	out = append(out, rowsOf("router_state", b.Collector, all.States, func(c *columns[model.RouterState]) {
		c.u32("router", func(r *model.RouterState) uint32 { return r.Router })
		c.u32("domain", func(r *model.RouterState) uint32 { return r.Domain })
		c.time("time", func(r *model.RouterState) uint32 { return uint32(r.Last.Unix()) })
		c.text("state", func(r *model.RouterState) string {
			state, _ := json.Marshal(r) // a struct of numbers, words and times
			return string(state)
		})
	})...)
	out = append(out, rowsOf("router_event", b.Collector, all.Events, func(c *columns[model.RouterEvent]) {
		c.time("time", func(r *model.RouterEvent) uint32 { return uint32(r.Time) })
		c.u32("router", func(r *model.RouterEvent) uint32 { return r.Router })
		c.u32("domain", func(r *model.RouterEvent) uint32 { return r.Domain })
		c.word("kind", func(r *model.RouterEvent) string { return string(r.Kind) })
		c.text("detail", func(r *model.RouterEvent) string { return r.Detail })
	})...)
	interfaces := rowsOf("router_interface", b.Collector, all.Interfaces, func(c *columns[model.RouterInterface]) {
		c.u32("router", func(r *model.RouterInterface) uint32 { return r.Router })
		c.u32("interface", func(r *model.RouterInterface) uint32 { return r.Index })
		c.time("time", func(r *model.RouterInterface) uint32 { return uint32(r.Time) })
		c.text("name", func(r *model.RouterInterface) string { return r.Name })
		c.text("description", func(r *model.RouterInterface) string { return r.Description })
	})
	for _, m := range interfaces {
		m.in = m.in[1:] // this table has no collector
		out = append(out, m)
	}
	return out
}

func coverageColumns(c *columns[model.CoverageMinute]) {
	c.time("time", func(r *model.CoverageMinute) uint32 { return uint32(r.Time) })
	c.u32("site", func(r *model.CoverageMinute) uint32 { return r.Site })
	c.u8("direction", func(r *model.CoverageMinute) uint8 { return uint8(r.Direction) })
	c.u16("expected", func(r *model.CoverageMinute) uint16 { return r.Expected })
	c.u16("reporting", func(r *model.CoverageMinute) uint16 { return r.Reporting })
	c.f32("share", func(r *model.CoverageMinute) float32 { return r.Share })
}

func routerColumns(c *columns[model.RouterMinute]) {
	type row = model.RouterMinute
	c.time("time", func(r *row) uint32 { return uint32(r.Time) })
	c.u32("router", func(r *row) uint32 { return r.Router })
	c.u32("domain", func(r *row) uint32 { return r.Domain })
	c.u32("site", func(r *row) uint32 { return r.Site })
	c.yes("reporting", func(r *row) bool { return r.Reporting })
	c.u64("packets", func(r *row) uint64 { return r.Packets })
	c.u64("records", func(r *row) uint64 { return r.Records })
	c.u64("lost_packets", func(r *row) uint64 { return r.LostPackets })
	c.u64("lost_records", func(r *row) uint64 { return r.LostRecords })
	c.u64("copies", func(r *row) uint64 { return r.Copies })
	c.u64("late", func(r *row) uint64 { return r.Late })
	c.u64("no_template", func(r *row) uint64 { return r.NoTemplate })
	c.u64("bad_time", func(r *row) uint64 { return r.BadTime })
	c.u64("broken", func(r *row) uint64 { return r.Broken })
	c.u64("not_stored", func(r *row) uint64 { return r.NotStored })
	c.u64("not_set", func(r *row) uint64 { return r.NotSet })
	c.u64("extra", func(r *row) uint64 { return r.Extra })
	c.yes("unmetered", func(r *row) bool { return r.Unmetered })
	c.u32("peak_10s", func(r *row) uint32 { return r.Peak10s })
	c.i64("clock_ms", func(r *row) int64 { return r.ClockMs })
	c.u32("sampling", func(r *row) uint32 { return r.Sampling })
}

func collectorColumns(c *columns[model.CollectorMinute]) {
	type row = model.CollectorMinute
	c.time("time", func(r *row) uint32 { return uint32(r.Time) })
	c.word("name", func(r *row) string { return r.Name })
	c.word("version", func(r *row) string { return r.Version })
	c.u32("settings", func(r *row) uint32 { return r.Settings })
	c.u64("packets", func(r *row) uint64 { return r.Packets })
	c.u64("records", func(r *row) uint64 { return r.Records })
	c.u32("peak_10s", func(r *row) uint32 { return r.Peak10s })
	c.u64("kernel_drops", func(r *row) uint64 { return r.KernelDrops })
	c.u64("unknown", func(r *row) uint64 { return r.Unknown })
	c.u64("broken", func(r *row) uint64 { return r.Broken })
	c.u64("not_stored", func(r *row) uint64 { return r.NotStored })
	c.u64("spool_bytes", func(r *row) uint64 { return r.SpoolBytes })
	c.u64("spool_limit", func(r *row) uint64 { return r.SpoolLimit })
	c.u64("spool_records", func(r *row) uint64 { return r.SpoolRecords })
	c.u64("oldest_ms", func(r *row) uint64 { return r.OldestMs })
	c.u32("write_ms", func(r *row) uint32 { return r.WriteMs })
	c.u32("searchable_ms", func(r *row) uint32 { return r.SearchableMs })
	c.f32("cpu_percent", func(r *row) float32 { return r.CPUPercent })
	c.u64("memory_used", func(r *row) uint64 { return r.MemoryUsed })
	c.u64("memory_all", func(r *row) uint64 { return r.MemoryAll })
	c.u64("disk_used", func(r *row) uint64 { return r.DiskUsed })
	c.u64("disk_all", func(r *row) uint64 { return r.DiskAll })
	c.u64("buffer_asked", func(r *row) uint64 { return r.BufferAsked })
	c.u64("buffer_got", func(r *row) uint64 { return r.BufferGot })
}

func sendHealth(ctx context.Context, db *chpool.Pool, rows []measures) error {
	errs := make([]error, len(rows))
	var all sync.WaitGroup
	for i, m := range rows {
		all.Go(func() {
			if err := db.Do(ctx, ch.Query{Body: m.in.Into(m.table), Input: m.in}); err != nil {
				errs[i] = fmt.Errorf("measures for the table %s: %w", m.table, err)
			}
		})
	}
	all.Wait()
	return errors.Join(errs...)
}

// PutCounters stores the byte counters of interfaces. See model.CounterSink.
func (s *Store) PutCounters(ctx context.Context, counters []model.InterfaceCounters) error {
	type row = model.InterfaceCounters
	rows := rowsOf("interface_counter", 0, counters, func(c *columns[row]) {
		c.time("time", func(r *row) uint32 { return uint32(r.Time) })
		c.u32("router", func(r *row) uint32 { return r.Router })
		c.u32("interface", func(r *row) uint32 { return r.Index })
		c.u32("seconds", func(r *row) uint32 { return r.Seconds })
		c.known("in_bytes", func(r *row) *uint64 { return r.InBytes })
		c.known("out_bytes", func(r *row) *uint64 { return r.OutBytes })
		c.known("in_errors", func(r *row) *uint64 { return r.InErrors })
		c.known("out_errors", func(r *row) *uint64 { return r.OutErrors })
		c.known("in_drops", func(r *row) *uint64 { return r.InDrops })
		c.known("out_drops", func(r *row) *uint64 { return r.OutDrops })
		c.word("source", func(r *row) string { return r.Source })
	})
	if len(rows) == 0 {
		return nil
	}
	rows[0].in = rows[0].in[1:] // this table has no collector
	db, err := s.db(ctx)
	if err != nil {
		return err
	}
	return sendHealth(ctx, db, rows)
}
