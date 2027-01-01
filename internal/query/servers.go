package query

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// ServersReached counts, for each enterprise server, the Internet clients that began a connection to an entry of it that is not public and got
// through, in the past day (docs/DECISIONS.md, D-76). A partner of the class extranet is none. A server that nobody reached has 0, and one that is not counted yet is not there. nil: not
// known, because nothing is counted, the count is behind, the servers changed and are not counted again yet, or the flow database cannot answer.
// The list of servers, the page of one and the alert rules take it from here.
func (q *Querier) ServersReached(ctx context.Context, v model.Viewer) (map[uint32]int64, error) {
	r, err := q.roster(ctx)
	if err != nil {
		return nil, err
	}
	var out map[uint32]int64
	err = q.gated(ctx, v, 0, func(ctx context.Context) (err error) { out, err = q.serversReached(ctx, r); return err })
	if p, ok := errors.AsType[apitypes.Problem](err); ok {
		slog.WarnContext(ctx, "flo does not know which servers the Internet reached", "reason", p.Title)
		return nil, nil
	}
	return out, err
}

func (q *Querier) serversReached(ctx context.Context, r *roster) (map[uint32]int64, error) {
	c, err := q.countsOf(ctx, serverRows, r.mark())
	if err != nil || !c.begun() || c.behind() || c.stale {
		return nil, err
	}
	out := map[uint32]int64{}
	for i := range r.list {
		if !r.list[i].CountedSince.IsZero() {
			out[r.list[i].Number] = 0
		}
	}
	// The day ends where the counting ends. So nothing in it is missing, and who asks in the next minutes gets the same answer.
	past := span{c.tableEnd() - day, c.tableEnd()}
	busy, err := q.fromOutside(ctx, past)
	if err != nil {
		return nil, err
	}
	var some []aim
	n := 0
	for _, id := range busy {
		if _, counted := out[id]; !counted {
			continue
		}
		x, size := aim{n: id, from: past.from, to: past.to}, 0
		for _, p := range r.all()[id] {
			if !p.Public { // these hold exactly what no public entry takes
				x.pieces, size = append(x.pieces, p), size+conditionsOf(&p)
			}
		}
		if size > maxPieces {
			delete(out, id)
			continue
		}
		if n+size > maxPieces {
			if err := q.clientsOf(ctx, past, some, out); err != nil {
				return nil, err
			}
			some, n = nil, 0
		}
		some, n = append(some, x), n+size
	}
	return out, q.clientsOf(ctx, past, some, out)
}

// fromOutside gives the servers to which somebody outside began a connection. Most days nearly all of these are public, so the records are read
// for a few servers, or for none.
func (q *Querier) fromOutside(ctx context.Context, x span) (out []uint32, err error) {
	a := &args{}
	var id proto.ColUInt32
	err = q.ask(ctx, "SELECT DISTINCT server FROM server_5m WHERE time >= "+a.seconds(x.from/1000)+" AND time < "+a.seconds(x.to/1000)+" AND far_site = "+itoa(model.SiteOutside)+
		" AND (direction = 1 AND initiator = 1 OR direction = 2 AND initiator = 2) ORDER BY server", a, proto.Results{{Name: "server", Data: &id}}, func(rows int) error {
		for i := range rows {
			out = append(out, id.Row(i))
		}
		return nil
	})
	return out, err
}

// clientsOf counts the clients of some servers in the records that count: those from inside the firewall. A connection of which nobody knows who began
// it is none.
func (q *Querier) clientsOf(ctx context.Context, x span, some []aim, out map[uint32]int64) error {
	a := &args{}
	parts := aimed(a, x, some, "mark = 1", true, "1 AS one")
	if len(parts) == 0 {
		return nil
	}
	var id proto.ColUInt32
	var n proto.ColUInt64
	return q.ask(ctx, "SELECT n, uniqExact(client) AS clients FROM ("+strings.Join(parts, " UNION ALL ")+") GROUP BY n", a, proto.Results{{Name: "n", Data: &id}, {Name: "clients", Data: &n}}, func(rows int) error {
		for i := range rows {
			out[id.Row(i)] = int64(n.Row(i))
		}
		return nil
	})
}
