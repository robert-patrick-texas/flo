package chstore

import (
	"context"
	"errors"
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

const (
	// earlyEvery is the time between two days that go before their time. A query that still reads the last one keeps its
	// files on the disk until it ends. It counts from the table removed_day, so a start of flod does not end the pause.
	earlyEvery = 10 * time.Minute
	// leastShare is the percentage of the used space that the flow records take at least, or else no day goes early: then
	// something else fills the disk, and all history would go for nothing.
	leastShare = 10
	// ahead is how far the clock of a server may go wrong and come right by itself.
	ahead = 10 * time.Minute
)

// Tidy removes each partition whose last day is too old, by a clock that it can trust. When the disk is too full, the
// oldest day of flow records goes too, one day at a time, and never the newest one. A partition that cannot be removed does
// not stop the others. See spool.Database.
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
	removed, last, err := removedDays(ctx, db)
	if err != nil {
		return disk, err
	}
	errs := []error{forgetFuture(ctx, db, now)}
	all := slices.Clone(tables)
	for _, name := range healthTables {
		all = append(all, table{name, false, healthDays})
	}
	var days []uint32 // of flow records that stay
	sure, spared := clockIsSure(now, parts["flow"], removed), false
	for _, t := range all {
		for _, p := range parts[t.name] {
			flow, old := t.name == "flow", !t.end(p).AddDate(0, 0, t.days(keep)).After(now)
			spared = spared || (old && !sure)
			switch {
			case old && sure, flow && removed[p]: // late records of a day that is gone
				errs = append(errs, s.makeRoom(ctx, db, func() error { return drop(ctx, db, t.name, p) }))
			case flow:
				days = append(days, p)
			}
		}
	}
	if spared {
		disk.Notes = append(disk.Notes, fmt.Sprintf("There are no flow records of the two days before %s: no router sent any, or the clock of this server may be wrong. "+
			"flo removes no old data until there are, also when it is older than the options retention.* say. If the date is wrong, look at the time service (NTP).", now.Format(time.DateOnly)))
	}
	damaged, err := damagedParts(ctx, db)
	disk.Notes, errs = append(disk.Notes, damaged...), append(errs, err)
	if disk.Used, disk.All, err = s.disk(ctx, db); err != nil || disk.All == 0 {
		return disk, errors.Join(append(errs, err)...)
	}
	percent := disk.Used * 100 / disk.All
	if percent <= uint64(keep.DiskPercent) {
		errs = append(errs, s.keepReserve(ctx, db))
	} else if len(days) > 1 && now.Sub(last).Abs() >= earlyEvery {
		note, err := s.dropEarly(ctx, db, slices.Min(days), percent, disk.Used)
		errs = append(errs, err)
		if note != "" {
			disk.Notes = append(disk.Notes, note)
		}
	}
	return disk, errors.Join(errs...)
}

// forgetFuture removes what a clock that was ahead said of the routers: it would win over every later row. flod writes the state
// of a router again within minutes, and the names of its interfaces when the router sends them.
func forgetFuture(ctx context.Context, db *chpool.Pool, now time.Time) error {
	var errs []error
	for _, name := range []string{"router_state", "router_interface"} {
		from := fmt.Sprintf(" FROM %s WHERE time > toDateTime(%d)", name, now.Add(ahead).Unix())
		n, err := chdb.Number(ctx, db, "SELECT count() AS n"+from)
		if err == nil && n > 0 {
			err = db.Do(ctx, ch.Query{Body: "DELETE" + from})
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("the rows of %s with a time that is still to come cannot be removed: %w", name, err))
		}
	}
	return errors.Join(errs...)
}

// dropEarly removes a day of flow records before its time, and gives the words for it. The day is written down first:
// from then on nobody takes what is left of it for a whole day.
func (s *Store) dropEarly(ctx context.Context, db *chpool.Pool, day uint32, percent, used uint64) (note string, err error) {
	size, err := chdb.Number(ctx, db, "SELECT sum(bytes_on_disk) AS n FROM system.parts WHERE database = currentDatabase() AND active AND table = 'flow'")
	if err != nil {
		return "", err
	}
	limit := s.o.Keep().DiskPercent
	if size*100 < used*s.least {
		return fmt.Sprintf("The disk of the flow database is fuller than retention.disk_percent (%d%%), and flow records take less than %d%% of what is used. "+
			"So flo removes none of them early. Make space on that disk, or give flo one of its own.", limit, s.least), nil
	}
	at := named("flow").end(day).AddDate(0, 0, -1)
	var date proto.ColDate
	date.Append(at)
	var removed proto.ColDateTime
	removed.Append(s.o.Clock.Now())
	in := proto.Input{{Name: "day", Data: &date}, {Name: "removed", Data: &removed}, {Name: "disk_percent", Data: proto.ColUInt8{uint8(percent)}}}
	err = s.makeRoom(ctx, db, func() error {
		if err := db.Do(ctx, ch.Query{Body: in.Into("removed_day"), Input: in}); err != nil {
			return fmt.Errorf("flo cannot write down which day it removes: %w", err)
		}
		return drop(ctx, db, "flow", day)
	})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("The disk of the flow database was %d%% full, and retention.disk_percent is %d. So flo removed the flow records of %s before their time. The summaries stay.",
		percent, limit, at.Format(time.DateOnly)), nil
}

// clockIsSure says whether there are flow records of both days before today, or were until the disk was too full. By a clock that
// is far ahead all data would be too old: so nothing goes by its age before flod has collected for a day at that time. The price:
// old data also stays when the routers stop sending for good. docs/design/data-model.md says so.
func clockIsSure(now time.Time, flow []uint32, removed map[uint32]bool) bool {
	for back := 1; back <= 2; back++ {
		y, m, d := now.UTC().AddDate(0, 0, -back).Date()
		if day := uint32(y*10_000 + int(m)*100 + d); !slices.Contains(flow, day) && !removed[day] {
			return false
		}
	}
	return true
}

// removedDays gives the days that went before their time, as partitions of the table flow, and when the last one went.
func removedDays(ctx context.Context, db *chpool.Pool) (days map[uint32]bool, last time.Time, err error) {
	days = map[uint32]bool{}
	var day, removed proto.ColUInt32
	err = db.Do(ctx, ch.Query{
		Body:   "SELECT toYYYYMMDD(day) AS number, toUnixTimestamp(removed) AS at FROM removed_day",
		Result: proto.Results{{Name: "number", Data: &day}, {Name: "at", Data: &removed}},
		OnResult: func(context.Context, proto.Block) error {
			for i := range day.Rows() {
				days[day.Row(i)] = true
				if at := time.Unix(int64(removed.Row(i)), 0); at.After(last) {
					last = at
				}
			}
			return nil
		}})
	if err != nil {
		return nil, last, fmt.Errorf("the flow database does not list the days that went early: %w", err)
	}
	return days, last, nil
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
	err := db.Do(ctx, ch.Query{Body: fmt.Sprintf("ALTER TABLE %s DROP PARTITION %d", table, partition),
		Settings: []ch.Setting{ch.SettingInt("max_partition_size_to_drop", 0)}}) // else ClickHouse refuses above 50 GB: a day at full load is larger
	if err != nil {
		return fmt.Errorf("the partition %d of %s cannot be removed: %w", partition, table, err)
	}
	return nil
}

// damagedParts gives the words for each part of a table that ClickHouse could not read at a start, and put away. The spool sends again what
// it still holds. A part can also have older rows, and nothing else says that they are missing.
func damagedParts(ctx context.Context, db *chpool.Pool) (notes []string, err error) {
	var name, part proto.ColStr
	err = db.Do(ctx, ch.Query{
		Body:   "SELECT table, name FROM system.detached_parts WHERE database = currentDatabase() AND startsWith(reason, 'broken') ORDER BY table, name LIMIT 5",
		Result: proto.Results{{Name: "table", Data: &name}, {Name: "name", Data: &part}},
		OnResult: func(context.Context, proto.Block) error {
			for i := range name.Rows() {
				notes = append(notes, fmt.Sprintf("ClickHouse could not read a part of the table %s and put it away: %s. The spool sends again what it still holds. Older rows of that time can be missing: take them from a backup. "+
					"Then remove the part from the folder detached of the table, and this fault goes.", name.Row(i), part.Row(i)))
			}
			return nil
		}})
	if ch.IsErr(err, proto.ErrAccessDenied) {
		return nil, nil // the user of an older installation may not ask
	}
	return notes, err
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
