package rebuild

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	late      = 25 * time.Hour   // a record can arrive so long after its time (internal/model, Record.ShiftFor)
	unmetered = 10 * time.Minute // without a record of its arrival, traffic that left was not metered (internal/exporter)
	corrected = 12               // minutes that flod still corrects, with the newest one (internal/exporter)
)

// measures writes what depends on roles in the measures of the routers, and from those the coverage of each site: else a site whose role
// was set late has totals and no coverage. The other measures stay as flod made them.
func (w *work) measures(ctx context.Context, h *held, begin, end time.Time) error {
	if err := h.fresh(ctx); err != nil {
		return err
	}
	rules := counting.New(w.settings) // the roles of now
	missed, err := w.unmetered(ctx, begin, end, rules)
	if err != nil {
		return err
	}
	if err := w.unanswered(ctx, begin, end, missed); err != nil {
		return err
	}
	inside := fmt.Sprintf("time >= %d AND time < %d", begin.Unix(), end.Unix())
	const again = `INSERT INTO rebuild_router_1m SELECT m.* REPLACE (least(n.records, m.records) AS not_set, (m.router, toUnixTimestamp(m.time)) IN (SELECT router, minute FROM missed) AS unmetered) FROM (SELECT * FROM router_1m FINAL WHERE %s AND %s) AS m
		LEFT JOIN (SELECT router, domain, collector, toStartOfMinute(received) AS time, count() AS records FROM flow WHERE time >= %d AND time < %d AND received >= %d AND received < %d AND in_role = %d AND (mark != %d OR %s)
			GROUP BY router, domain, collector, toStartOfMinute(received)) AS n USING (router, domain, collector, time)`
	for _, p := range partitionsOf(false, begin, end) {
		part := fmt.Sprintf("toYYYYMM(time) = %d", p)
		if err := w.fill(ctx, h, "router_1m", p, inside, fmt.Sprintf(again, part, inside, begin.Add(-late).Unix(), end.Add(hour).Unix(), begin.Unix(), end.Unix(), model.RoleNotSet, model.Extra, w.leftWithoutRole()), missed); err != nil {
			return err
		}
	}
	if err := h.fresh(ctx); err != nil {
		return err
	}
	return w.cover(ctx, h, begin, end, rules)
}

// minutesOf is a table of minutes of routers that goes along with a statement: as text it would soon be longer than a statement may be.
type minutesOf struct{ router, minute proto.ColUInt32 }

func (m *minutesOf) add(router, minute uint32) {
	m.router.Append(router)
	m.minute.Append(minute)
}

// fill makes one partition of a table of measures again: the rows outside a time as they are, and the rest by a statement, which can
// read missed.
func (w *work) fill(ctx context.Context, h *held, table string, partition uint32, inside, rest string, missed *minutesOf) error {
	if err := w.empty(ctx, table); err != nil {
		return err
	}
	keep := fmt.Sprintf("INSERT INTO rebuild_%s SELECT * FROM %s FINAL WHERE toYYYYMM(time) = %d AND NOT (%s)", table, table, partition, inside)
	for _, q := range []ch.Query{{Body: keep}, {Body: rest, ExternalTable: "missed", ExternalData: []proto.InputColumn{{Name: "router", Data: &missed.router}, {Name: "minute", Data: &missed.minute}}}} {
		q.Settings = quiet
		if err := w.flows.Do(ctx, q); err != nil {
			return fmt.Errorf("the table %s cannot be made again: %w", table, err)
		}
	}
	return h.swap(ctx, w, table, partition)
}

// unmetered gives the minutes in which a router metered traffic only at the end that does not count: as it left, as a rule. That holds for a
// stretch without a record from the other end about the interface that it came in by, when the stretch is long enough and the interface has an
// entry role.
func (w *work) unmetered(ctx context.Context, begin, end time.Time, rules *counting.Rules) (*minutesOf, error) {
	var router, port, minute proto.ColUInt32
	var arrived, passed, left proto.ColUInt64
	var entry proto.ColUInt8
	sql := fmt.Sprintf(`SELECT router, in_if, toUInt32(intDiv(toUnixTimestamp64Milli(received), 60000)) AS minute, countIf(leaving = 0) AS arrived, countIf(leaving = 0 AND out_if != 0) AS passed, countIf(leaving = 1) AS gone,
		toUInt8(max(in_role IN (%[2]d, %[3]d, %[4]d))) AS entry FROM flow WHERE time >= %[5]d AND time < %[6]d AND (router, in_if) IN (SELECT DISTINCT router, in_if FROM flow WHERE time >= %[5]d AND time < %[6]d AND mark = %[1]d)
		GROUP BY router, in_if, minute ORDER BY router, in_if, minute`, model.Extra, model.RoleHosts, model.RoleCloud, model.RoleFirewall, begin.Add(-hour).Unix(), end.Add(hour).Unix())
	list := new(minutesOf)
	list.add(0, 0) // no router has it: an empty table does not arrive
	// The records of an hour more are read. What is still to come shows nothing yet.
	until := uint32(min(end.Add(hour).Unix(), time.Now().Unix()) / 60)
	type stretch struct {
		router, port, since, last uint32
		entry                     bool
		seen                      []uint32 // the minutes with a record of the other end
	}
	var now stretch
	close := func(at uint32) {
		if now.entry && now.last > 0 && at >= now.since+uint32(unmetered/time.Minute) {
			next := now.since
			for _, at := range now.seen { // after a long pause without any record, flod does not reach back to its begin
				for m := max(next, at-min(at, corrected-1), uint32(begin.Unix()/60)); m <= at && int64(m) < end.Unix()/60; m++ {
					list.add(now.router, m*60)
				}
				next = at + 1
			}
		}
		now = stretch{router: now.router, port: now.port}
	}
	err := w.flows.Do(ctx, ch.Query{Body: sql, Settings: quiet, Result: proto.Results{{Name: "router", Data: &router}, {Name: "in_if", Data: &port}, {Name: "minute", Data: &minute}, {Name: "arrived", Data: &arrived}, {Name: "passed", Data: &passed}, {Name: "gone", Data: &left}, {Name: "entry", Data: &entry}},
		OnResult: func(context.Context, proto.Block) error {
			for i := range router.Rows() {
				if router[i] != now.router || port[i] != now.port {
					close(until)
					now = stretch{router: router[i], port: port[i]}
				}
				asked, other := arrived[i], left[i]
				if rules.Interface(router[i], port[i], int64(minute[i])*60_000).Leaving() {
					asked, other = left[i], passed[i] // what ended at the router never leaves
				}
				if asked > 0 {
					close(minute[i])
				}
				if asked > 0 || other == 0 {
					continue
				}
				if now.last == 0 {
					now.since = minute[i]
				}
				now.last, now.entry, now.seen = minute[i], entry[i] == 1, append(now.seen, minute[i])
			}
			return nil
		}})
	close(until)
	return list, err
}

type minuteOf struct {
	collector uint16
	minute    int64
}

// cover makes the coverage of a time again. A minute without a router keeps its rows: flod was not running, or had no router yet.
func (w *work) cover(ctx context.Context, h *held, begin, end time.Time, rules *counting.Rules) error {
	first, err := w.firstMinutes(ctx)
	if err != nil {
		return err
	}
	routers, err := w.minutes(ctx, begin, end)
	if err != nil {
		return err
	}
	seen, err := w.seen(ctx, begin, end)
	if err != nil {
		return err
	}
	rows := map[uint32]*coverageRows{} // by partition
	covered := map[int64]bool{}
	for at, all := range routers {
		covered[at.minute] = true
		month := ymd(time.Unix(at.minute*60, 0).UTC()) / 100
		if rows[month] == nil {
			rows[month] = new(coverageRows)
		}
		var there []model.RouterRows
		for _, id := range slices.Sorted(maps.Keys(all)) {
			if first[id] < at.minute { // else it was registered in this minute, and not from its start
				there = append(there, model.RouterRows{RouterPart: rules.Part(id, all[id][0].Site, at.minute), Rows: all[id]})
			}
		}
		for _, c := range model.SiteCoverage(at.minute*60, w.settings.Sites, there, seen[at.minute]) {
			rows[month].add(at.collector, c)
		}
	}
	list := "0"
	for m := range covered {
		list += fmt.Sprintf(", %d", m*60)
	}
	inside := fmt.Sprintf("time >= %d AND time < %d AND toUnixTimestamp(time) IN (%s)", begin.Unix(), end.Unix(), list)
	for _, p := range partitionsOf(false, begin, end) {
		if rows[p] == nil {
			continue
		}
		if err := w.empty(ctx, "coverage_1m"); err != nil {
			return err
		}
		if err := w.flows.Do(ctx, ch.Query{Body: fmt.Sprintf("INSERT INTO rebuild_coverage_1m SELECT * FROM coverage_1m FINAL WHERE toYYYYMM(time) = %d AND NOT (%s)", p, inside), Settings: append([]ch.Setting{ch.SettingInt("max_query_size", 64<<20)}, quiet...)}); err != nil {
			return fmt.Errorf("the coverage cannot be copied: %w", err)
		}
		in := rows[p].input()
		if err := w.flows.Do(ctx, ch.Query{Body: in.Into("rebuild_coverage_1m"), Input: in}); err != nil {
			return fmt.Errorf("the coverage cannot be written: %w", err)
		}
		if err := h.swap(ctx, w, "coverage_1m", p); err != nil {
			return err
		}
	}
	return nil
}

// firstMinutes says since when flod has measured each router: then it was registered.
func (w *work) firstMinutes(ctx context.Context) (map[uint32]int64, error) {
	var router, minute proto.ColUInt32
	out := map[uint32]int64{}
	return out, w.flows.Do(ctx, ch.Query{Body: "SELECT router, toUInt32(intDiv(toUnixTimestamp(min(time)), 60)) AS minute FROM router_1m GROUP BY router", Settings: quiet,
		Result: proto.Results{{Name: "router", Data: &router}, {Name: "minute", Data: &minute}}, OnResult: func(context.Context, proto.Block) error {
			for i := range router.Rows() {
				out[router[i]] = int64(minute[i])
			}
			return nil
		}})
}

// minutes reads the measures of the routers, with the parts that roles decide as they are now.
func (w *work) minutes(ctx context.Context, begin, end time.Time) (map[minuteOf]map[uint32][]model.RouterMinute, error) {
	var collector proto.ColUInt16
	var router, minute, site, sampling proto.ColUInt32
	var reporting, missed proto.ColBool
	counts := make([]proto.ColUInt64, 6)
	result := proto.Results{{Name: "collector", Data: &collector}, {Name: "router", Data: &router}, {Name: "minute", Data: &minute}, {Name: "site", Data: &site}, {Name: "sampling", Data: &sampling}, {Name: "reporting", Data: &reporting}, {Name: "unmetered", Data: &missed}}
	for i, name := range []string{"records", "lost_records", "no_template", "broken", "not_stored", "not_set"} {
		result = append(result, proto.ResultColumn{Name: name, Data: &counts[i]})
	}
	out := map[minuteOf]map[uint32][]model.RouterMinute{}
	err := w.flows.Do(ctx, ch.Query{Body: fmt.Sprintf(`SELECT collector, router, toUInt32(intDiv(toUnixTimestamp(time), 60)) AS minute, site, sampling, reporting, unmetered, records, lost_records, no_template, broken, not_stored, not_set
		FROM router_1m FINAL WHERE time >= %d AND time < %d ORDER BY router, time, domain`, begin.Unix(), end.Unix()), Settings: quiet, Result: result, OnResult: func(context.Context, proto.Block) error {
		for i := range router.Rows() {
			at := minuteOf{collector[i], int64(minute[i])}
			if out[at] == nil {
				out[at] = map[uint32][]model.RouterMinute{}
			}
			out[at][router[i]] = append(out[at][router[i]], model.RouterMinute{Site: site[i], Sampling: sampling[i], Reporting: reporting[i], Unmetered: missed[i],
				Records: counts[0][i], LostRecords: counts[1][i], NoTemplate: counts[2][i], Broken: counts[3][i], NotStored: counts[4][i], NotSet: counts[5][i]})
		}
		return nil
	}})
	return out, err
}

// seen says from which sites any router saw traffic in each minute: a site that nothing measures shows then that it lacks a router.
func (w *work) seen(ctx context.Context, begin, end time.Time) (map[int64]map[uint32]bool, error) {
	var site, minute proto.ColUInt32
	out := map[int64]map[uint32]bool{}
	return out, w.flows.Do(ctx, ch.Query{Body: fmt.Sprintf(`SELECT DISTINCT src_site, toUInt32(arrayJoin(range(toUInt64(intDiv(greatest(from_ms, %[1]d), 60000)), toUInt64(intDiv(least(to_ms, %[2]d - 1), 60000) + 1)))) AS minute
		FROM flow WHERE time >= %[3]d AND time < %[4]d AND src_site >= %[5]d`, begin.UnixMilli(), end.UnixMilli(), begin.Add(-hour).Unix(), end.Unix(), model.FirstNumber), Settings: quiet,
		Result: proto.Results{{Name: "src_site", Data: &site}, {Name: "minute", Data: &minute}}, OnResult: func(context.Context, proto.Block) error {
			for i := range site.Rows() {
				m := int64(minute[i])
				if out[m] == nil {
					out[m] = map[uint32]bool{}
				}
				out[m][site[i]] = true
			}
			return nil
		}})
}

// coverageRows are the columns of one insert.
type coverageRows struct {
	time                proto.ColDateTime
	site                proto.ColUInt32
	direction           proto.ColUInt8
	collector           proto.ColUInt16
	expected, reporting proto.ColUInt16
	share               proto.ColFloat32
}

func (c *coverageRows) add(collector uint16, m model.CoverageMinute) {
	c.time.Append(time.Unix(m.Time, 0))
	c.site.Append(m.Site)
	c.direction.Append(uint8(m.Direction))
	c.collector.Append(collector)
	c.expected.Append(m.Expected)
	c.reporting.Append(m.Reporting)
	c.share.Append(m.Share)
}

func (c *coverageRows) input() proto.Input {
	return proto.Input{{Name: "time", Data: &c.time}, {Name: "site", Data: &c.site}, {Name: "direction", Data: &c.direction}, {Name: "collector", Data: &c.collector},
		{Name: "expected", Data: &c.expected}, {Name: "reporting", Data: &c.reporting}, {Name: "share", Data: &c.share}}
}
