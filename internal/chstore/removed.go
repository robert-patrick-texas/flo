package chstore

import (
	"context"
	"fmt"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"
)

// Why a part went, in the table removed_part.
const (
	byLimit  = "limit"
	byPerson = "person"
	byShare  = "share" // Host pairs took more than retention.pair_percent. That is no fault, and no page warns of it
	byAge    = "age"   // Host pairs older than retention.pair_days: see dropOld. No other table writes that down
	byCount  = "count" // nothing went: flo-worker never counted the time before that moment. See Begins
)

// olderDays takes over the days that a version without removed_part removed, each one once: before the update, and after one that failed.
const olderDays = "INSERT INTO removed_part SELECT 'flow', toYYYYMMDD(day), toDateTime(day + 1, 'UTC'), removed, '" + byLimit + "' FROM removed_day WHERE toYYYYMMDD(day) NOT IN (SELECT partition FROM removed_part WHERE table = 'flow')"

// removed is what went before its time, from the table removed_part.
type removed struct {
	parts map[string]map[uint32]bool // the whole ones: one that forgetFuture has cut gets rows again, and they stay
	last  time.Time                  // when the last part went because of a limit. A clock that was ahead does not count
}

func (s *Store) removedParts(ctx context.Context, db *chpool.Pool) (removed, error) {
	out := removed{parts: map[string]map[uint32]bool{}}
	var names, why proto.ColStr
	var partition, until, at proto.ColUInt32
	err := db.Do(ctx, ch.Query{
		Body:   "SELECT CAST(table, 'String') AS name, partition AS number, toUnixTimestamp(until) AS end, toUnixTimestamp(removed) AS at, CAST(why, 'String') AS reason FROM removed_part",
		Result: proto.Results{{Name: "name", Data: &names}, {Name: "number", Data: &partition}, {Name: "end", Data: &until}, {Name: "at", Data: &at}, {Name: "reason", Data: &why}},
		OnResult: func(context.Context, proto.Block) error {
			for i := range names.Rows() {
				name, p := names.Row(i), partition.Row(i)
				if out.parts[name] == nil {
					out.parts[name] = map[uint32]bool{}
				}
				if whole := (table{day: p > 999_999}); int64(until.Row(i)) >= whole.end(p).Unix() {
					out.parts[name][p] = true
				}
				if at := time.Unix(int64(at.Row(i)), 0); why.Row(i) == byLimit && at.After(out.last) && !at.After(s.o.Clock.Now().Add(ahead)) {
					out.last = at
				}
			}
			return nil
		}})
	if err != nil {
		return out, fmt.Errorf("the flow database does not list what went early: %w", err)
	}
	return out, nil
}

// take removes a part before its time. It is written down first: from then on nobody takes what is left of it, or what comes late, for the
// whole. When flo stops between the two, the next clean-up removes it.
func (s *Store) take(ctx context.Context, db *chpool.Pool, gone removed, t table, partition uint32, why string) error {
	table, reason := new(proto.ColStr).LowCardinality(), new(proto.ColStr).LowCardinality()
	table.Append(t.name)
	reason.Append(why)
	var until, now proto.ColDateTime
	until.Append(t.end(partition))
	now.Append(s.o.Clock.Now())
	in := proto.Input{{Name: "table", Data: table}, {Name: "partition", Data: proto.ColUInt32{partition}}, {Name: "until", Data: &until}, {Name: "removed", Data: &now}, {Name: "why", Data: reason}}
	return s.makeRoom(ctx, db, func() error {
		if !gone.parts[t.name][partition] {
			if err := db.Do(ctx, ch.Query{Body: in.Into("removed_part"), Input: in}); err != nil {
				return fmt.Errorf("flo cannot write down which part of %s it removes: %w", t.name, err)
			}
		}
		return drop(ctx, db, t.name, partition)
	})
}

// drop removes one partition. Both names come from this package and from the database, and not from a person.
func drop(ctx context.Context, db *chpool.Pool, table string, partition uint32) error {
	err := db.Do(ctx, ch.Query{Body: fmt.Sprintf("ALTER TABLE %s DROP PARTITION %d", table, partition),
		Settings: []ch.Setting{ch.SettingInt("max_partition_size_to_drop", 0)}}) // else ClickHouse refuses above 50 GB: a day at full load is larger
	if err != nil {
		return fmt.Errorf("the partition %d of %s cannot be removed: %w", partition, table, err)
	}
	return nil
}
