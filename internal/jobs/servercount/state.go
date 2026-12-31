package servercount

import (
	"context"
	"fmt"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"
)

// state is a row of server_counted: how far a collector is counted.
type state struct {
	collector     uint16
	batch, taken  uint64
	oldest, until uint32 // in seconds. until is 0 while the stored days were never counted
	servers       uint64
	version       uint64 // 0: there is no row yet
}

// states gives them all, by the number of the collector. A collector without a row has not been counted.
func states(ctx context.Context, db *chpool.Pool) (map[uint16]*state, error) {
	out := map[uint16]*state{}
	var collector proto.ColUInt16
	var batch, taken, servers, version proto.ColUInt64
	var oldest, until proto.ColUInt32
	err := db.Do(ctx, ch.Query{
		Body: "SELECT collector, batch, taken, toUnixTimestamp(oldest) AS begins, toUnixTimestamp(until) AS ends, servers, version FROM server_counted FINAL",
		Result: proto.Results{{Name: "collector", Data: &collector}, {Name: "batch", Data: &batch}, {Name: "taken", Data: &taken}, {Name: "begins", Data: &oldest},
			{Name: "ends", Data: &until}, {Name: "servers", Data: &servers}, {Name: "version", Data: &version}},
		OnResult: func(context.Context, proto.Block) error {
			for i, n := range collector {
				out[n] = &state{n, batch[i], taken[i], oldest[i], until[i], servers[i], version[i]}
			}
			return nil
		}})
	if err != nil {
		return nil, fmt.Errorf("the flow database does not say how far the servers are counted: %w", err)
	}
	return out, nil
}

// write stores the state. The caller has the lock batches.
func (c *Counter) write(ctx context.Context, db *chpool.Pool, s *state) error {
	s.version++
	err := c.batches.exec(ctx, db, fmt.Sprintf("INSERT INTO server_counted (collector, batch, taken, oldest, until, servers, version) SELECT toUInt16(%d), toUInt64(%d), toUInt64(%d), toDateTime(%d, 'UTC'), toDateTime(%d, 'UTC'), toUInt64(%d), toUInt64(%d)",
		s.collector, s.batch, s.taken, s.oldest, s.until, s.servers, s.version))
	if err != nil {
		return fmt.Errorf("flo cannot write down how far the servers are counted: %w", err)
	}
	return nil
}

// countedBy notes by which servers a collector is counted from now on, and says whether that is new. When the stored days were counted by others, they must be counted again,
// also when the change is taken back before that: some of the traffic is counted by the new ones then.
func (s *state) countedBy(by *rule) bool {
	if s.servers == by.mark || s.servers == 0 {
		return false
	}
	s.servers = 0
	return true
}
