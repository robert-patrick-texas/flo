package chstore

import (
	"context"
	"fmt"
	"time"

	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/spread"
)

// Piece is one insert of what flo-worker counts (internal/jobs/servercount): the rows for one partition of such a table. It is stored by the same rule
// as what flod writes: each partition is stored whole or not at all.
type Piece struct {
	piece
	collector uint16
	batch     uint64
}

// ServerPieces makes them for server_5m or server_1h. batch is the last one that the rows are of: each row has it, so that every partition can say
// that it is there.
func ServerPieces(table string, rows []spread.Row[spread.Server], collector uint16, batch uint64) []Piece {
	type row = spread.Row[spread.Server]
	return counted(collector, batch, summary(table, rows, &spool.Batch{Collector: collector, Number: batch}, func(k *spread.Server) uint32 { return k.Time }, func(c *columns[row]) {
		c.u32("server", func(r *row) uint32 { return r.Key.Server })
		c.u8("direction", func(r *row) uint8 { return uint8(r.Key.Direction) })
		c.u32("site", func(r *row) uint32 { return r.Key.Site })
		c.u32("far_server", func(r *row) uint32 { return r.Key.FarServer })
		c.u32("far_site", func(r *row) uint32 { return r.Key.FarSite })
		c.u16("category", func(r *row) uint16 { return r.Key.Category })
		c.u8("initiator", func(r *row) uint8 { return uint8(r.Key.Initiator) })
	}))
}

// TunnelPieces makes them for tunnel_5m or tunnel_1h.
func TunnelPieces(table string, rows []spread.Row[spread.Tunnel], collector uint16, batch uint64) []Piece {
	type row = spread.Row[spread.Tunnel]
	return counted(collector, batch, summary(table, rows, &spool.Batch{Collector: collector, Number: batch}, func(k *spread.Tunnel) uint32 { return k.Time }, func(c *columns[row]) {
		c.u32("tunnel", func(r *row) uint32 { return r.Key.Tunnel })
		c.u8("direction", func(r *row) uint8 { return uint8(r.Key.Direction) })
		c.u8("wrap", func(r *row) uint8 { return r.Key.Wrap })
		c.u8("ip_version", func(r *row) uint8 { return r.Key.IPVersion })
	}))
}

// PairPieces makes them for host_pair_1h.
func PairPieces(table string, rows []spread.Row[spread.Pair], collector uint16, batch uint64) []Piece {
	type row = spread.Row[spread.Pair]
	return counted(collector, batch, cut(named(table), rows, func(r *row) uint32 { return r.Key.Time }, func(c *columns[row]) {
		c.origin(collector, batch)
		c.time("time", func(r *row) uint32 { return r.Key.Time })
		c.u16("category", func(r *row) uint16 { return r.Key.Category })
		c.u8("known", func(r *row) uint8 {
			if r.Key.Known {
				return 1
			}
			return 0
		})
		pairEnd(c, "client", func(k *spread.Pair) *spread.PairEnd { return &k.Client })
		pairEnd(c, "server", func(k *spread.Pair) *spread.PairEnd { return &k.Server })
		of := func(d model.Direction, amount func(*row) uint64) func(*row) uint64 {
			return func(r *row) uint64 {
				if r.Key.Direction != d {
					return 0
				}
				return amount(r)
			}
		}
		bytes, records := func(r *row) uint64 { return r.Bytes }, func(r *row) uint64 { return r.Flows }
		c.u64("sent", of(model.Out, bytes))
		c.u64("received", of(model.In, bytes))
		c.u64("sent_records", of(model.Out, records))
		c.u64("received_records", of(model.In, records))
	}))
}

func pairEnd(c *columns[spread.Row[spread.Pair]], end string, get func(*spread.Pair) *spread.PairEnd) {
	type row = spread.Row[spread.Pair]
	c.add(end, proto.ColIPv6(values(c.rows, func(r *row) proto.IPv6 { return get(&r.Key).Host })))
	c.u32(end+"_site", func(r *row) uint32 { return get(&r.Key).Site })
	c.u32(end+"_range", func(r *row) uint32 { return get(&r.Key).Range })
	c.u8(end+"_scope", func(r *row) uint8 { return uint8(get(&r.Key).Scope) })
	c.u8(end+"_class", func(r *row) uint8 { return uint8(get(&r.Key).Class) })
	c.u32(end+"_as", func(r *row) uint32 { return get(&r.Key).AS })
}

func counted(collector uint16, batch uint64, pieces []piece) []Piece {
	out := make([]Piece, len(pieces))
	for i, p := range pieces {
		out[i] = Piece{p, collector, batch}
	}
	return out
}

// Store puts the rows into their table, or into one of the same form beside it. name begins the ID of the insert: see EndQueries. With ask it
// first asks whether the partition has them already.
func (p Piece) Store(ctx context.Context, db *chpool.Pool, table, name string, ask bool) error {
	if ask {
		there, err := has(ctx, db, table, p.table.where(p.partition), p.collector, p.batch)
		if there || err != nil {
			return err
		}
	}
	return p.insert(ctx, db, table, name, p.batch)
}

// Table is the one that the rows are for.
func (p Piece) Table() string { return p.table.name }

// Begins writes down that a table which flo-worker counts has everything only from a moment on: what came before was never counted, and its flow
// records are gone. Else it would show as no traffic. It stands in removed_part, as for every other summary. A later moment that is there already
// stays, and nothing is written when there was no traffic before.
func Begins(ctx context.Context, db *chpool.Pool, table string, since time.Time) error {
	t, at := named(table), since.Unix()
	err := chdb.Exec(ctx, db, fmt.Sprintf(`INSERT INTO removed_part (table, partition, until, removed, why) SELECT '%s', %d, toDateTime(%d, 'UTC'), toDateTime(%d, 'UTC'), '%s'
		WHERE (SELECT max(until) FROM removed_part WHERE table = '%s') < toDateTime(%d, 'UTC') AND EXISTS (SELECT 1 FROM site_pair_1h WHERE time < toDateTime(%d, 'UTC'))`,
		table, t.partition(uint32(at-1)), at, at, byCount, table, at, at))
	if err != nil {
		return fmt.Errorf("flo cannot write down from when on %s is counted: %w", table, err)
	}
	return nil
}
