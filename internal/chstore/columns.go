package chstore

import (
	"net/netip"
	"slices"

	"github.com/ClickHouse/ch-go/proto"
)

// columns turns rows into the columns of one insert. Each call adds one column.
type columns[R any] struct {
	rows []R
	in   proto.Input
}

func (c *columns[R]) add(name string, data proto.ColInput) {
	c.in = append(c.in, proto.InputColumn{Name: name, Data: data})
}

func values[V, R any](rows []R, get func(*R) V) []V {
	out := make([]V, len(rows))
	for i := range rows {
		out[i] = get(&rows[i])
	}
	return out
}

func (c *columns[R]) u8(name string, get func(*R) uint8) {
	c.add(name, proto.ColUInt8(values(c.rows, get)))
}
func (c *columns[R]) u16(name string, get func(*R) uint16) {
	c.add(name, proto.ColUInt16(values(c.rows, get)))
}
func (c *columns[R]) u32(name string, get func(*R) uint32) {
	c.add(name, proto.ColUInt32(values(c.rows, get)))
}
func (c *columns[R]) u64(name string, get func(*R) uint64) {
	c.add(name, proto.ColUInt64(values(c.rows, get)))
}
func (c *columns[R]) i64(name string, get func(*R) int64) {
	c.add(name, proto.ColInt64(values(c.rows, get)))
}
func (c *columns[R]) f32(name string, get func(*R) float32) {
	c.add(name, proto.ColFloat32(values(c.rows, get)))
}
func (c *columns[R]) yes(name string, get func(*R) bool) {
	c.add(name, proto.ColBool(values(c.rows, get)))
}

// time takes seconds, and ms takes milliseconds.
func (c *columns[R]) time(name string, get func(*R) uint32) {
	c.add(name, &proto.ColDateTime{Data: values(c.rows, func(r *R) proto.DateTime { return proto.DateTime(get(r)) })})
}
func (c *columns[R]) ms(name string, get func(*R) int64) {
	c.add(name, &proto.ColDateTime64{Data: values(c.rows, func(r *R) proto.DateTime64 { return proto.DateTime64(get(r)) }), Precision: 3, PrecisionSet: true})
}

// ip writes IPv4 as ::ffff:a.b.c.d, and no address as "::".
func (c *columns[R]) ip(name string, get func(*R) netip.Addr) {
	c.add(name, proto.ColIPv6(values(c.rows, func(r *R) proto.IPv6 { return proto.ToIPv6(get(r)) })))
}

func (c *columns[R]) text(name string, get func(*R) string) {
	col := new(proto.ColStr)
	for i := range c.rows {
		col.Append(get(&c.rows[i]))
	}
	c.add(name, col)
}

// word is text that repeats: LowCardinality(String).
func (c *columns[R]) word(name string, get func(*R) string) {
	col := new(proto.ColStr).LowCardinality()
	for i := range c.rows {
		col.Append(get(&c.rows[i]))
	}
	c.add(name, col)
}

func (c *columns[R]) list(name string, get func(*R) []uint32) {
	col := new(proto.ColUInt32).Array()
	for i := range c.rows {
		col.Append(get(&c.rows[i]))
	}
	c.add(name, col)
}

// known writes NULL for a value that nobody knows.
func (c *columns[R]) known(name string, get func(*R) *uint64) {
	col := new(proto.ColUInt64).Nullable()
	for i := range c.rows {
		if v := get(&c.rows[i]); v != nil {
			col.Append(proto.NewNullable(*v))
		} else {
			col.Append(proto.Null[uint64]())
		}
	}
	c.add(name, col)
}

func (c *columns[R]) collector(number uint16) {
	c.add("collector", proto.ColUInt16(slices.Repeat([]uint16{number}, len(c.rows))))
}

// origin says where the rows of a batch come from.
func (c *columns[R]) origin(collector uint16, batch uint64) {
	c.collector(collector)
	c.add("batch", proto.ColUInt64(slices.Repeat([]uint64{batch}, len(c.rows))))
}
