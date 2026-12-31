package chstore

import (
	"context"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/spread"
)

// ServerPiece is one insert of the traffic by server: the rows for one partition of server_5m or server_1h. flo-worker makes them and stores them
// (internal/jobs/servercount), by the same rule as flod does its own: each partition is stored whole or not at all.
type ServerPiece struct {
	piece
	collector uint16
	batch     uint64
}

// ServerPieces makes them for one table. batch is the last one that the rows are of: each row has it, so that every partition can say that it
// is there.
func ServerPieces(table string, rows []spread.Row[spread.Server], collector uint16, batch uint64) (out []ServerPiece) {
	type row = spread.Row[spread.Server]
	for _, p := range summary(table, rows, &spool.Batch{Collector: collector, Number: batch}, func(k *spread.Server) uint32 { return k.Time }, func(c *columns[row]) {
		c.u32("server", func(r *row) uint32 { return r.Key.Server })
		c.u8("direction", func(r *row) uint8 { return uint8(r.Key.Direction) })
		c.u32("site", func(r *row) uint32 { return r.Key.Site })
		c.u32("far_server", func(r *row) uint32 { return r.Key.FarServer })
		c.u32("far_site", func(r *row) uint32 { return r.Key.FarSite })
		c.u16("category", func(r *row) uint16 { return r.Key.Category })
		c.u8("initiator", func(r *row) uint8 { return uint8(r.Key.Initiator) })
	}) {
		out = append(out, ServerPiece{p, collector, batch})
	}
	return out
}

// Store puts the rows into their table, or into one of the same form beside it. name begins the ID of the insert: see EndQueries. With ask it
// first asks whether the partition has them already.
func (p ServerPiece) Store(ctx context.Context, db *chpool.Pool, table, name string, ask bool) error {
	if ask {
		there, err := has(ctx, db, table, p.table.where(p.partition), p.collector, p.batch)
		if there || err != nil {
			return err
		}
	}
	return p.insert(ctx, db, table, name, p.batch)
}

// Table is the one that the rows are for.
func (p ServerPiece) Table() string { return p.table.name }
