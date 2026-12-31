package rebuild

import (
	"context"
	"fmt"
	"time"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// half gives the time whose totals follow the records of a day. That is more when an earlier rebuild left the day half corrected.
func (w *work) half(ctx context.Context, d span) (begin, end time.Time, err error) {
	begin, end = d.from.Truncate(hour), d.to.Add(2*hour-time.Second).Truncate(hour)
	left, err := chdb.Numbers(ctx, w.flows, fmt.Sprintf("SELECT toUInt32(arrayJoin([begin, end])) AS n FROM half_day WHERE day = %d ORDER BY n", d.partition))
	if err == nil && len(left) > 0 {
		begin, end = model.Earlier(begin, time.Unix(int64(left[0]), 0).UTC()), model.Later(end, time.Unix(int64(left[len(left)-1]), 0).UTC())
		w.sums, w.coverage = true, true
	}
	return model.Later(begin, d.least), end, err
}

// Again begins each correction once more that a loss of the flow database undid: flod sent flows again then, as they were on their arrival.
func (r *Rebuilder) Again(ctx context.Context) error {
	s, err := r.o.Collector.Status(ctx)
	if err != nil || s.Spool.Again == nil {
		return err
	}
	_, err = r.o.DB.Exec(ctx, `UPDATE job SET state = 'waiting', run_at = now(), attempts = 0, started_at = NULL, ended_at = NULL, result = NULL, kept = '{}'
		WHERE kind = $1 AND state = 'done' AND started_at < $2 AND ended_at > $3 AND (input->>'to')::timestamptz > $3::timestamptz - $4::interval`, Kind, s.Spool.Again.At, s.Spool.Again.From, late)
	return err
}
