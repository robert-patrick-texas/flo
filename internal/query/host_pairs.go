package query

import (
	"context"
	"math"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// hostPairs is who talked to whom by the hour: contract/clickhouse/0506_pairs.sql. flo-worker writes it a minute or two after the records, as the
// tables by server. A page reads it only when its answer is the same as from the records (contract/query.md, "Which table").
var hostPairs = family{{"host_pair_1h", hour, false}, flow}

// hostPairFacts are what it holds of a flow. It has no ports, tags, routers or DSCP.
var hostPairFacts = append([]string{"host", "address", "as"}, rangeFacts...)

func (t *table) ofPairs() bool { return t == hostPairs[0] }

func (q *question) ofPairs() bool { return q.family[0] == hostPairs[0] }

// hosts says that each row of a table knows the addresses of both ends.
func (t *table) hosts() bool { return t == flow || t.ofPairs() }

// inPairs says that the table has all that the selection and the rows need. An hour of the day can begin inside its hour: that stays with the records.
func (q *question) inPairs() bool {
	return q.paired && q.view == apitypes.QueryViewCounted && len(q.sizes) == 0 && q.parts == 0 && q.within(hostPairFacts)
}

// ofHostPairs says that the table answers a Query. That is one about the number of hosts that met, or about the bytes between two hosts by the hour. It has no
// packets and no number of flows. Points can be shorter than its hour, and those of the number of hosts would be fewer than from the records.
func (q *question) ofHostPairs() bool {
	return q.inPairs() && (q.hosts && !q.points || q.byHour && q.betweenHosts() && !slices.ContainsFunc(q.by, func(c column) bool { return c.field != "app" }))
}

// betweenHosts says that the selection names a host at each end.
func (q *question) betweenHosts() bool {
	n := 0
	for _, t := range q.terms {
		if t.field == "host" && !t.not {
			n++
		}
	}
	return n > 1
}

// pairsHere stands for the rows of the table in a statement, until byPair knows which columns it names.
const pairsHere = "(host pairs)"

// byPair reads whole hours of the table. A row of it holds two directions: what the client sent, and what it got. Two hosts have met when a record says so, also one
// without a byte in that hour. As a rule each direction is a SELECT. What is held to some hosts reads once for both. Where it asks for no time, all hours of a pair
// are one row there. Never do that for all hosts: every pair of all days would be in memory.
func (b *builder) byPair(spans []span, s shape) []string {
	few, hourly := b.q.among != nil, s.cells.step > 0
	var time []string
	if !few || hourly {
		time = []string{"toInt64(toUnixTimestamp(time)) AS c_t"}
	}
	sql := b.frame(time, b.columns(s, "bytes", "toUInt64(0)", "records"), and("records > 0", b.rows()))
	from := b.t.name + " WHERE " + b.steps(spans)
	if few {
		hosts := b.a.addresses(b.q.among)
		from += " AND " + or(in("client", hosts), in("server", hosts))
		if hourly {
			from = "SELECT * FROM " + from
		} else {
			from = "SELECT client, server, category, known, sum(sent) AS sent, sum(received) AS received, sum(sent_records) AS sent_records, sum(received_records) AS received_records" + factsOf(sql) + " FROM " + from + " GROUP BY ALL"
		}
		from = "(" + from + ") ARRAY JOIN [1, 2] AS way"
		return []string{strings.Replace(sql, pairsHere, halfPair(sql, func(sent, got string) string { return "if(way = 1, " + sent + ", " + got + ")" }, from), 1)}
	}
	return []string{strings.Replace(sql, pairsHere, halfPair(sql, func(sent, _ string) string { return sent }, from), 1),
		strings.Replace(sql, pairsHere, halfPair(sql, func(_, got string) string { return got }, from), 1)}
}

// halfPair gives the table the columns of a record, so that whatever is written for a record holds here. It is a SELECT of its own: in a UNION, ClickHouse would
// give these names to the records too. of chooses what the client sent, or what it got.
func halfPair(sql string, of func(sent, got string) string, from string) string {
	names := []string{of("sent", "received") + " AS bytes", of("sent_records", "received_records") + " AS records", "category", "if(known = 1, " + of("1", "2") + ", 3) AS initiator",
		of("client", "server") + " AS src_addr", of("server", "client") + " AS dst_addr", "if(tupleElement(IPv6CIDRToRange(client, 96), 1) = toIPv6('::ffff:0:0'), 4, 6) AS ip_version"}
	if strings.Contains(sql, "(time)") {
		names = append(names, "time")
	}
	for _, f := range endFacts {
		for _, side := range []struct{ name, sent, got string }{{"src_" + f, "client_" + f, "server_" + f}, {"dst_" + f, "server_" + f, "client_" + f}} {
			if strings.Contains(sql, side.name) {
				names = append(names, of(side.sent, side.got)+" AS "+side.name)
			}
		}
	}
	return "(SELECT " + strings.Join(names, ", ") + " FROM " + from + ")"
}

// factsOf gives the facts of both ends that a statement names, as columns of the table.
func factsOf(sql string) (out string) {
	for _, f := range endFacts {
		if strings.Contains(sql, "src_"+f) || strings.Contains(sql, "dst_"+f) {
			out += ", client_" + f + ", server_" + f
		}
	}
	return out
}

// pairs covers [a, b) for a question about who met whom. The records answer where the table cannot, as long as they are kept: before its first hour, on a day that is
// corrected now, and while the stored days are not counted.
func (pl *planner) pairs(q *question, a, b int64) {
	c, p, table, stored := q.counts, pl.p, pl.kept.since[hostPairs[0].name], pl.kept.since[flow.name]
	if first := min(table, stored); a < first && a < b {
		p.notes = append(p.notes, "What this page needs is kept only since "+pl.day(first)+". It begins there.")
		a = min(b, first)
		p.from = a
	}
	if a < min(b, stored) {
		p.notes = append(p.notes, "The flow records are kept since "+pl.day(stored)+". What was before comes from Host pairs, by the hour.")
	}
	if lo, hi := max(a, c.until), min(b, stored); lo < hi {
		p.lacks = true
		p.notes = append(p.notes, "Host pairs between "+pl.day(lo)+" and "+pl.day(hi)+" were never counted, and their records have expired.")
	}
	holes := []span{{a, table}}
	if c.stale {
		holes = append(holes, span{stored, b})
	}
	var ofRecords []span
	for _, x := range append(holes, pl.kept.half...) {
		if x = (span{max(x.from, a, stored), min(x.to, b)}); x.from < x.to {
			ofRecords = append(ofRecords, x)
		}
	}
	for _, x := range joinedSpans(ofRecords) {
		pl.counted(c, a, x.from, 0)
		pl.cover(x.from, x.to, 1)
		a = x.to
	}
	pl.counted(c, a, b, 0)
	pl.uncounted()
}

// sincePairs is the first hour from which on the table has everything. The first day that was counted can begin inside: the day before had lost its records then.
func (k *kept) sincePairs(first, removed int64) int64 {
	switch {
	case first == 0:
		first = k.newest + hour // nothing is counted yet
	case first/hour <= k.begin/hour:
		first = k.gone
	}
	return max((first+hour-1)/hour*hour, removed)
}

// whoMet sends a question to the table. The caller plans it, and asks through steady.
func (q *question) whoMet() {
	if q.family = records; q.inPairs() {
		q.family = hostPairs
	}
}

// leavePairs leaves a question with the records, also when it chooses its tables again.
func (q *question) leavePairs() { q.paired, q.family = false, records }

// anyTime is a moment before all others: a question reads Host pairs for any period then. See steady.
const anyTime = math.MinInt64

// exchanged asks who exchanged what with whom, from the table where it can answer, and else from the records. hosts are those that the answer has all
// traffic of, for its coverage. work runs again when flo-worker counted something in the meantime, so it begins its answer anew each time.
func (q *Querier) exchanged(ctx context.Context, v model.Viewer, qu *question, asked period, hosts []netip.Addr, work func(context.Context, *period, *kept) error) error {
	qu.whoMet()
	return q.gated(ctx, v, 0, func(ctx context.Context) error {
		return q.steady(ctx, qu, asked.from, func(ctx context.Context) error {
			k, err := q.horizon(ctx)
			if err != nil {
				return err
			}
			p := qu.fit(k, asked)
			of := qu
			if hosts != nil {
				of = qu.allOf(hosts)
			}
			if err := q.cover(ctx, of, p); err != nil {
				return err
			}
			return work(ctx, p, k)
		})
	})
}

// fit gives the part of a period that the tables still have, and what to read for it. A page reads the table only for a period that begins before the flow records do:
// later it is no faster by the table. The question then has the numbers of the ranges for this time, so fit comes before any SQL.
func (q *question) fit(k *kept, asked period) *period {
	if !q.ofPairs() || asked.from >= asked.to || asked.from >= k.since[flow.name] && !q.pairsFirst {
		(&listing{qu: q, p: &asked}).keep(k)
		return &asked
	}
	q.renumber(max(asked.from, k.begin))
	return q.plan(k, time.UnixMilli(asked.from), time.UnixMilli(asked.to))
}

// exchanges gives the SELECT of who sent what to whom in the selection: some columns, and the bytes as b. hosts holds it to what some hosts take part in. nil: all.
func (q *question) exchanges(a *args, p *period, hosts []netip.Addr, s shape) string {
	each := *q
	each.once, each.among = true, hosts
	if hosts != nil {
		each.terms = append(slices.Clone(q.terms), term{field: "host", addrs: hosts}) // it has no rank, so it does not say which end is near
	}
	return strings.Join(each.selects(a, p, s), " UNION ALL ")
}
