package chstore

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/spool"
)

// healthTables have a partition for each month. router_state and router_interface have none: they hold the newest row only.
var healthTables = []string{"router_1m", "coverage_1m", "collector_1m", "sender_1m", "router_event", "interface_counter"}

// earlyEvery is the time between two days that go before their time. ClickHouse keeps the files of a removed partition
// for 8 minutes, so the disk shows only then what the last one gave back.
const earlyEvery = 10 * time.Minute

// Tidy removes each partition whose last day is too old. When the disk is too full, the oldest day of flow records goes
// too, one day at a time, and never the newest one. See spool.Database.
func (s *Store) Tidy(ctx context.Context) (disk spool.Disk, err error) {
	db, err := s.db(ctx)
	if err != nil {
		return disk, err
	}
	keep, now := s.o.Keep(), s.o.Clock.Now()
	parts, err := partitions(ctx, db)
	if err != nil {
		return disk, err
	}
	all := slices.Clone(tables)
	for _, name := range healthTables {
		all = append(all, table{name, false, healthDays})
	}
	var days []uint32 // of flow records that stay
	for _, t := range all {
		for _, p := range parts[t.name] {
			if t.end(p).AddDate(0, 0, t.days(keep)).After(now) {
				if t.name == "flow" {
					days = append(days, p)
				}
				continue
			}
			if err := drop(ctx, db, t.name, p); err != nil {
				return disk, err
			}
		}
	}
	if disk.Used, disk.All, err = s.disk(ctx, db); err != nil || disk.All == 0 {
		return disk, err
	}
	percent := int(disk.Used * 100 / disk.All)
	if percent <= keep.DiskPercent || len(days) < 2 || time.Since(s.early) < earlyEvery {
		return disk, nil
	}
	oldest := slices.Min(days)
	if err := drop(ctx, db, "flow", oldest); err != nil {
		return disk, err
	}
	s.early = time.Now()
	disk.Early = []string{fmt.Sprintf("The disk of the flow database was %d%% full, and retention.disk_percent is %d. So flo removed the flow records of %s before their time. The summaries stay.",
		percent, keep.DiskPercent, named("flow").end(oldest).AddDate(0, 0, -1).Format(time.DateOnly))}
	return disk, nil
}

// end is the first moment after a partition.
func (t table) end(partition uint32) time.Time {
	if t.day {
		return time.Date(int(partition/10_000), time.Month(partition/100%100), int(partition%100)+1, 0, 0, 0, 0, time.UTC)
	}
	return time.Date(int(partition/100), time.Month(partition%100)+1, 1, 0, 0, 0, 0, time.UTC)
}

// partitions gives the partitions of every table that has rows.
func partitions(ctx context.Context, db *chpool.Pool) (map[string][]uint32, error) {
	out := map[string][]uint32{}
	var name proto.ColStr
	var partition proto.ColUInt32
	err := db.Do(ctx, ch.Query{
		Body:   "SELECT DISTINCT table, toUInt32OrZero(partition) AS number FROM system.parts WHERE database = currentDatabase() AND active AND partition != 'tuple()'",
		Result: proto.Results{{Name: "table", Data: &name}, {Name: "number", Data: &partition}},
		OnResult: func(context.Context, proto.Block) error {
			for i := range name.Rows() {
				out[name.Row(i)] = append(out[name.Row(i)], partition.Row(i))
			}
			return nil
		}})
	if err != nil {
		return nil, fmt.Errorf("the flow database does not list its partitions: %w", err)
	}
	return out, nil
}

// drop removes one partition. Both names come from this package and from the database, and not from a person.
func drop(ctx context.Context, db *chpool.Pool, table string, partition uint32) error {
	if err := chdb.Exec(ctx, db, fmt.Sprintf("ALTER TABLE %s DROP PARTITION %d", table, partition)); err != nil {
		return fmt.Errorf("the partition %d of %s cannot be removed: %w", partition, table, err)
	}
	return nil
}

// disk gives the disk that holds the flows, in bytes.
func (s *Store) disk(ctx context.Context, db *chpool.Pool) (used, all uint64, err error) {
	const of = " AS n FROM system.disks WHERE name = 'default'"
	if all, err = chdb.Number(ctx, db, "SELECT total_space"+of); err != nil {
		return 0, 0, err
	}
	free, err := chdb.Number(ctx, db, "SELECT free_space"+of)
	return all - min(free, all), all, err
}
