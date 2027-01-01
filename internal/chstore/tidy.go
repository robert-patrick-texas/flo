package chstore

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/tally"
)

// healthTables have a partition for each month. router_state and router_interface have none: they hold the newest row only.
var healthTables = []string{"router_1m", "coverage_1m", "collector_1m", "sender_1m", "router_event", "interface_counter"}

const (
	// earlyEvery is the time between two parts that go before their time. A query that still reads the last one keeps its
	// files on the disk until it ends. It counts from the table removed_part, so a start of flod does not end the pause.
	earlyEvery = 10 * time.Minute
	// leastShare is the percentage of the used space that the parts which may go early take at least, or else none goes: then
	// something else fills the disk, and all history would go for nothing.
	leastShare = 10
	// ahead is how far the clock of a server may go wrong and come right by itself.
	ahead = 10 * time.Minute
)

// Tidy removes each partition whose last day is too old, by a clock that it can trust, and measures what is there. When a limit of the
// options retention.* is exceeded, one more part goes before its time: see dropEarly. A partition that cannot be removed does not stop the
// others. See spool.Database.
func (s *Store) Tidy(ctx context.Context) (out spool.Disk, err error) {
	db, err := s.db(ctx)
	if err != nil {
		return out, err
	}
	keep, now := s.o.Keep(), s.o.Clock.Now()
	own, beside, err := partitions(ctx, db, keep.Beside)
	if err != nil {
		return out, err
	}
	errs := []error{forgetFuture(ctx, db, now)}
	gone, err := s.removedParts(ctx, db)
	if err != nil {
		return out, err
	}
	sure := clockIsSure(now, own["flow"], gone.parts["flow"])
	spared, freed, err := s.dropOld(ctx, db, own, gone, sure)
	errs = append(errs, err)
	if spared {
		out.Notes = append(out.Notes, unsure(now))
	}
	damaged, err := damagedParts(ctx, db)
	out.Notes, errs = append(out.Notes, damaged...), append(errs, err)
	x := spaceOf(own, beside)
	if x.used, x.all, err = disk(ctx, db); err != nil || x.all == 0 {
		return out, errors.Join(append(errs, err)...)
	}
	share, err := s.holdPairs(ctx, db, own, gone, x.all)
	freed, errs = freed || share, append(errs, err)
	limit := keep.nearest(x)
	out.Used, out.All, out.LimitBy, out.LimitBytes, out.LimitUsed = x.used, x.all, limit.By, limit.Allows, limit.Counts
	out.Records, out.Summaries = x.records, x.summaries
	for p := range own["flow"] {
		if !named("flow").end(p).After(now) { // the day of now is not whole, and retention.flow_days does not count it
			out.Days++
		}
	}
	if keep.DiskFree >= x.all {
		out.Notes = append(out.Notes, "retention.disk_free ("+spool.Size(keep.DiskFree)+") is more than the whole disk of the flow database has. So it does not count, and flo removes nothing for it. Make it smaller: sudo flo config edit")
	}
	if !slices.ContainsFunc(keep.limits(x), func(l Limit) bool { return l.By != maxSize && l.Over() }) {
		errs = append(errs, s.keepReserve(ctx, db))
	}
	if limit.Over() && !freed && now.Sub(gone.last) >= earlyEvery {
		note, err := s.dropEarly(ctx, db, own, gone, x, sure)
		errs = append(errs, err)
		if note != "" && !slices.Contains(out.Notes, note) {
			out.Notes = append(out.Notes, note)
		}
	}
	return out, errors.Join(errs...)
}

// dropOld removes what is too old, and what came late for a part that is gone. It takes both out of the list. spared: something is too old,
// and stays because the clock may be wrong. freed: something went by its age, and the disk gets its space within the next minute.
func (s *Store) dropOld(ctx context.Context, db *chpool.Pool, own parts, gone removed, sure bool) (spared, freed bool, err error) {
	keep, now := s.o.Keep(), s.o.Clock.Now()
	all := slices.Clone(tables)
	for _, name := range healthTables {
		all = append(all, table{name: name, days: healthDays})
	}
	var errs []error
	for _, t := range all {
		off := t.days(keep) == 0 // no day of it stays, also not the one of now, by any clock. Only Host pairs can be off
		if off && len(own[t.name]) > 0 {
			if err := s.makeRoom(ctx, db, func() error { return chdb.Exec(ctx, db, tally.Forget(tally.Pairs)) }); err != nil {
				errs = append(errs, fmt.Errorf("flo cannot turn Host pairs off: %w", err))
				continue // their days stay until then: an empty table would count as counted
			}
		}
		for _, p := range slices.Sorted(maps.Keys(own[t.name])) {
			end := t.end(p)
			old := off || !end.AddDate(0, 0, t.days(keep)).After(now)
			late := gone.parts[t.name][p] && !end.After(now) // the part of now stays, also when it went while the clock was ahead
			spared = spared || old && !sure && !off
			if old && sure || off || late {
				var err error
				if t.name == HostPairs && !off { // nobody counts such a day again. When the option is longer later on, what comes late must not pass for all of it
					err = s.take(ctx, db, gone, t, p, byAge)
				} else {
					err = s.makeRoom(ctx, db, func() error { return drop(ctx, db, t.name, p) })
				}
				freed = freed || old && err == nil
				errs = append(errs, err)
				delete(own[t.name], p)
			}
		}
	}
	return spared, freed, errors.Join(errs...)
}

// unsure are the words for a clock that nothing confirms.
func unsure(now time.Time) string {
	return fmt.Sprintf("There are no flow records of the two days before %s. No router sent any, or the clock of this server may be wrong. "+
		"Until there are, flo removes no old data, also when it is older than the options retention.* say. If the date is wrong, look at the time service (NTP).", now.Format(time.DateOnly))
}

// forgetFuture takes back what a clock that was ahead said. Of the routers: it would win over every later row. flod writes the state of a router
// again within minutes, and the names of its interfaces when the router sends them. And of the parts that went early: by a clock that is right,
// each of them is over. One that is not gets rows from now on, and they must stay. So it is gone only up to the next hour. This looks at the parts of
// today and tomorrow, and not at a later one. When the clock is behind for a minute, all that is gone would seem to be still to come.
func forgetFuture(ctx context.Context, db *chpool.Pool, now time.Time) error {
	var errs []error
	later := fmt.Sprintf(" WHERE time > toDateTime(%d)", now.Add(ahead).Unix())
	var near []string
	for _, at := range []time.Time{now.UTC(), now.UTC().AddDate(0, 0, 1)} {
		near = append(near, at.Format("20060102"), at.Format("200601"))
	}
	hour := fmt.Sprintf("toDateTime(%d)", now.Truncate(time.Hour).Add(time.Hour).Unix())
	for _, x := range []struct{ table, change, where string }{
		{"router_state", "DELETE FROM router_state", later},
		{"router_interface", "DELETE FROM router_interface", later},
		{"removed_part", "ALTER TABLE removed_part UPDATE until = " + hour, " WHERE until > " + hour + " AND partition IN (" + strings.Join(near, ", ") + ")"},
	} {
		n, err := chdb.Number(ctx, db, "SELECT count() AS n FROM "+x.table+x.where)
		if err == nil && n > 0 {
			err = db.Do(ctx, ch.Query{Body: x.change + x.where, Settings: []ch.Setting{ch.SettingInt("mutations_sync", 1)}})
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("the rows of %s with a time that is still to come cannot be corrected: %w", x.table, err))
		}
	}
	return errors.Join(errs...)
}

// clockIsSure says whether there are flow records of both days before today, or were until they went early. By a clock that
// is far ahead all data would be too old: so nothing goes by its age before flod has collected for a day at that time. The price:
// old data also stays when the routers stop sending for good. docs/design/data-model.md says so.
func clockIsSure(now time.Time, flow map[uint32]uint64, removed map[uint32]bool) bool {
	for back := 1; back <= 2; back++ {
		y, m, d := now.UTC().AddDate(0, 0, -back).Date()
		day := uint32(y*10_000 + int(m)*100 + d)
		if _, there := flow[day]; !there && !removed[day] {
			return false
		}
	}
	return true
}

// end is the first moment after a partition.
func (t table) end(partition uint32) time.Time {
	if t.day {
		return time.Date(int(partition/10_000), time.Month(partition/100%100), int(partition%100)+1, 0, 0, 0, 0, time.UTC)
	}
	return time.Date(int(partition/100), time.Month(partition%100)+1, 1, 0, 0, 0, 0, time.UTC)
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
		return nil, nil // flo doctor names a right that is missing
	}
	return notes, err
}
