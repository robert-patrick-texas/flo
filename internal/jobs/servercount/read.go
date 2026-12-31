package servercount

import (
	"context"
	"fmt"
	"net/netip"
	"runtime"
	"sync"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spread"
)

// readers is how many goroutines look for servers.
const readers = 8

// records is a block of flow records, as columns.
type records struct {
	protocol, initiator proto.ColUInt8
	src, dst            proto.ColIPv6
	srcPort, dstPort    proto.ColUInt16
	srcSite, dstSite    proto.ColUInt32
	category            proto.ColUInt16
	bytes, packets      proto.ColUInt64
	from, to            proto.ColInt64
}

const columns = "protocol, initiator, src_addr, dst_addr, src_port, dst_port, src_site, dst_site, category, bytes, packets, from_ms AS since, to_ms AS til"

func (r *records) results() proto.Results {
	return proto.Results{{Name: "protocol", Data: &r.protocol}, {Name: "initiator", Data: &r.initiator}, {Name: "src_addr", Data: &r.src}, {Name: "dst_addr", Data: &r.dst},
		{Name: "src_port", Data: &r.srcPort}, {Name: "dst_port", Data: &r.dstPort}, {Name: "src_site", Data: &r.srcSite}, {Name: "dst_site", Data: &r.dstSite},
		{Name: "category", Data: &r.category}, {Name: "bytes", Data: &r.bytes}, {Name: "packets", Data: &r.packets}, {Name: "since", Data: &r.from}, {Name: "til", Data: &r.to}}
}

func (r *records) addTo(sum *spread.Servers, by *rule) {
	for i := range r.bytes {
		at, protocol := r.from[i], r.protocol[i]
		sum.Add(at, r.to[i], model.Amount{Bytes: r.bytes[i], Packets: r.packets[i], Flows: 1}, spread.Ends{
			SrcServer: by.Find(netip.AddrFrom16(r.src[i]), protocol, r.srcPort[i], at), DstServer: by.Find(netip.AddrFrom16(r.dst[i]), protocol, r.dstPort[i], at),
			SrcSite: r.srcSite[i], DstSite: r.dstSite[i], Category: r.category[i], Initiator: model.Initiator(r.initiator[i])})
	}
}

// read adds up the counted records that a condition holds for: it has numbers only. Each goroutine has a sum of its own, and gives it to full when it
// has many rows and at the end. So a day never has to fit into the memory. full nil: they all come back.
func read(ctx context.Context, db *chpool.Pool, by *rule, where string, begin, end int64, full func(*spread.Servers) error) ([]*spread.Servers, error) {
	if by.none {
		return nil, nil
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	blocks := make(chan records)
	sums := make([]*spread.Servers, min(readers, runtime.GOMAXPROCS(0)))
	var all sync.WaitGroup
	for i := range sums {
		sums[i] = spread.NewServers(begin, end)
		give := func() {
			if err := full(sums[i]); err != nil {
				cancel(err)
			}
			sums[i] = spread.NewServers(begin, end)
		}
		all.Go(func() {
			for r := range blocks {
				if ctx.Err() != nil {
					continue
				}
				if r.addTo(sums[i], by); full != nil && sums[i].Len() >= fullRows {
					give()
				}
			}
			if full != nil && ctx.Err() == nil {
				give()
			}
		})
	}
	var next records
	err := db.Do(ctx, ch.Query{Body: fmt.Sprintf("SELECT %s FROM flow WHERE mark = %d AND %s", columns, model.Counted, where), Settings: quiet,
		Result: next.results(), OnResult: func(ctx context.Context, _ proto.Block) error {
			if len(next.bytes) == 0 {
				return nil
			}
			select {
			case blocks <- next:
			case <-ctx.Done():
				return ctx.Err()
			}
			next = records{} // the goroutine has these columns now, and the next block gets new ones
			return nil
		}})
	if err != nil {
		cancel(err)
	}
	close(blocks)
	all.Wait()
	if err = context.Cause(ctx); err != nil {
		return nil, fmt.Errorf("the flow records cannot be counted by server: %w", err)
	}
	return sums, nil
}

// fullRows is how many rows one goroutine keeps before it gives them away.
const fullRows = 500_000
