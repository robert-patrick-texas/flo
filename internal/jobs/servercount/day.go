package servercount

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/jobs/rebuild"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/tally"
)

// aside is how the names of the tables begin that are filled beside the real ones.
const aside = "count_"

// Again makes the totals of some whole hours again from their records, for each kind by its rule of now. A correction of stored flows calls it
// (rebuild.Options).
func (c *Counter) Again(ctx context.Context, begin, end time.Time) error {
	db, err := c.o.Flows(ctx)
	if err != nil {
		return err
	}
	return c.alone(ctx, db, func() error {
		for _, k := range c.kinds {
			by, all, err := c.begin(ctx, db, k, false)
			if err != nil {
				return err
			}
			if by == nil || len(all) == 0 {
				continue // it is turned off, or the first count is still to come
			}
			list, err := rebuild.Days(ctx, db, begin, end)
			if err != nil {
				return err
			}
			if _, err = c.again(ctx, db, k, by, list, func(int, rebuild.Day) (bool, error) { return true, nil }); err != nil {
				return err
			}
		}
		return nil
	})
}

// alone does something with the lock days, from the look at the rule to the end. So a correction and the jobs wait for each other, and none puts
// back what another one has made by a newer rule or newer records. Only the job of Host pairs looks before: their rule never changes.
func (c *Counter) alone(ctx context.Context, db *chpool.Pool, do func() error) error {
	// An exchange whose answer was lost must not come after the tables beside are new.
	if err := c.batches.take(ctx, db); err != nil {
		return err
	}
	c.batches.free()
	if err := c.days.take(ctx, db); err != nil {
		return err
	}
	defer c.days.free()
	return c.days.done(do())
}

// begin gives the rule to count by, and the collectors that are counted. From now on the tables are not by the rule of before alone. With job
// the new batches follow the same rule until the end of the job. No rule: the kind is turned off.
func (c *Counter) begin(ctx context.Context, db *chpool.Pool, k *kind, job bool) (*rule, map[uint16]*tally.State, error) {
	if err := c.batches.take(ctx, db); err != nil {
		return nil, nil, err
	}
	defer c.batches.free()
	by, err := k.now(ctx)
	if err != nil || by == nil {
		return nil, nil, err
	}
	all, err := states(ctx, db, k)
	for _, s := range all {
		if err == nil && countedBy(s, by) {
			err = c.batches.done(c.write(ctx, db, k, s))
		}
	}
	if job && err == nil {
		k.running = by
	}
	return by, all, err
}

// again makes the totals of some days again, the newest first, and gives those that it made. next runs before each one, gets how many are done, and says
// whether to go on. The caller has the lock days. That takes long, and flow records go in the meantime, as in each night: a day without all of its
// records stays as it was.
func (c *Counter) again(ctx context.Context, db *chpool.Pool, k *kind, by *rule, list []rebuild.Day, next func(int, rebuild.Day) (bool, error)) (made []rebuild.Day, err error) {
	if k.wants != nil {
		if list, err = k.wants(ctx, db, list); err != nil {
			return nil, err
		}
	}
	if len(list) == 0 {
		return nil, nil
	}
	defer func() { _ = c.clear(context.WithoutCancel(ctx), db, k.tables()...) }() // the next one clears them too
	if k.byHour != "" {
		if err := c.empty(ctx, db, k.byHour); err != nil {
			return nil, err
		}
	}
	for all := len(list); len(list) > 0; {
		last := len(list) - 1
		d, more, whole := list[last], false, false
		if more, err = next(all-len(list), d); err == nil && !more {
			break
		}
		if err == nil {
			whole, err = c.day(ctx, db, k, by, d)
		}
		switch {
		case err != nil:
		case whole:
			made, list = append(made, d), list[:last]
			if k.byHour != "" && len(made) > 1 { // the newest one changes until the end
				err = c.hoursOf(ctx, db, k, k.fine, within(d))
			}
		default:
			list, err = left(ctx, db, list)
		}
		if err != nil {
			return made, fmt.Errorf("%s: %w", d.From.Format(time.DateOnly), err)
		}
	}
	if k.byHour == "" {
		return made, nil
	}
	return made, c.hours(ctx, db, k, by, made)
}

// left looks again which of some days have all of their records.
func left(ctx context.Context, db *chpool.Pool, list []rebuild.Day) ([]rebuild.Day, error) {
	end := list[len(list)-1].To
	out, err := rebuild.Days(ctx, db, list[0].From, end)
	for i := range out { // the day after the last one can have lost its records after it was made
		out[i].To = model.Earlier(out[i].To, end)
	}
	return out, err
}

// counted ends what was stopped in the middle, and says up to which batch of each collector the real tables of a kind are. The caller has the lock
// batches.
func (c *Counter) counted(ctx context.Context, db *chpool.Pool, k *kind, by *rule) (map[uint16]uint64, error) {
	all, err := states(ctx, db, k)
	out := map[uint16]uint64{}
	for n, s := range all {
		if err == nil {
			err = c.batches.done(c.finish(ctx, db, &line{&look{k, by, all}, s}))
		}
		out[n] = s.Batch
	}
	return out, err
}

// day makes the fine table of one day again. Most of its records are read while new batches are counted, and the rest when nothing else writes. It says no
// when the day does not have all of its records any more, and changes nothing then.
func (c *Counter) day(ctx context.Context, db *chpool.Pool, k *kind, by *rule, d rebuild.Day) (bool, error) {
	if whole, err := d.Still(ctx); !whole || err != nil {
		return false, err
	}
	if err := c.empty(ctx, db, k.fine); err != nil {
		return false, err
	}
	if err := k.room(ctx, db, d); err != nil {
		return false, err
	}
	before, err := states(ctx, db, k)
	if err != nil {
		return false, err
	}
	for _, s := range before {
		if err := c.fill(ctx, db, by, d, s.Collector, 0, s.Batch); err != nil {
			return false, err
		}
	}
	if err := c.batches.take(ctx, db); err != nil {
		return false, err
	}
	defer c.batches.free()
	now, err := c.counted(ctx, db, k, by)
	if err != nil {
		return false, err
	}
	for n, batch := range now {
		above := uint64(0)
		if was := before[n]; was != nil {
			above = was.Batch
		}
		if err := c.fill(ctx, db, by, d, n, above, batch); err != nil {
			return false, err
		}
	}
	mine := rebuild.PartitionsOf(true, d.From, d.To)
	if err := c.copy(ctx, db, k.fine, fmt.Sprintf("toYYYYMMDD(time) IN (%s) AND NOT (%s)", listed(mine), within(d))); err != nil {
		return false, err
	}
	if whole, err := d.Still(ctx); !whole || err != nil {
		return false, err
	}
	return true, c.exchange(ctx, db, k.fine, mine)
}

// hours puts the table by the hour in place, when the fine one has all days: the newest one is the first. Their hours come from there: it gets each new batch
// too, and the other hours of these months are copied. Both are long, so new batches are counted in that time. They change nearly always the last hours
// only: what is older comes before, and is then compared.
func (c *Counter) hours(ctx context.Context, db *chpool.Pool, k *kind, by *rule, made []rebuild.Day) error {
	if len(made) == 0 {
		return nil
	}
	var months []uint32
	for _, d := range made {
		months = append(months, rebuild.PartitionsOf(false, d.From, d.To)...)
	}
	slices.Sort(months)
	months = slices.Compact(months)
	now := c.o.Clock.Now()
	yesterday, lastHour := now.Truncate(24*time.Hour).AddDate(0, 0, -1).Unix(), now.Truncate(time.Hour).Add(-time.Hour).Unix()
	others := fmt.Sprintf("toYYYYMM(time) IN (%s) AND NOT (%s)", listed(months), within(made...))
	type part struct{ from, where string }
	old := []part{{k.byHour, fmt.Sprintf("%s AND time < %d", others, yesterday)}, {k.fine, fmt.Sprintf("%s AND time < %d", within(made[0]), lastHour)}}
	fresh := []part{{k.byHour, fmt.Sprintf("%s AND time >= %d", others, yesterday)}, {k.fine, fmt.Sprintf("%s AND time >= %d", within(made[0]), lastHour)}}
	for _, x := range old {
		if err := c.hoursOf(ctx, db, k, x.from, x.where); err != nil {
			return err
		}
	}
	for _, d := range made[1:] { // they are there since each day was made
		old = append(old, part{k.fine, within(d)})
	}
	if err := c.batches.take(ctx, db); err != nil {
		return err
	}
	defer c.batches.free()
	if _, err := c.counted(ctx, db, k, by); err != nil {
		return err
	}
	for _, x := range old {
		if err := c.compare(ctx, db, k, x.from, x.where); err != nil {
			return err
		}
	}
	for _, x := range fresh {
		if err := c.hoursOf(ctx, db, k, x.from, x.where); err != nil {
			return err
		}
	}
	return c.exchange(ctx, db, k.byHour, months)
}

// hoursOf puts some hours of a table beside the one by the hour.
func (c *Counter) hoursOf(ctx context.Context, db *chpool.Pool, k *kind, from, where string) error {
	if from == k.byHour {
		return c.copy(ctx, db, from, where)
	}
	err := c.days.exec(ctx, db, fmt.Sprintf("INSERT INTO %s (time, %s, bytes, packets, flows, batch) SELECT toStartOfHour(time) AS hour, %s, sum(bytes), sum(packets), sum(flows), max(batch) FROM %s WHERE %s GROUP BY ALL", aside+k.byHour, k.keys, k.keys, from, where))
	if err != nil {
		return fmt.Errorf("the hours of the %s cannot be added up: %w", k.words, err)
	}
	return nil
}

// compare puts some hours beside the table by the hour again when a late batch has changed them since. Amounts only grow: a table that has less has lost rows by
// their age, and what was taken from it before stays.
func (c *Counter) compare(ctx context.Context, db *chpool.Pool, k *kind, from, where string) error {
	var sums [2]uint64
	for i, t := range []string{from, aside + k.byHour} {
		n, err := chdb.Number(ctx, db, "SELECT sum(bytes) + sum(packets) + sum(flows) AS n FROM "+t+" WHERE "+where)
		if err != nil {
			return err
		}
		sums[i] = n
	}
	if sums[0] <= sums[1] {
		return nil
	}
	if err := c.days.exec(ctx, db, fmt.Sprintf("ALTER TABLE %s DELETE WHERE %s SETTINGS mutations_sync = 1", aside+k.byHour, where)); err != nil {
		return err
	}
	return c.hoursOf(ctx, db, k, from, where)
}

// tables are those of a kind. Package chstore says when their rows go.
func (k *kind) tables() []string {
	if k.byHour == "" {
		return []string{k.fine}
	}
	return []string{k.fine, k.byHour}
}

func (c *Counter) clear(ctx context.Context, db *chpool.Pool, tables ...string) error {
	for _, t := range tables {
		if err := c.days.exec(ctx, db, "DROP TABLE IF EXISTS "+aside+t+" SYNC"); err != nil {
			return fmt.Errorf("a table of an earlier count cannot be removed: %w", err)
		}
	}
	return nil
}

// empty makes the table beside t, without rows.
func (c *Counter) empty(ctx context.Context, db *chpool.Pool, t string) error {
	if err := c.clear(ctx, db, t); err != nil {
		return err
	}
	return c.days.exec(ctx, db, "CREATE TABLE "+aside+t+" AS "+t)
}

// within is the condition for the hours of some days.
func within(list ...rebuild.Day) string {
	var out []string
	for _, d := range list {
		out = append(out, fmt.Sprintf("time >= %d AND time < %d", d.From.Unix(), d.To.Unix()))
	}
	return strings.Join(out, " OR ")
}

// fill counts some batches into the table beside the fine one. One hour before the day is read too: the end of its records is in the day.
func (c *Counter) fill(ctx context.Context, db *chpool.Pool, by *rule, d rebuild.Day, collector uint16, above, upTo uint64) error {
	if above >= upTo {
		return nil
	}
	mine := fmt.Sprintf("time >= %d AND time < %d AND %s", d.From.Add(-time.Hour).Unix(), d.To.Unix(), where(collector, above, upTo))
	_, err := read(ctx, db, []reader{{by: by}}, mine, d.From.UnixMilli(), d.To.UnixMilli(), func(sum sum) error {
		for _, p := range sum.pieces(collector, upTo) {
			if err := p.Store(ctx, db, aside+p.Table(), c.days.id(aside+p.Table()), false); err != nil {
				return err
			}
		}
		return nil
	})
	return err
}

func (c *Counter) copy(ctx context.Context, db *chpool.Pool, t, where string) error {
	if err := c.days.exec(ctx, db, fmt.Sprintf("INSERT INTO %s SELECT * FROM %s WHERE %s", aside+t, t, where)); err != nil {
		return fmt.Errorf("the table %s cannot be copied: %w", t, err)
	}
	return nil
}

// exchange puts the table beside t in its place, in one step. mine are the partitions that it has already, and it gets the others as links to the same
// files. No single partition is replaced: that is no such step.
func (c *Counter) exchange(ctx context.Context, db *chpool.Pool, t string, mine []uint32) error {
	there, err := chdb.Numbers(ctx, db, "SELECT DISTINCT toUInt32OrZero(partition) AS n FROM system.parts WHERE database = currentDatabase() AND active AND table = '"+t+"'", quiet...)
	if err != nil {
		return err
	}
	for _, p := range there {
		if slices.Contains(mine, p) {
			continue
		}
		if err := c.days.exec(ctx, db, fmt.Sprintf("ALTER TABLE %s ATTACH PARTITION %d FROM %s", aside+t, p, t)); err != nil {
			return fmt.Errorf("the partition %d of %s cannot be linked: %w", p, t, err)
		}
	}
	if err := c.batches.done(c.batches.exec(ctx, db, "EXCHANGE TABLES "+t+" AND "+aside+t)); err != nil {
		return fmt.Errorf("the table %s cannot be put in place: %w", t, err)
	}
	return nil
}

func listed(list []uint32) string {
	return strings.Trim(strings.ReplaceAll(fmt.Sprint(list), " ", ", "), "[]")
}

// room refuses a day when its copy would not leave space for new flows.
func (k *kind) room(ctx context.Context, db *chpool.Pool, d rebuild.Day) error {
	parts, times := k.copied(d)
	options := k.options
	if k.byHour == "" {
		options = "retention.flow_days" // its own option helps little: what a day needs goes by the flow records
	}
	return rebuild.Room(ctx, db, parts, times, k.least, "to count the "+k.words+" again", options)
}

// copied says in SQL by what the space for a day goes, and how many times that size. Host pairs can be nearly as many as the flow records, and before the
// first count no day of them says how large the others will be.
func (k *kind) copied(d rebuild.Day) (parts string, times uint64) {
	days := listed(rebuild.PartitionsOf(true, d.From, d.To))
	if k.byHour == "" {
		return "table = 'flow' AND toUInt32OrZero(partition) IN (" + days + ")", 1
	}
	return fmt.Sprintf("table = '%s' AND toUInt32OrZero(partition) IN (%s) OR table = '%s' AND toUInt32OrZero(partition) IN (%s)", k.fine, days, k.byHour, listed(rebuild.PartitionsOf(false, d.From, d.To))), copies
}

// copies is how much space a day needs, in times of its rows: what is new, what is copied, and as much again for new flows.
const copies = 3
