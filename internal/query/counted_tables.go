package query

import (
	"context"
	"math"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/tally"
)

// Two families have tables that flo-worker counts from the stored flow records, a minute or two after them: those by server (server_tables.go) and Host
// pairs (host_pairs.go). A question joins such a table with the records by the rule of contract/clickhouse/0505_servers.sql, and this file has it. So
// nothing is missing, and nothing counts twice.

func (t *table) ofCounted() bool { return t.ofServers() || t.ofPairs() }

func (q *question) ofCounted() bool { return q.family[0].ofCounted() }

// LateAfter is from when on the counting is behind (docs/design/servers.md). As a rule it is a minute or two.
const LateAfter = 15 * time.Minute

// counts say how far flo-worker counted: the rows of server_counted, or those of counted.
type counts struct {
	collectors []uint32 // also one that is not counted yet: taken is 0 then
	taken      []uint64
	border     int64 // ms: from here on the tables can hold a part of a batch that is being counted now
	until      int64 // ms: what was stored before is counted, of every collector whose stored days were counted once
	stale      bool  // the servers changed or a collector is new, and the stored days are not counted again yet
	since      int64 // ms: from here on a server of the question is counted
	now        int64 // ms
}

func (c *counts) same(o *counts) bool {
	return slices.Equal(c.collectors, o.collectors) && slices.Equal(c.taken, o.taken)
}

// begun says that flo-worker counted some batch.
func (c *counts) begun() bool { return c.until < math.MaxInt64 }

// behind says that what came lately is not counted.
func (c *counts) behind() bool { return c.until < c.now-LateAfter.Milliseconds() }

// The rows that say how far a family is counted. rule is by what the stored days were counted last.
const (
	serverRows = "servers AS rule, * EXCEPT (servers) FROM server_counted FINAL"
	pairRows   = "* FROM counted FINAL WHERE what = '" + string(tally.Pairs) + "'"
	pairRule   = 1 // contract/clickhouse/0506_pairs.sql
)

// countsOf reads them. It goes past the memory of answers: a question asks twice, and the second time must tell what changed since. A collector that
// measured nothing since the oldest record has no record that is not counted.
func (q *Querier) countsOf(ctx context.Context, rows string, rule uint64) (*counts, error) {
	k, err := q.horizon(ctx)
	if err != nil {
		return nil, err
	}
	a := &args{}
	c := &counts{border: math.MaxInt64, until: math.MaxInt64, now: q.o.Clock.Now().UnixMilli()}
	var collector proto.ColUInt16
	var batch, taken, mark, version proto.ColUInt64
	var oldest, until proto.ColInt64
	sql := "SELECT collector, sum(b) AS batch, sum(t) AS taken, sum(o) AS oldest, sum(u) AS until, sum(s) AS rule, sum(v) AS version FROM (" +
		"SELECT collector, batch AS b, taken AS t, toInt64(toUnixTimestamp(oldest)) AS o, toInt64(toUnixTimestamp(until)) AS u, rule AS s, version AS v FROM (SELECT " + rows + ") UNION ALL " +
		"SELECT DISTINCT collector, toUInt64(0), toUInt64(0), toInt64(0), toInt64(0), toUInt64(0), toUInt64(0) FROM collector_1m WHERE time >= " + a.seconds(k.since[flow.name]/1000) + ") GROUP BY collector ORDER BY collector"
	err = q.run(ctx, sql, a, proto.Results{{Name: "collector", Data: &collector}, {Name: "batch", Data: &batch}, {Name: "taken", Data: &taken}, {Name: "oldest", Data: &oldest}, {Name: "until", Data: &until},
		{Name: "rule", Data: &mark}, {Name: "version", Data: &version}}, func(rows int) error {
		for i := range rows {
			c.collectors, c.taken = append(c.collectors, uint32(collector.Row(i))), append(c.taken, taken.Row(i))
			if batch.Row(i) != taken.Row(i) {
				c.border = min(c.border, oldest.Row(i)*1000)
			}
			if version.Row(i) > 0 {
				if until.Row(i) > 0 {
					c.until = min(c.until, until.Row(i)*1000)
				}
				c.stale = c.stale || mark.Row(i) != rule // also 0: flo-worker writes it when it sees the change
			}
		}
		return nil
	})
	return c, err
}

func (q *Querier) counts(ctx context.Context, qu *question) (*counts, error) {
	if qu.ofPairs() {
		return q.countsOf(ctx, pairRows, pairRule)
	}
	return q.countsOf(ctx, serverRows, qu.ix.servers.mark())
}

// counted finds how far the tables of a question are counted. Where they cannot help, the records answer.
func (q *Querier) counted(ctx context.Context, qu *question) error {
	c, err := q.counts(ctx, qu)
	if err != nil {
		return err
	}
	qu.counts = c
	if !qu.ofPairs() {
		return qu.countedServers()
	}
	if !c.begun() {
		qu.leavePairs()
	}
	return nil
}

// steady answers a question again when flo-worker began to count new batches while flo read: those would be in the table and in what flo read of
// the records. from is the oldest moment that the answer needs, in ms. When the records have all from there on, a page is no faster by Host pairs: then they
// answer, and nobody asks how far Host pairs are counted. anyTime: it reads them for any period.
func (q *Querier) steady(ctx context.Context, qu *question, from int64, answer func(context.Context) error) error {
	if qu.ofPairs() && !q.pairsFirst {
		k, err := q.horizon(ctx)
		if err != nil {
			return err
		}
		if from >= k.since[flow.name] {
			qu.leavePairs()
		}
	}
	if !qu.ofCounted() {
		return answer(ctx)
	}
	asked := *qu
	for range 3 {
		*qu = asked
		if err := q.counted(ctx, qu); err != nil {
			return err
		}
		if err := answer(ctx); err != nil || !qu.ofCounted() || qu.onlyTables() {
			return err
		}
		now, err := q.counts(ctx, qu)
		if err != nil || now.same(qu.counts) {
			return err
		}
		ctx = q.arrived(ctx) // with a new look at the tables
	}
	return apitypes.Problem{Code: "busy", Status: http.StatusServiceUnavailable, Title: "flo counted new flows each time that it read them.", Next: "Try again in a minute, or choose a shorter period."}
}

// counted covers [a, b): the table up to the border, and the records after it.
func (pl *planner) counted(c *counts, a, b int64, level int) {
	border := max(a, min(b, c.border))
	pl.cover(a, border, level)
	pl.cover(border, b, len(pl.family)-1)
}

// uncounted adds the records that a table does not have yet, for the time that is read from it. It comes last.
func (pl *planner) uncounted() {
	var spans []span
	for _, x := range pl.p.pieces {
		if x.t.ofCounted() {
			spans = append(spans, x.spans...)
		}
	}
	if len(spans) > 0 {
		pl.p.pieces = append(pl.p.pieces, piece{t: flow, spans: joinedSpans(spans), late: true})
	}
}

// joinedSpans puts together those that follow one another.
func joinedSpans(list []span) []span {
	if len(list) == 0 {
		return nil
	}
	slices.SortFunc(list, func(a, b span) int { return int(a.from/minute - b.from/minute) })
	out := list[:1:1]
	for _, x := range list[1:] {
		if last := &out[len(out)-1]; x.from <= last.to {
			last.to = max(last.to, x.to)
			continue
		}
		out = append(out, x)
	}
	return out
}

// uncounted is the condition that a record is in no such table yet.
func (b *builder) uncounted() string {
	c := b.q.counts
	any := []string{"0"}
	for i, id := range c.collectors { // the index of the batches helps in this form
		any = append(any, "(batch > "+b.a.add("UInt64", strconv.FormatUint(c.taken[i], 10))+" AND collector = "+b.a.number(int64(id))+")")
	}
	return or(any...)
}
