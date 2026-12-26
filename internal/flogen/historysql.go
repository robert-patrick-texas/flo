package flogen

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// summary is one table of contract/clickhouse/0002_summaries.sql.
type summary struct {
	name  string
	steps []string // the ends of its table names
	keys  []string
	from  string // the records of the hour, one row for each row of the summary. "": the counted ones
}

var summaries = []summary{
	{"interface", []string{"1m", "1h"}, []string{"router", "interface", "direction", "category", "dscp"},
		"(SELECT *, arrayJoin([(in_if, 1), (out_if, 2)]) AS side, side.1 AS interface, side.2 AS direction FROM flogen_hour)"},
	{"site_pair", []string{"1m", "1h"}, []string{"src_site", "dst_site", "category", "initiator"}, ""},
	{"range_pair", []string{"5m", "1h"}, []string{"src_range", "dst_range", "src_site", "dst_site", "src_scope", "dst_scope", "src_class", "dst_class", "category", "initiator"}, ""},
	{"outside", []string{"5m", "1h"}, []string{"mark", "site", "direction", "provider", "asn", "category"}, `(SELECT *, if(dst_scope = 5 OR src_scope != 5, 2, 1) AS direction,
		multiIf(mark = 3, router_site, direction = 2, src_site, dst_site) AS site, if(direction = 2, dst_range, src_range) AS number, if(number IN (%s), number, 1) AS provider, if(direction = 2, dst_as, src_as) AS asn
		FROM (SELECT *, transform(router, %s, %s, 0) AS router_site FROM flogen_hour) WHERE mark = 3 OR (mark = 1 AND (src_scope = 5 OR dst_scope = 5)))`},
	{"host", []string{"5m"}, []string{"site", "far_site", "host", "direction"}, `(SELECT *, arrayJoin(arrayFilter(x -> x.5 BETWEEN 1 AND 3, [(src_site, dst_site, src_addr, 2, src_scope), (dst_site, src_site, dst_addr, 1, dst_scope)])) AS side,
		side.1 AS site, side.2 AS far_site, side.3 AS host, side.4 AS direction FROM flogen_hour WHERE mark = 1)`},
}

var seconds = map[string]int{"1m": 60, "5m": 300, "1h": 3600}

func summaryNames() (names []string) {
	for _, s := range summaries {
		for _, step := range s.steps {
			names = append(names, "_"+s.name+"_"+step)
		}
	}
	return names
}

// hourSummaries makes each summary of the hour. The amounts are spread over the steps by running totals, as
// docs/design/data-model.md says, in 128 bits.
func (h *History) hourSummaries() (sql []string) {
	var routers, sites []string
	providers := []string{"0"} // no list has this number
	for _, r := range h.Run.Network.Routers {
		routers, sites = append(routers, fmt.Sprint(r.ID)), append(sites, fmt.Sprint(r.Site))
	}
	for _, p := range h.Run.Network.Settings.Providers {
		providers = append(providers, fmt.Sprint(p.Number))
	}
	part := func(column string) string {
		upTo := func(edge string) string {
			return fmt.Sprintf("intDiv(toUInt128(%s) * toUInt128(greatest(0, least(b, %s) - a)), long)", column, edge)
		}
		return fmt.Sprintf("sum(if(k = last, toUInt128(%s), %s) - %s)", column, upTo("(k + 1) * step"), upTo("k * step"))
	}
	for _, s := range summaries {
		from := s.from
		switch s.name {
		case "outside":
			from = fmt.Sprintf(from, strings.Join(providers, ","), "["+strings.Join(routers, ",")+"]", "["+strings.Join(sites, ",")+"]")
		case "site_pair", "range_pair":
			from = "(SELECT * FROM flogen_hour WHERE mark = 1)"
		}
		keys := strings.Join(s.keys, ", ")
		for _, step := range s.steps {
			sql = append(sql, fmt.Sprintf(`CREATE TABLE flogen_hour_%s_%s ENGINE = MergeTree ORDER BY tuple() AS
				WITH toInt64(%d) AS step, toInt64(start_ms) AS a, toInt64(end_ms) AS b, toUInt128(greatest(1, b - a)) AS long, intDiv(a, step) AS first,
				greatest(first, intDiv(b - 1, step)) AS last, toInt64(arrayJoin(range(toUInt64(first), toUInt64(last) + 1))) AS k
				SELECT toUInt32(k * %d) AS time, %s, toUInt64(%s) AS bytes_sum, toUInt64(%s) AS packets_sum, countIf(k = first) AS flows_sum
				FROM %s GROUP BY time, %s`, s.name, step, 1000*seconds[step], seconds[step], keys, part("bytes"), part("packets"), from, keys))
		}
	}
	return sql
}

// day repeats the hour 24 times, each one as often as times says.
func (h *History) day(ctx context.Context, day int, times []uint64) error {
	begin := h.To.Add(-time.Duration(h.Days-day) * 24 * time.Hour)
	shift := begin.Unix() - h.Run.Scenario.From.Unix()
	hours := fmt.Sprintf("(SELECT number AS hour, [%s][number + 1] AS n FROM numbers(24)) AS r", strings.Trim(strings.Join(strings.Fields(fmt.Sprint(times)), ","), "[]"))
	var names []string
	for _, c := range numbers {
		if !strings.HasSuffix(c.name, "_ms") {
			names = append(names, c.name)
		}
	}
	moved := fmt.Sprintf("(%d + hour * 3600)", shift)
	ms := func(column string) string {
		return fmt.Sprintf("fromUnixTimestamp64Milli(toInt64(%s) + 1000 * %s, 'UTC')", column, moved)
	}
	// Each repeat of a client has another port, so that no two records are the same.
	port := func(column string) string {
		return fmt.Sprintf("if(%[1]s >= %[2]d, %[2]d + (%[1]s - %[2]d + 101 * again) %% %[3]d, %[1]s)", column, firstClientPort, clientPorts)
	}
	list := strings.Join(names, ", ")
	picked := strings.NewReplacer("src_port", port("src_port"), "dst_port", port("dst_port")).Replace(list)
	err := chdb.Exec(ctx, h.Pool, fmt.Sprintf(`INSERT INTO flow (time, collector, batch, start, end, exported, received, stored, clock_shift, router_app, tags, settings, src_addr, dst_addr, next_hop, %s)
		SELECT toDateTime(intDiv(start_ms, 1000) + %s, 'UTC'), 1, %d + hour, %s, %s, %s, %s, toDateTime(intDiv(received_ms, 1000) + %s + 2, 'UTC'), 0, '', [], 1, src_addr, dst_addr, next_hop, %s
		FROM flogen_hour CROSS JOIN (SELECT hour, arrayJoin(range(n)) AS again FROM %s) AS r`,
		list, moved, day*24+1, ms("start_ms"), ms("end_ms"), ms("exported_ms"), ms("received_ms"), moved, picked, hours))
	if err != nil {
		return fmt.Errorf("the flows of day %d cannot be stored: %w", day+1, err)
	}
	for _, s := range summaries {
		keys := strings.Join(s.keys, ", ")
		for _, step := range s.steps {
			err := chdb.Exec(ctx, h.Pool, fmt.Sprintf(`INSERT INTO %[1]s_%[2]s (time, collector, batch, bytes, packets, flows, %[3]s)
				SELECT toDateTime(time + %[4]s, 'UTC'), 1, %[5]d + hour, bytes_sum * n, packets_sum * n, flows_sum * n, %[3]s FROM flogen_hour_%[1]s_%[2]s CROSS JOIN %[6]s`,
				s.name, step, keys, moved, day*24+1, hours))
			if err != nil {
				return fmt.Errorf("%s_%s of day %d cannot be stored: %w", s.name, step, day+1, err)
			}
		}
	}
	return nil
}

// health says for every minute that each router reported and nothing was lost, and that no router counts a site without one.
func (h *History) health(ctx context.Context) error {
	n := h.Run.Network
	begin, minutes := h.To.Add(-time.Duration(h.Days)*24*time.Hour).Unix(), h.Days*24*60
	var routers, sites []string
	counting, centers := map[uint32]int{}, 0
	for _, r := range n.Routers {
		routers = append(routers, fmt.Sprintf("(%d, %d)", r.ID, r.Site))
		for _, f := range r.list {
			if f.Role.Entry() {
				counting[r.Site]++
				if n.kinds[r.Site] != model.FieldSite {
					centers++
				}
				break
			}
		}
	}
	for _, s := range n.Settings.Sites {
		sites = append(sites, fmt.Sprintf("(%d, 2, %d)", s.ID, counting[s.ID]), fmt.Sprintf("(%d, 1, %d)", s.ID, centers))
	}
	at := fmt.Sprintf("toDateTime(%d + 60 * number, 'UTC')", begin)
	for _, sql := range []string{
		fmt.Sprintf(`INSERT INTO router_1m (time, router, domain, collector, site, reporting, packets, records, sampling)
			SELECT %s, r.1, 256, 1, r.2, true, 10, 200, 1 FROM numbers(%d) ARRAY JOIN [%s] AS r`, at, minutes, strings.Join(routers, ", ")),
		fmt.Sprintf(`INSERT INTO coverage_1m (time, site, direction, collector, expected, reporting, share)
			SELECT %s, s.1, s.2, 1, s.3, s.3, s.3 > 0 FROM numbers(%d) ARRAY JOIN [%s] AS s`, at, minutes, strings.Join(sites, ", ")),
		fmt.Sprintf(`INSERT INTO collector_1m (time, collector, name, version, settings) SELECT %s, 1, 'flogen', 'history', 1 FROM numbers(%d)`, at, minutes),
	} {
		if err := chdb.Exec(ctx, h.Pool, sql); err != nil {
			return fmt.Errorf("the health of the routers cannot be stored: %w", err)
		}
	}
	return nil
}
