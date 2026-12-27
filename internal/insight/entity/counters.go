package entity

import (
	"context"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// reading is what an interface counted one way between two moments. seconds is less than that time when a part of it is lost.
type reading struct {
	from, to       time.Time
	seconds, bytes float64
}

// counters are the readings of an interface in a period, both ways, in the order of time.
type counters struct {
	in, out       []reading
	errors, drops *int64 // both ways together. nil: nobody reads them
}

func (c counters) known() bool { return len(c.in)+len(c.out) > 0 }

const (
	// maxReadings is more than the quarters of 3660 days, the longest that counters are kept (retention.health_days).
	maxReadings = 400_000
	// longestReading is more than the time between two readings can be (snmp.counters_every).
	longestReading = time.Hour
)

// joined holds the readings of an interface. The clock of a router differs a little from that of flo (internal/snmp, slack), so a
// reading seldom ends just where the next one begins. A short gap or overlap is of the clocks, and no reading is lost there.
const joined = `SELECT toInt64(toUnixTimestamp(time)) AS t, * EXCEPT (time, seconds), toInt64(seconds) AS s,
	leadInFrame(t) OVER (ORDER BY t ROWS BETWEEN CURRENT ROW AND UNBOUNDED FOLLOWING) AS next,
	if(next > 0 AND abs(next - t - s) <= 10 + intDiv(s, 50), next - t, s) AS length FROM interface_counter FINAL WHERE seconds > 0 AND `

// counters reads what vakr or SNMP gave, added up for each step: no more rows than a chart needs, however often the counters are
// read. An interface keeps its ID when its index changes, and the counters stand under the index: each one is read for the time in
// which it meant this interface. An error counts in the period in which its reading began.
func (p *Pages) counters(ctx context.Context, v model.Viewer, x *model.Interface, from, to time.Time, step time.Duration) (counters, error) {
	a := &query.Args{}
	var parts []string
	for _, i := range x.Indexes {
		part := "interface = " + a.Number(int64(i.Index)) + " AND time >= " + a.Moment(i.From)
		if i.To != nil {
			part += " AND time < " + a.Moment(*i.To)
		}
		parts = append(parts, "("+part+")")
	}
	c := counters{}
	if len(parts) == 0 {
		return c, nil
	}
	var ways [2]struct {
		from, to, seconds proto.ColInt64
		bytes             proto.ColUInt64
	}
	var result proto.Results
	columns := ""
	for i, way := range []string{"in", "out"} {
		w, has := &ways[i], way+"_bytes IS NOT NULL"
		columns += "minIf(t, " + has + ") AS " + way + "_from, maxIf(t + length, " + has + ") AS " + way + "_to, sumIf(length, " + has + ") AS " + way + "_seconds, sum(ifNull(" + way + "_bytes, 0)) AS " + way + "_sum, "
		result = append(result, proto.ResultColumn{Name: way + "_from", Data: &w.from}, proto.ResultColumn{Name: way + "_to", Data: &w.to}, proto.ResultColumn{Name: way + "_seconds", Data: &w.seconds}, proto.ResultColumn{Name: way + "_sum", Data: &w.bytes})
	}
	var faults []string
	values := make([]*proto.ColNullable[uint64], 4)
	for i, name := range []string{"in_errors", "out_errors", "in_drops", "out_drops"} {
		values[i] = new(proto.ColUInt64).Nullable()
		faults = append(faults, "sumIf("+name+", t >= "+a.Number(from.Unix())+") AS sum_"+name)
		result = append(result, proto.ResultColumn{Name: "sum_" + name, Data: values[i]})
	}
	sql := "SELECT " + columns + strings.Join(faults, ", ") + " FROM (" + joined + "router = " + a.Number(int64(x.Router)) + " AND time > " + a.Moment(from.Add(-longestReading)) + " AND time < " + a.Moment(to) +
		" AND (" + strings.Join(parts, " OR ") + ")) WHERE t + length > " + a.Number(from.Unix()) + " GROUP BY intDiv(t, " + a.Number(int64(step/time.Second)) + ") AS part ORDER BY part LIMIT " + a.Number(maxReadings)
	err := p.Questions.Read(ctx, v, sql, a, result, func(rows int) error {
		for r := range rows {
			for i, list := range []*[]reading{&c.in, &c.out} {
				if w := &ways[i]; w.seconds.Row(r) > 0 {
					*list = append(*list, reading{time.Unix(w.from.Row(r), 0).UTC(), time.Unix(w.to.Row(r), 0).UTC(), float64(w.seconds.Row(r)), float64(w.bytes.Row(r))})
				}
			}
			number := func(i int) *int64 {
				if n := values[i].Row(r); n.Set {
					return new(int64(n.Value))
				}
				return nil
			}
			c.errors, c.drops = sumOf(c.errors, number(0), number(1)), sumOf(c.drops, number(2), number(3))
		}
		return nil
	})
	return c, err
}
