package rebuild

import (
	"context"
	"fmt"
	"io"
	"net/netip"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"
)

// block is some records, as columns. A column that nobody names here passes through as it came: also one of a later release.
type block struct {
	rows int
	cols map[string]proto.Column
}

func (b *block) u8(name string) []uint8   { return *b.cols[name].(*proto.ColUInt8) }
func (b *block) u16(name string) []uint16 { return *b.cols[name].(*proto.ColUInt16) }
func (b *block) u32(name string) []uint32 { return *b.cols[name].(*proto.ColUInt32) }
func (b *block) i64(name string) []int64  { return *b.cols[name].(*proto.ColInt64) }
func (b *block) ms(name string) []proto.DateTime64 {
	return b.cols[name].(*proto.ColDateTime64).Data
}
func (b *block) address(name string, i int) netip.Addr {
	return (*b.cols[name].(*proto.ColIPv6))[i].ToIP()
}
func (b *block) tags() *proto.ColArr[uint32] { return b.cols["tags"].(*proto.ColArr[uint32]) }

// quiet lets everything else in the flow database go first: the collector, and the questions of people.
var quiet = []ch.Setting{ch.SettingInt("priority", 10), ch.SettingInt("max_bytes_before_external_group_by", 4<<30), ch.SettingInt("max_bytes_before_external_sort", 4<<30)}

const (
	blockRows = 200_000
	used      = `time, router, start, end, exported, clock_shift, src_addr, dst_addr, src_port, dst_port, ip_version, protocol, dscp, vrf, next_hop, in_if, out_if, in_role, mark, category, rule, router_app, tags,
		src_range, dst_range, src_site, dst_site, src_scope, dst_scope, src_class, dst_class, src_as, dst_as`
)

// read takes the records of a day, changes those of the period, and writes all of them to the table to. nil: it only counts, and reads
// only the records that may change.
func (w *work) read(ctx context.Context, d span, where string, to *string) (read, changed uint64, err error) {
	mine := fmt.Sprintf("time >= %d AND time < %d AND (%s)", d.from.Unix(), d.to.Unix(), w.where)
	sql := fmt.Sprintf("SELECT * FROM flow WHERE toYYYYMMDD(time) = %d AND (%s) AND NOT (%s)", d.partition, where, mine)
	if to != nil { // what stays as it is never leaves the database
		if err := w.flows.Do(ctx, ch.Query{Body: "INSERT INTO " + *to + " " + sql, Settings: quiet}); err != nil {
			return 0, 0, fmt.Errorf("the records of a day cannot be copied: %w", err)
		}
	}
	columns := used
	if to != nil {
		columns = "*"
	}
	sql = fmt.Sprintf("SELECT %s FROM flow WHERE toYYYYMMDD(time) = %d AND (%s) AND %s", columns, d.partition, where, mine)
	err = w.pipe(ctx, sql, to, func(b *block) {
		read += uint64(b.rows)
		changed += uint64(w.change(b))
	})
	return read, changed, err
}

// pipe gives each block of a query to a function, and then sends it on into a table. The two connections use the same columns, one after
// the other: so a block is in memory once.
func (w *work) pipe(ctx context.Context, sql string, to *string, each func(*block)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var cols proto.Results
	next, sent, ended := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	writes := false
	write := func() {
		in := make(proto.Input, len(cols))
		for i, c := range cols {
			in[i] = proto.InputColumn{Name: c.Name, Data: c.Data.(proto.ColInput)}
		}
		ended <- w.flows.Do(ctx, ch.Query{Body: in.Into(*to), Input: in, OnInput: func(ctx context.Context) error {
			select {
			case sent <- struct{}{}: // the block before is on its way
			case <-ctx.Done():
				return ctx.Err()
			}
			select {
			case _, more := <-next:
				if more {
					return nil
				}
				for _, c := range in {
					c.Data.(proto.Column).Reset()
				}
				return io.EOF
			case <-ctx.Done():
				return ctx.Err()
			}
		}})
	}
	err := w.flows.Do(ctx, ch.Query{Body: sql, Result: cols.Auto(), Settings: append([]ch.Setting{ch.SettingInt("max_block_size", blockRows), ch.SettingInt("preferred_block_size_bytes", 0)}, quiet...),
		OnResult: func(ctx context.Context, _ proto.Block) error {
			b := &block{rows: cols.Rows(), cols: make(map[string]proto.Column, len(cols))}
			if b.rows == 0 {
				return nil
			}
			for _, c := range cols {
				b.cols[c.Name] = c.Data.(proto.Column)
			}
			if each(b); to == nil {
				return nil
			}
			if !writes {
				writes = true
				go write()
			} else {
				select {
				case next <- struct{}{}:
				case err := <-ended:
					ended <- err
					return fmt.Errorf("the records cannot be written: %w", err)
				}
			}
			select {
			case <-sent:
				return nil
			case err := <-ended:
				ended <- err
				return fmt.Errorf("the records cannot be written: %w", err)
			}
		}})
	if !writes {
		return err
	}
	if err != nil {
		cancel()
		<-ended
		return err
	}
	close(next)
	if err := <-ended; err != nil {
		return fmt.Errorf("the records cannot be written: %w", err)
	}
	return nil
}
