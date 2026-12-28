package query

import (
	"cmp"
	"context"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go/proto"
)

// kept says since when each table has everything, in ms. 0: since flo began. newest is the newest data.
type kept struct {
	since  map[string]int64
	begin  int64 // the oldest row of all: the first flow, as far as the finer tables still know it
	gone   int64 // before this moment no table has a row any more, and flo measured then. 0: begin is the first flow of all
	newest int64
	half   []span // whose records are corrected, and their totals not yet
}

// keptFor is how long nobody asks again after a fault. The answer itself holds for the questions of one look at the tables (nextLook): a month
// that is removed a moment later counts for the next question.
const keptFor = 2 * time.Second

const newestTime = 5 * time.Second

// horizon asks each table for its oldest and newest row. The database knows both without reading a row, because time is
// what its partitions are made of. So one that takes longer than newestTime does not answer, and those who wait for their turn learn the same.
func (q *Querier) horizon(whole context.Context) (*kept, error) {
	ctx, stop := context.WithTimeout(whole, newestTime)
	defer stop()
	select {
	case q.turn <- struct{}{}:
		defer func() { <-q.turn }()
	case <-ctx.Done():
		return nil, cmp.Or(whole.Err(), error(away))
	}
	came, _ := ctx.Value(momentKey{}).(*reading)
	if fresh := time.Since(q.read) < keptFor; q.fault != nil && !fresh || q.fault == nil && (q.kept == nil || came != q.sight || came == nil && !fresh) {
		k, err := q.extent(ctx)
		switch {
		case err != nil && whole.Err() != nil:
			return nil, err // the person left, or has no more time: that says nothing of the database
		case err != nil && ctx.Err() != nil:
			err = away
		}
		q.kept, q.fault, q.read, q.sight = k, err, time.Now(), came
	}
	return q.kept, q.fault
}

// extent asks for it.
func (q *Querier) extent(ctx context.Context) (*kept, error) {
	var parts []string
	all := []*table{flow}
	for _, f := range []family{sitePairs, rangePairs, outside, lines, hosts5m} {
		all = append(all, f[:len(f)-1]...)
	}
	for _, t := range all {
		parts = append(parts, "SELECT '"+t.name+"' AS name, toUnixTimestamp(min(time)) AS oldest, toUnixTimestamp(max(time)) AS newest FROM "+t.name)
	}
	// Days of records that went early because the disk was too full: the oldest ones first. Late records can fill a part of such
	// a day again.
	parts = append(parts, "SELECT 'removed', toUInt32(0), if(count() = 0, 0, toUnixTimestamp(toDateTime(max(day) + 1, 'UTC'))) FROM removed_day",
		"SELECT 'measured', toUnixTimestamp(min(time)), toUInt32(0) FROM coverage_1m",
		"SELECT 'half', toUnixTimestamp(min(begin)), toUnixTimestamp(max(end)) FROM half_day GROUP BY day")
	var name proto.ColStr
	var oldest, newest proto.ColUInt32
	first := map[string]int64{}
	removed, measured := int64(0), int64(0)
	k := &kept{since: map[string]int64{}}
	err := q.ask(ctx, "SELECT name, oldest, newest FROM ("+strings.Join(parts, " UNION ALL ")+")", &args{}, proto.Results{{Name: "name", Data: &name}, {Name: "oldest", Data: &oldest}, {Name: "newest", Data: &newest}},
		func(rows int) error {
			for i := range rows {
				switch name.Row(i) {
				case "removed":
					removed = int64(newest.Row(i)) * 1000
					continue
				case "measured":
					measured = int64(oldest.Row(i)) * 1000
					continue
				case "half":
					k.half = append(k.half, span{int64(oldest.Row(i)) * 1000, int64(newest.Row(i)) * 1000})
					continue
				}
				first[name.Row(i)] = int64(oldest.Row(i)) * 1000
				k.newest = max(k.newest, int64(newest.Row(i))*1000)
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	k.fill(first, removed, measured)
	if limit := q.o.Clock.Now().Add(time.Minute); k.newest > limit.UnixMilli() { // rows of a time when the clock was ahead
		k.newest, err = q.newestUntil(ctx, limit)
	}
	return k, err
}

// fill works out the rest from the oldest row of each table, the end of the days of records that went early, and the oldest row of coverage.
func (k *kept) fill(first map[string]int64, removed, measured int64) {
	for _, at := range first {
		if at > 0 && (k.begin == 0 || at < k.begin) {
			k.begin = at
		}
	}
	if k.gone = goneBefore(k.begin, first); measured == 0 || measured >= k.gone {
		k.gone = 0
	}
	for _, f := range []family{sitePairs, rangePairs, outside, lines, hosts5m, records} {
		for i, t := range f {
			if t != flow || len(f) == 1 {
				k.since[t.name] = since(t, first[t.name], first[f[0].name], k)
			}
			if i > 0 && first[t.name]/hour == k.begin/hour {
				k.begin = max(k.begin, first[t.name])
			}
		}
	}
	if removed > 0 {
		k.since[flow.name] = max(k.since[flow.name], removed+longest)
	}
}

// newestUntil is the time of the newest record up to a moment. The table is sorted by five minutes, so it reads no more than those.
func (q *Querier) newestUntil(ctx context.Context, limit time.Time) (at int64, err error) {
	a := &args{}
	var newest proto.ColUInt32
	until := "time <= " + a.seconds(limit.Unix())
	err = q.ask(ctx, "SELECT toUnixTimestamp(max(time)) AS newest FROM flow WHERE "+until+" AND toStartOfFiveMinutes(time) = (SELECT toStartOfFiveMinutes(time) FROM flow WHERE "+until+" ORDER BY toStartOfFiveMinutes(time) DESC LIMIT 1)",
		a, proto.Results{{Name: "newest", Data: &newest}}, func(int) error {
			at = int64(newest.Row(0)) * 1000
			return nil
		})
	return at, err
}

// goneBefore is the start of the partition of the oldest row: whatever was older went with its own partition.
func goneBefore(begin int64, first map[string]int64) int64 {
	for _, f := range []family{sitePairs, rangePairs, outside, lines} {
		if first[f[0].name]/hour == begin/hour {
			return f[0].partition(begin)
		}
	}
	return flow.partition(begin)
}

// partition is the start of the one that holds a moment.
func (t *table) partition(ms int64) int64 {
	if !t.month {
		return ms / day * day
	}
	at := time.UnixMilli(ms).UTC()
	return time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, time.UTC).UnixMilli()
}

// since is the start of the oldest partition, or 0 when nothing older was ever there. A record stands in the day in which it
// begins. So the first hour of the oldest day lacks what the day before took with it. hours is the oldest row of the same
// summary by the hour, which is kept longer. Where that one is empty too, there never was such traffic. Coverage can be kept longer than all
// of them (retention.health_days): it says that something was there, and k.gone up to when.
func since(t *table, first, hours int64, k *kept) int64 {
	switch {
	case first == 0 && hours == 0 && t != flow, k.begin == 0:
		return k.gone
	case first == 0:
		return k.newest + minute
	case first/hour <= k.begin/hour+1 && (t != flow || k.gone == 0):
		return k.gone
	case first/hour <= k.begin/hour+1:
		return k.gone + longest
	case t == flow:
		return t.partition(first) + longest
	}
	return t.partition(first)
}
