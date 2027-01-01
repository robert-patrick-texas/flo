package migrate_test

import (
	"fmt"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// The table flow repeats model.Record.Span and Sent in SQL. They must never differ.
func TestSpanIsTheSameInGoAndSQL(t *testing.T) {
	t.Parallel()
	pool := testdb.ClickHouse(t)
	const at = 1_798_279_200_000 // 2026-12-26 10:00:00 UTC
	for i, r := range []model.Record{
		{Start: at, End: at + 60_000},
		{Start: at, End: at},                               // one packet
		{Start: at + 5_000, End: at},                       // the end before the start
		{Start: at - 7_200_000, End: at},                   // two hours
		{Start: at, End: at + 60_000, ClockShift: -90_500}, // a router whose clock is ahead
		{Start: at - 7_200_000, End: at, ClockShift: 3_600_123},
		{Start: 0, End: 1_000, ClockShift: at},                       // a router that starts at 1970
		{Exported: at - 45_000, Clock: 45_300, Received: at + 5_000}, // late
		{Exported: at - 45_000, Clock: 45_300, Received: at + 200},
	} {
		from, to := r.Span()
		insert := fmt.Sprintf("INSERT INTO flow (time, router, start, end, clock_shift, exported, received, clock) SELECT fromUnixTimestamp64Milli(toInt64(%d)), %d, fromUnixTimestamp64Milli(toInt64(%d)), fromUnixTimestamp64Milli(toInt64(%d)), %d, fromUnixTimestamp64Milli(toInt64(%d)), fromUnixTimestamp64Milli(toInt64(%d)), %d",
			from, i, r.Start, r.End, r.ClockShift, r.Exported, r.Received, r.Clock)
		if err := chdb.Exec(t.Context(), pool, insert); err != nil {
			t.Fatal(err)
		}
		for column, want := range map[string]int64{"from_ms": from, "to_ms": to, "sent_ms": r.Sent()} {
			got, err := chdb.Number(t.Context(), pool, fmt.Sprintf("SELECT toUInt64(%s) AS n FROM flow WHERE router = %d", column, i))
			if err != nil || int64(got) != want {
				t.Errorf("record %d, %s: SQL says %d and Go says %d (%v)", i, column, got, want, err)
			}
		}
	}
}
