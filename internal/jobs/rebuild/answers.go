package rebuild

import (
	"context"
	"fmt"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// unanswered adds the minutes in which a router left out all that the Internet answers, by the rule of flod: counting.NoAnswers. The records of ten
// minutes more on both sides are read, and what is not over yet shows nothing.
func (w *work) unanswered(ctx context.Context, begin, end time.Time, missed *minutesOf) error {
	var lines []*model.Interface
	var routers []uint32
	for _, x := range w.leaving() {
		if x.Role.Entry() {
			lines, routers = append(lines, x), append(routers, x.Router)
		}
	}
	if len(lines) == 0 {
		return nil
	}
	var router, minute proto.ColUInt32
	var sent, left proto.ColUInt64
	type amounts struct{ sent, left uint64 }
	of := map[uint32]map[int64]amounts{}
	const span = counting.AnswerTime * time.Minute
	from, to := begin.Add(-span), model.Earlier(end.Add(span), time.Now().Truncate(time.Minute))
	err := w.flows.Do(ctx, ch.Query{Body: fmt.Sprintf(`SELECT router, toUInt32(intDiv(toUnixTimestamp64Milli(received), 60000)) AS minute, countIf(leaving = 0 AND out_if != 0 AND NOT %s AND %s) AS sent, countIf(leaving = 1) AS gone
		FROM flow WHERE time >= %d AND time < %d AND received >= %d AND received < %d AND router IN (%s) GROUP BY router, minute`,
		counting.Multicast, counting.At("out_if", lines...), from.Add(-hour).Unix(), to.Add(hour).Unix(), from.Unix(), to.Unix(), listed(routers)), Settings: long,
		Result: proto.Results{{Name: "router", Data: &router}, {Name: "minute", Data: &minute}, {Name: "sent", Data: &sent}, {Name: "gone", Data: &left}}, OnResult: func(context.Context, proto.Block) error {
			for i := range router.Rows() {
				if of[router[i]] == nil {
					of[router[i]] = map[int64]amounts{}
				}
				of[router[i]][int64(minute[i])] = amounts{sent[i], left[i]}
			}
			return nil
		}})
	if err != nil {
		return err
	}
	for id, minutes := range of {
		for m := range counting.Unanswered(from.Unix()/60, to.Unix()/60-1, func(m int64) (uint64, uint64) { return minutes[m].sent, minutes[m].left }) {
			if at := m * 60; at >= begin.Unix() && at < end.Unix() {
				missed.add(id, uint32(at))
			}
		}
	}
	return nil
}

// leftWithoutRole is the condition of a record that a router made as traffic left, where nobody has given a role to the interface that it came in by.
// Such a record has the mark extra. But where the settings ask for some records of leaving traffic, nobody knows whether this one should count.
func (w *work) leftWithoutRole() string {
	var routers []uint32
	for _, x := range w.leaving() {
		routers = append(routers, x.Router)
	}
	if len(routers) == 0 {
		return "false"
	}
	return fmt.Sprintf("leaving = 1 AND router IN (%s) AND NOT %s AND NOT %s", listed(routers), counting.Multicast, model.ImpossibleSQL)
}
