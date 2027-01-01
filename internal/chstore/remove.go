package chstore

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// Removed is what one call of Remove took away. After a stop in the middle, the next call has only the rest.
type Removed struct {
	Before         time.Time              // the end of the last day that could go: only whole days do, by UTC
	Days           int                    // of flow records
	Records        uint64                 // in these days
	Oldest, Newest time.Time              // of these records. Zero: there were none
	Summaries      []apitypes.SummaryGone // that lost a part, each with the moment from which on it is whole
}

// Remove takes away each whole day of flow records that ends by before, and with summaries also each whole part of the summaries that
// ends by then. It never takes the day of now. progress gets the share that is done, 0 to 1.
//
// A person asked for it. So it does not ask whether the clock is right, it waits for nothing, and Tidy does not wait because of it. The
// records go first, the oldest day before the others: no summary goes while its records are there, and a correction could fill it again.
func (s *Store) Remove(ctx context.Context, before time.Time, summaries bool, progress func(float64)) (out Removed, err error) {
	if now := s.o.Clock.Now(); before.After(now) {
		before = now
	}
	out.Before = before.UTC().Truncate(24 * time.Hour)
	db, err := s.db(ctx)
	if err != nil {
		return out, err
	}
	own, _, err := partitions(ctx, db, "")
	if err != nil {
		return out, err
	}
	gone, err := s.removedParts(ctx, db)
	if err != nil {
		return out, err
	}
	days, err := recordDays(ctx, db)
	if err != nil {
		return out, err
	}
	type part struct {
		table
		partition uint32
	}
	var list []part
	for _, t := range tables { // flow is the first
		for _, p := range slices.Sorted(maps.Keys(own[t.name])) {
			if (summaries || t.name == "flow") && !t.end(p).After(out.Before) {
				list = append(list, part{t, p})
			}
		}
	}
	for i, x := range list {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if err := s.take(ctx, db, gone, x.table, x.partition, byPerson); err != nil {
			return out, err
		}
		if x.name == "flow" {
			out.count(days[x.partition])
		} else {
			out.shorten(SummaryName(x.name), x.end(x.partition))
		}
		progress(float64(i+1) / float64(len(list)))
	}
	return out, nil
}

// recordDay is what a day of flow records has.
type recordDay struct {
	records        uint64
	oldest, newest time.Time
}

func (r *Removed) count(d recordDay) {
	r.Days, r.Records = r.Days+1, r.Records+d.records
	if r.Oldest.IsZero() {
		r.Oldest = d.oldest
	}
	r.Newest = d.newest
}

func (r *Removed) shorten(name string, end time.Time) {
	if n := len(r.Summaries) - 1; n >= 0 && r.Summaries[n].Table == name {
		r.Summaries[n].Before = end
		return
	}
	r.Summaries = append(r.Summaries, apitypes.SummaryGone{Table: name, Before: end})
}

// recordDays asks for each day of flow records. ClickHouse knows the answer from its parts, without reading a record.
func recordDays(ctx context.Context, db *chpool.Pool) (map[uint32]recordDay, error) {
	out := map[uint32]recordDay{}
	var day, oldest, newest proto.ColUInt32
	var n proto.ColUInt64
	err := db.Do(ctx, ch.Query{
		Body:   "SELECT toYYYYMMDD(time) AS day, count() AS n, toUnixTimestamp(min(time)) AS oldest, toUnixTimestamp(max(time)) AS newest FROM flow GROUP BY day",
		Result: proto.Results{{Name: "day", Data: &day}, {Name: "n", Data: &n}, {Name: "oldest", Data: &oldest}, {Name: "newest", Data: &newest}},
		OnResult: func(context.Context, proto.Block) error {
			for i := range day.Rows() {
				out[day.Row(i)] = recordDay{n.Row(i), time.Unix(int64(oldest.Row(i)), 0).UTC(), time.Unix(int64(newest.Row(i)), 0).UTC()}
			}
			return nil
		}})
	if err != nil {
		return nil, fmt.Errorf("the flow database does not count its flow records: %w", err)
	}
	return out, nil
}

// Summary is a table of a summary: its name in words, whether it has a part for each month and not for each day, and how many days it stays.
type Summary struct {
	Table, Name string
	ByMonth     bool
	Days        int
}

// Summaries gives them all, in the order of the pages.
func Summaries(k Keep) (out []Summary) {
	for _, t := range tables {
		if name := SummaryName(t.name); name != "" {
			out = append(out, Summary{t.name, name, !t.day, t.days(k)})
		}
	}
	return out
}

// SummaryName gives a table of a summary in words, for apitypes.SummaryGone and for notes. "": the table is no summary.
func SummaryName(table string) string { return summaryNames[table] }

var summaryNames = map[string]string{
	"interface_1m": "Interfaces by the minute", "interface_1h": "Interfaces by the hour",
	"site_pair_1m": "Sites by the minute", "site_pair_1h": "Sites by the hour",
	"range_pair_5m": "Ranges by 5 minutes", "range_pair_1h": "Ranges by the hour",
	"outside_5m": "Outside networks by 5 minutes", "outside_1h": "Outside networks by the hour",
	"host_5m":   "Hosts by 5 minutes",
	"server_5m": "Servers by 5 minutes", "server_1h": "Servers by the hour",
	"tunnel_5m": "VPN and partners by 5 minutes", "tunnel_1h": "VPN and partners by the hour",
	HostPairs: "Host pairs",
}
