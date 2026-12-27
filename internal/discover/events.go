package discover

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Events gives the routers whose flows showed, in a period, that their interfaces may have other numbers, each with the
// newest such moment.
type Events func(ctx context.Context, from, to time.Time) (map[int64]time.Time, error)

// FlowEvents reads the events that flod wrote to the flow database. open gives the connections, and may fail while it is away.
func FlowEvents(open func(context.Context) (*chpool.Pool, error)) Events {
	return func(ctx context.Context, from, to time.Time) (map[int64]time.Time, error) {
		db, err := open(ctx)
		if err != nil {
			return nil, err
		}
		out := map[int64]time.Time{}
		var router, at proto.ColUInt32
		moment := func(name string, t time.Time) proto.Parameter {
			return proto.Parameter{Key: name, Value: "'" + strconv.FormatInt(t.Unix(), 10) + "'"}
		}
		err = db.Do(ctx, ch.Query{
			Body: `SELECT router, toUnixTimestamp(max(time)) AS at FROM router_event
				WHERE time > toDateTime({from:UInt32}) AND time <= toDateTime({to:UInt32}) AND kind IN ('` + string(model.EventRestart) + `', '` + string(model.EventNewIndex) + `') GROUP BY router`,
			Parameters: []proto.Parameter{moment("from", from), moment("to", to)},
			Result:     proto.Results{{Name: "router", Data: &router}, {Name: "at", Data: &at}},
			OnResult: func(context.Context, proto.Block) error {
				for i := range router.Rows() {
					out[int64(router.Row(i))] = time.Unix(int64(at.Row(i)), 0)
				}
				return nil
			}})
		if err != nil {
			return nil, fmt.Errorf("the events of the routers cannot be read: %w", err)
		}
		return out, nil
	}
}
