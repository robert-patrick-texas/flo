package api

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// growthDays is how far back the growth of the data is measured. Less than a day says nothing: flo tidies up once in a while.
const growthDays = 7

// collectorRow is what the flow database says of a collector.
type collectorRow struct {
	apitypes.Collector
	Last, PeakTime int64
	space
}

// collectors gives each collector as it was in its last minute, the newest one first. A minute from the future is from a time when the
// clock was ahead: it must not hide what came after it.
func (s *Server) collectors(ctx context.Context, v model.Viewer) ([]apitypes.Collector, error) {
	now, a := s.Now(), &query.Args{}
	hour, today := a.Moment(now.Add(-time.Hour)), a.Moment(now.Add(-day))
	var rows []collectorRow
	var gone early
	var counts []kindCount
	var ofPairs pairRoom
	err := query.Together(ctx, func(ctx context.Context) (err error) {
		rows, err = query.Rows[collectorRow](ctx, s.Questions, v, `SELECT collector AS id, argMax(name, time) AS name, argMax(version, time) AS version, toUnixTimestamp(max(time)) AS Last,
		argMax(records, time) / 60 AS records_per_second, coalesce(avgIf(records, time >= `+today+`), 0) / 60 AS average, maxIf(peak_10s, time >= `+today+`) / 10 AS peak, toUnixTimestamp(argMaxIf(time, peak_10s, time >= `+today+`)) AS PeakTime,
		sumIf(kernel_drops, time >= `+hour+`) AS kernel_drops_hour, sumIf(unknown, time >= `+hour+`) AS unknown_hour, sumIf(not_stored, time >= `+hour+`) AS not_stored_hour,
		argMax(spool_bytes, time) AS spool_bytes, argMax(spool_limit, time) AS spool_limit, argMax(spool_records, time) AS spool_records, argMax(write_ms, time) AS write_ms, argMax(searchable_ms, time) AS searchable_ms,
		argMax(buffer_asked, time) AS buffer_asked, intDiv(argMax(buffer_got, time), 2) AS buffer_got, `+spaceColumns(a.Moment(now), hour)+`
		FROM collector_1m FINAL WHERE time >= `+a.Moment(now.Add(-growthDays*day))+` AND time <= `+a.Moment(now)+` GROUP BY collector ORDER BY Last DESC, collector`, a)
		return err
	}, func(ctx context.Context) (err error) { gone, err = s.early(ctx); return err },
		func(ctx context.Context) (err error) { counts, err = s.howFar(ctx); return err },
		func(ctx context.Context) (err error) { ofPairs, err = s.pairRoom(ctx); return err })
	if err != nil {
		return nil, err
	}
	out := []apitypes.Collector{}
	for i, r := range rows {
		c := r.Collector
		c.Newest, c.PeakAt, c.Role, c.Warnings, c.Shortened = unix(r.Last), unix(r.PeakTime), apitypes.CollectorRole("backup"), []string{}, []apitypes.SummaryGone{}
		if c.Id == int64(s.Config().Int("node.collector")) {
			c.Role = apitypes.CollectorRole(s.Config().Text("node.role"))
		}
		r.tell(&c)
		c.RecordDaysWanted = int64(s.Config().Int("retention.flow_days"))
		warn := func(is bool, text string, args ...any) {
			if is {
				c.Warnings = append(c.Warnings, fmt.Sprintf(text, args...))
			}
		}
		age := now.Sub(c.Newest)
		held, err := s.held(ctx, c.Newest)
		if err != nil {
			return nil, err
		}
		away := age > silentAfter+time.Minute && !held
		if away {
			c.RecordsPerSecond = 0 // it measures nothing now. Its last rate would hide that
		}
		warn(held, "A correction of stored flows holds up new data since %s. New flows wait in the spool until it is done.", c.Newest.Add(time.Minute).In(s.Config().Zone()).Format("15:04"))
		warn(away, "The collector %s has not reported for %s.", c.Name, format.Length(age))
		warn(c.NotStoredHour > 0, "The spool of %s was full: it lost %s in the past hour.", c.Name, format.Plural(c.NotStoredHour, "record"))
		warn(c.KernelDropsHour > 0, "The kernel of %s dropped %s in the past hour.", c.Name, format.Plural(c.KernelDropsHour, "packet"))
		warn(c.SpoolLimit > 0 && c.SpoolBytes*2 > c.SpoolLimit, "The spool of %s is more than half full: the flow database is away or too slow.", c.Name)
		warn(c.BufferGot > 0 && c.BufferGot < c.BufferAsked, "The kernel gave %s a smaller receive buffer than it asked for. Raise net.core.rmem_max.", c.Name)
		if i == 0 { // the limit is about the one flow database: how it is now, only the newest one knows
			c.PairBytes, c.PairDays = &ofPairs.bytes, &ofPairs.days
			c.Shortened, c.DiskDaysLeft = gone.shortened, r.daysLeft(gone, now)
			c.Warnings = append(c.Warnings, r.warnings(gone, c.DiskDaysLeft, c.RecordDaysWanted, now)...)
		}
		s.tellCount(&c, counts)
		out = append(out, c)
	}
	return out, nil
}

// maxPoints is the most points of a chart, as in the contract.
const maxPoints = 600

// stepOf gives the shortest step of whole minutes that divides a period in most points or fewer.
func stepOf(from, to time.Time, most int, least time.Duration) time.Duration {
	for _, step := range []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour, 6 * time.Hour, 12 * time.Hour, day, 7 * day} {
		if step >= least && to.Sub(from) <= time.Duration(most)*step {
			return step
		}
	}
	return 30 * day
}

func (s *Server) collectorSeries(c *call) (any, error) {
	from, to, err := s.period(c)
	if err != nil {
		return nil, err
	}
	step := stepOf(from, to, maxPoints-1, time.Minute)
	from = from.Truncate(step)
	a := &query.Args{}
	rows, err := query.Rows[struct {
		Cell                                    int
		Records, Peak, CPU, Memory, Disk, Spool *float64
	}](c.ctx(), s.Questions, c.who.Viewer, "SELECT toUInt32(intDiv(toUnixTimestamp(time) - "+a.Number(from.Unix())+", "+a.Number(int64(step.Seconds()))+`)) AS Cell, avg(records) / 60 AS Records, max(peak_10s) / 10 AS Peak, avg(cpu_percent) AS CPU,
		avg(if(memory_all = 0, NULL, 100 * memory_used / memory_all)) AS Memory, avg(if(disk_all = 0, NULL, 100 * disk_used / disk_all)) AS Disk, avg(if(spool_limit = 0, NULL, 100 * spool_bytes / spool_limit)) AS Spool
		FROM collector_1m FINAL WHERE collector = `+a.Number(c.id())+" AND time >= "+a.Moment(from)+" AND time < "+a.Moment(to)+" GROUP BY Cell", a)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		ever, err := query.Rows[struct{ N int64 }](c.ctx(), s.Questions, c.who.Viewer, "SELECT count() AS N FROM collector_1m WHERE collector = "+a.Number(c.id()), a)
		if err != nil {
			return nil, err
		}
		if len(ever) == 0 || ever[0].N == 0 {
			return nil, apitypes.NotFound("collector")
		}
	}
	n := int((to.Sub(from) + step - 1) / step)
	line := func() []*float64 { return make([]*float64, n) }
	out := &apitypes.CollectorSeries{Start: from.UTC(), Step: int64(step.Seconds()), Records: line(), Peak: line(), Cpu: line(), Memory: line(), Disk: line(), Spool: line()}
	for _, r := range rows {
		if r.Cell < n {
			out.Records[r.Cell], out.Peak[r.Cell], out.Cpu[r.Cell], out.Memory[r.Cell], out.Disk[r.Cell], out.Spool[r.Cell] = r.Records, r.Peak, r.CPU, r.Memory, r.Disk, r.Spool
		}
	}
	return out, nil
}

// period reads last, from and to of a page of Data quality. It ends with the newest minute that has arrived, as every answer
// with an amount does: a minute that is not over yet is not one that lacks data.
func (s *Server) period(c *call) (from, to time.Time, err error) {
	in := model.TimeRange{Last: c.text("last"), From: c.moment("from"), To: c.moment("to")}
	if in.Last == "" && in.From.IsZero() {
		in.Last = "24h"
	}
	settled := model.Settled(s.Now())
	if from, to, err = model.Resolve(in, settled, s.Config().Zone()); err != nil {
		return from, to, err
	}
	if !from.Before(settled) {
		return from, to, apitypes.Invalid("The period has no full minute yet.", "Choose an earlier start.")
	}
	if to.After(settled) {
		to = settled
	}
	return from.Truncate(time.Minute), to, nil
}

// page cuts a list that is made in memory. The cursor is the place in it.
func page[T any](c *call, all []T) (*listOf[T], error) {
	from, err := c.place()
	if err != nil {
		return nil, err
	}
	from = min(from, len(all))
	limit := int(c.number("limit"))
	if limit < 1 {
		limit = usualPage
	}
	to := min(from+limit, len(all))
	out := &listOf[T]{Items: slices.Clip(all[from:to]), Total: int64(len(all))}
	if to < len(all) {
		out.Next = c.placed(to)
	}
	return out, nil
}

// placed makes a cursor that is a place in a list. It names the order of the list, if somebody chose one: in another order it is another row.
func (c *call) placed(n int) string {
	if order := c.text("order"); order != "" {
		return fmt.Sprintf("%d.%s", n, order)
	}
	return strconv.Itoa(n)
}

// place reads such a cursor. Without one it is the start.
func (c *call) place() (int, error) {
	text := c.text("cursor")
	if text == "" {
		return 0, nil
	}
	number, order, _ := strings.Cut(text, ".")
	n, err := strconv.ParseUint(number, 10, 31)
	if err != nil || order != c.text("order") {
		return 0, apitypes.BadCursor()
	}
	return int(n), nil
}

const usualPage = 200

// listOf is the form of every list of the contract.
type listOf[T any] struct {
	Items []T    `json:"items"`
	Next  string `json:"next,omitempty"`
	Total int64  `json:"total"`
}
