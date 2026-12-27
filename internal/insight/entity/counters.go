package entity

import (
	"context"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// reading is what an interface counted one way between two moments.
type reading struct {
	from, to time.Time
	bytes    float64
}

// counters are the readings of an interface in a period, both ways, in the order of time.
type counters struct {
	in, out       []reading
	errors, drops *int64 // both ways together. nil: nobody reads them
}

func (c counters) known() bool { return len(c.in)+len(c.out) > 0 }

// maxReadings is 400 days of 5 minutes and as much again.
const maxReadings = 250_000

// counters reads what vakr or SNMP gave. An interface keeps its ID when its index changes, and the counters stand under the
// index: each one is read for the time in which it meant this interface.
func (p *Pages) counters(ctx context.Context, v model.Viewer, x *model.Interface, from, to time.Time) (counters, error) {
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
	var at, seconds proto.ColUInt32
	names := []string{"in_bytes", "out_bytes", "in_errors", "out_errors", "in_drops", "out_drops"}
	result := proto.Results{{Name: "at", Data: &at}, {Name: "seconds", Data: &seconds}}
	values := make([]*proto.ColNullable[uint64], len(names))
	for i, n := range names {
		values[i] = new(proto.ColUInt64).Nullable()
		result = append(result, proto.ResultColumn{Name: n, Data: values[i]})
	}
	err := p.Questions.Read(ctx, v, "SELECT toUnixTimestamp(time) AS at, seconds, "+strings.Join(names, ", ")+" FROM interface_counter FINAL WHERE router = "+a.Number(int64(x.Router))+" AND time >= "+a.Moment(from)+" AND time < "+a.Moment(to)+
		" AND seconds > 0 AND ("+strings.Join(parts, " OR ")+") ORDER BY time LIMIT "+a.Number(maxReadings), a, result, func(rows int) error {
		for r := range rows {
			begin := time.Unix(int64(at.Row(r)), 0).UTC()
			end := begin.Add(time.Duration(seconds.Row(r)) * time.Second)
			number := func(i int) *int64 {
				if n := values[i].Row(r); n.Set {
					return new(int64(n.Value))
				}
				return nil
			}
			for i, list := range []*[]reading{&c.in, &c.out} {
				if n := number(i); n != nil {
					*list = append(*list, reading{begin, end, float64(*n)})
				}
			}
			c.errors, c.drops = sumOf(c.errors, number(2), number(3)), sumOf(c.drops, number(4), number(5))
		}
		return nil
	})
	return c, err
}

// mean is the rate over all readings, in bit/s. nil: there is none.
func mean(list []reading) *float64 {
	bytes, seconds := 0.0, 0.0
	for _, r := range list {
		bytes, seconds = bytes+r.bytes, seconds+r.to.Sub(r.from).Seconds()
	}
	if seconds == 0 {
		return nil
	}
	return new(bytes * 8 / seconds)
}
