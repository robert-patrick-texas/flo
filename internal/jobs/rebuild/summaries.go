package rebuild

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// spreadSQL is the rule of internal/spread in SQL: the parts of each record in the steps of a summary, by running totals. The product
// needs 128 bits. A test holds every row that comes from it against those that flod writes.
//
// Its numbers are the step in ms, the start and the end of the time in ms, and the condition for the records.
const spreadSQL = `(SELECT *, toDateTime(intDiv(slot * step, 1000), 'UTC') AS at,
	toUInt64(least(til, (slot + 1) * step) - since) AS upto, toUInt64(greatest(since, slot * step) - since) AS before, toUInt64(til - since) AS whole,
	if(whole = 0, bytes, toUInt64(intDiv(toUInt128(bytes) * upto, whole) - intDiv(toUInt128(bytes) * before, whole))) AS b,
	if(whole = 0, packets, toUInt64(intDiv(toUInt128(packets) * upto, whole) - intDiv(toUInt128(packets) * before, whole))) AS p,
	toUInt64(slot = intDiv(since, step)) AS f
	FROM (SELECT *, from_ms AS since, to_ms AS til, toInt64(%[1]d) AS step,
		arrayJoin(range(toUInt64(intDiv(greatest(since, %[2]d), step)), toUInt64(intDiv(least(greatest(since, til - 1), %[3]d - 1), step) + 1))) AS slot
		FROM flow WHERE time >= intDiv(%[2]d, 1000) - 3600 AND time < intDiv(%[3]d, 1000) AND (%[4]s)))`

// summary says how the rows of one summary come from the records: which count, and what its keys are.
type summary struct {
	fine, hours string // the tables. hours adds up the other one. "": there is none
	step        time.Duration
	where       string
	keys        []string
	from        []string // nil: the names of the keys
	join        string
}

func (w *work) kinds() []summary {
	lists := make([]string, 1, len(w.lists)+1)
	lists[0] = "0" // no range has it: an empty list is no SQL
	for _, n := range w.lists {
		lists = append(lists, fmt.Sprint(n))
	}
	far := "if(inward, src_range, dst_range)"
	provider := fmt.Sprintf("if(%s IN (%s), %s, %d)", far, strings.Join(lists, ", "), far, model.RangeInternet)
	counted, internet := fmt.Sprintf("mark = %d", model.Counted), fmt.Sprintf("= %d", model.ScopeInternet)
	enterprise := fmt.Sprintf("BETWEEN %d AND %d", model.ScopePrivate, model.ScopeRegisteredRaw)
	return []summary{
		{fine: "interface_1m", hours: "interface_1h", step: time.Minute, where: fmt.Sprintf("mark != %d", model.Extra), keys: []string{"router", "interface", "direction", "category", "dscp"},
			from: []string{"router", "side.1", "side.2", "category", "dscp"}, join: fmt.Sprintf("ARRAY JOIN [(in_if, %d), (out_if, %d)] AS side", model.In, model.Out)},
		{fine: "site_pair_1m", hours: "site_pair_1h", step: time.Minute, where: counted, keys: []string{"src_site", "dst_site", "category", "initiator"}},
		{fine: "range_pair_5m", hours: "range_pair_1h", step: 5 * time.Minute, where: counted,
			keys: []string{"src_range", "dst_range", "src_site", "dst_site", "src_scope", "dst_scope", "src_class", "dst_class", "category", "initiator"}},
		{fine: "outside_5m", hours: "outside_1h", step: 5 * time.Minute, where: fmt.Sprintf("mark = %d OR (%s AND (src_scope %s OR dst_scope %s))", model.Outside, counted, internet, internet),
			keys: []string{"mark", "site", "direction", "provider", "asn", "category"},
			from: []string{"mark", "if(inward, dst_site, src_site)", fmt.Sprintf("if(inward, %d, %d)", model.In, model.Out), provider, "if(inward, src_as, dst_as)", "category"},
			join: fmt.Sprintf("ARRAY JOIN [NOT (dst_scope %s) AND src_scope %s] AS inward", internet, internet)},
		{fine: "host_5m", step: 5 * time.Minute, where: counted, keys: []string{"site", "far_site", "host", "direction"}, from: []string{"end.1", "end.2", "end.3", "end.4"},
			join: fmt.Sprintf("ARRAY JOIN arrayFilter(e -> e.5 %s, [(src_site, dst_site, src_addr, %d, src_scope), (dst_site, src_site, dst_addr, %d, dst_scope)]) AS end", enterprise, model.Out, model.In)},
	}
}

const amounts = "bytes, packets, flows, batch"

// summaries makes every summary again for some whole hours, from the records as they are now.
func (w *work) summaries(ctx context.Context, h *held, begin, end time.Time) error {
	for _, s := range w.kinds() {
		from := s.from
		if from == nil {
			from = s.keys
		}
		source := fmt.Sprintf(spreadSQL, s.step.Milliseconds(), begin.UnixMilli(), end.UnixMilli(), s.where)
		if err := w.replace(ctx, h, s.fine, true, begin, end, func(part string, highest string) string {
			return fmt.Sprintf("INSERT INTO rebuild_%s (time, %s, collector, %s) SELECT at, %s, collector, sum(b), sum(p), sum(f), greatest(max(batch), %s) FROM %s %s WHERE %s GROUP BY ALL",
				s.fine, strings.Join(s.keys, ", "), amounts, strings.Join(from, ", "), highest, source, s.join, strings.ReplaceAll(part, "(time)", "(at)"))
		}); err != nil {
			return err
		}
		if s.hours == "" {
			continue
		}
		if err := w.replace(ctx, h, s.hours, false, begin, end, func(part string, highest string) string {
			return fmt.Sprintf("INSERT INTO rebuild_%s (time, %s, collector, %s) SELECT toStartOfHour(time) AS hour, %s, collector, sum(bytes), sum(packets), sum(flows), greatest(max(batch), %s) FROM %s WHERE time >= %d AND time < %d AND %s GROUP BY ALL",
				s.hours, strings.Join(s.keys, ", "), amounts, strings.Join(s.keys, ", "), highest, s.fine, begin.Unix(), end.Unix(), part)
		}); err != nil {
			return err
		}
	}
	return nil
}

// replace makes the partitions of a table again that a time lies in. What is outside the time stays as it is, also where its records are
// gone. rows gives the statement for the time itself, from the condition of the partition and the highest batch of each collector there.
func (w *work) replace(ctx context.Context, h *held, table string, daily bool, begin, end time.Time, rows func(part, highest string) string) error {
	for _, p := range PartitionsOf(daily, begin, end) {
		part := fmt.Sprintf("toYYYYMM(time) = %d", p)
		if daily {
			part = fmt.Sprintf("toYYYYMMDD(time) = %d", p)
		}
		if err := h.fresh(ctx); err != nil {
			return err
		}
		if err := w.empty(ctx, table); err != nil {
			return err
		}
		highest, err := w.highest(ctx, table, part)
		if err != nil {
			return err
		}
		for _, sql := range []string{
			fmt.Sprintf("INSERT INTO rebuild_%s SELECT * REPLACE (greatest(batch, %s) AS batch) FROM %s WHERE %s AND NOT (time >= %d AND time < %d)", table, highest, table, part, begin.Unix(), end.Unix()),
			rows(part, highest),
			// A collector without a row left keeps one, without amounts.
			fmt.Sprintf("INSERT INTO rebuild_%s SELECT * REPLACE (0 AS bytes, 0 AS packets, 0 AS flows) FROM %s WHERE %s AND collector NOT IN (SELECT collector FROM rebuild_%s) ORDER BY batch DESC LIMIT 1 BY collector", table, table, part, table),
		} {
			if err := w.flows.Do(ctx, ch.Query{Body: sql, Settings: quiet}); err != nil {
				return fmt.Errorf("the table %s cannot be made again: %w", table, err)
			}
		}
		if err := h.swap(ctx, w, table, p); err != nil {
			return err
		}
	}
	return nil
}

// PartitionsOf gives the partitions that a time lies in, of a table that has one for each day, or for each month.
func PartitionsOf(daily bool, begin, end time.Time) (out []uint32) {
	for t := begin.Truncate(day); t.Before(end); t = t.Add(day) {
		p := ymd(t)
		if !daily {
			p /= 100
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// highest gives the highest batch of each collector in a partition, as SQL. A row of a rebuild has it, or flod would send a batch again that
// is stored.
func (w *work) highest(ctx context.Context, table, part string) (string, error) {
	var collector proto.ColUInt16
	var batch proto.ColUInt64
	from, to := []string{"0"}, []string{"0"}
	err := w.flows.Do(ctx, ch.Query{Body: "SELECT collector, toUInt64(max(batch)) AS b FROM " + table + " WHERE " + part + " GROUP BY collector",
		Result: proto.Results{{Name: "collector", Data: &collector}, {Name: "b", Data: &batch}}, OnResult: func(context.Context, proto.Block) error {
			for i := range collector.Rows() {
				from, to = append(from, fmt.Sprint(collector.Row(i))), append(to, fmt.Sprint(batch.Row(i)))
			}
			return nil
		}})
	return fmt.Sprintf("transform(toUInt64(collector), [%s], [%s], toUInt64(0))", strings.Join(from, ", "), strings.Join(to, ", ")), err
}
