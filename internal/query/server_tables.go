package query

import (
	"math"
	"net/http"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// The tables by server: contract/clickhouse/0505_servers.sql. flo-worker writes them a minute or two after the records. Two kinds of questions
// read them:
//
//   - one that is held to some servers reads the newest batches from the records, by the addresses of the servers. So nothing is missing, and
//     nothing counts twice;
//   - one with a row for each server cannot: the records do not name the server. It ends where the counting ends. A flow without a server is
//     in no such table, so these come from site_pair, less what the servers have.

var serverTables = family{{"server_1h", hour, true}, {"server_5m", 5 * minute, false}, flow}

// serverFacts are what these tables hold of a flow.
var serverFacts = append([]string{"server"}, pairFacts...)

func (t *table) ofServers() bool { return t == serverTables[0] || t == serverTables[1] }

func (q *question) ofServers() bool { return q.family[0] == serverTables[0] }

// countedServers finds from when on the servers of a question are counted. A question with a row for each server is refused while nothing is.
func (qu *question) countedServers() error {
	c, ids := qu.counts, qu.serverIDs()
	if len(ids) == 0 {
		for i := range qu.ix.servers.list {
			ids = append(ids, qu.ix.servers.list[i].Number)
		}
	}
	first := time.Time{}
	open := false
	for _, id := range ids {
		switch since := qu.ix.server(id).CountedSince; {
		case since.IsZero():
			open = true
		case first.IsZero() || since.Before(first):
			first = since
		}
	}
	never := !c.begun() || first.IsZero()
	switch {
	case !qu.has("server") && (never || open) && qu.wide:
		return tooWide
	case !qu.has("server") && (never || open):
		qu.family = records // they know the traffic of each server, as far back as they are kept
		return nil
	case len(qu.ix.servers.list) == 0:
		return apitypes.NotPossible("flo has no servers yet.", "An operator adds them under Definitions, Servers.")
	case never:
		return apitypes.Problem{Code: "not_possible", Status: http.StatusUnprocessableEntity, Title: "flo has not counted the traffic of the servers yet.", Next: "It begins within a few minutes. Collector health says how far it is. Or select one server, and group by something else."}
	}
	c.since = (first.UnixMilli() + 5*minute - 1) / (5 * minute) * (5 * minute)
	return nil
}

// tableEnd is where a question ends that only the tables by server can answer: the last whole 5 minutes that are counted. What a router sends later
// than that is in site_pair at once, and for a minute or two it stands under no server.
func (c *counts) tableEnd() int64 {
	return model.Settled(time.UnixMilli(c.until)).UnixMilli() / (5 * minute) * (5 * minute)
}

// onlyTables says that the records cannot help: they do not name the server of a flow.
func (q *question) onlyTables() bool {
	return q.ofServers() && (q.has("server") || q.heldTo() == nil || q.wide)
}

// serverIDs gives the servers that must be counted for an answer. In a chart by server these are the ones that each flow fits, and one that it leaves
// out can wait: later names it. Elsewhere it is every server that a term names. nil: all of them.
func (q *question) serverIDs() (out []uint32) {
	if q.has("server") {
		return q.heldTo()
	}
	for _, t := range q.terms {
		if t.field == "server" {
			out = append(out, t.ids...)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// heldTo gives the servers of a term that every flow of the question fits. nil: there is none, so flows without a server are in the question too.
func (q *question) heldTo() []uint32 {
	for _, t := range q.terms {
		if t.field == "server" && !t.not {
			return t.ids
		}
	}
	return nil
}

// keptOf is what the tables keep, for one question: the two by server begin where its servers are counted. An empty one says nothing here: with
// other tables it says that there never was such traffic.
func (q *question) keptOf(k *kept) *kept {
	if !q.ofServers() {
		return k
	}
	own := *k
	own.since = map[string]int64{flow.name: k.since[flow.name]}
	for i, t := range serverTables[:2] { // both are kept as long as the table by site with the same steps
		since := max(k.since[sitePairs[i].name], k.removed[t.name], q.counts.since)
		own.since[t.name] = (since + t.step - 1) / t.step * t.step
	}
	if q.onlyTables() {
		own.since[flow.name] = math.MaxInt64
	}
	return &own
}

// servers covers [a, b) for a question about servers.
func (pl *planner) servers(q *question, a, b int64, level int) {
	c, p := q.counts, pl.p
	if a < c.since && a < b {
		p.notes = append(p.notes, q.whose()+" counted since "+pl.day(c.since)+". What was before is not known, so the period begins there.")
		a = min(b, c.since)
		p.from = a
	}
	pl.later(q, a)
	if whole := pl.kept.since[serverTables[0].name]; level == 0 && a < whole && pl.has(1, a) { // the hour in which the counting began
		pl.cover(a, min(b, whole), 1)
		a = min(b, whole)
	}
	if c.stale {
		p.lacks = true
		p.notes = append(p.notes, "The servers changed or a collector is new, and flo counts the stored days again. Until that is done, amounts by server can be wrong.")
	}
	if q.onlyTables() {
		if end := c.tableEnd(); c.behind() && p.to >= end {
			p.lacks = true
			p.notes = append(p.notes, "flo has counted the traffic by server only up to "+pl.day(end)+". Collector health says more.")
		}
		pl.cover(a, b, level)
		return
	}
	if lo, hi := max(a, c.until), min(b, pl.kept.since[flow.name]); lo < hi {
		p.lacks = true
		p.notes = append(p.notes, "The traffic by server between "+pl.day(lo)+" and "+pl.day(hi)+" was never counted, and its records have expired.")
	}
	pl.counted(c, a, b, level)
	pl.uncounted()
}

// countedSince is from when on the server in the key of a row is counted, in ms. 0: the row has no server.
func (j *job) countedSince(keys []apitypes.Key) int64 {
	for i, k := range keys {
		if j.qu.by[i].field != "server" {
			continue
		}
		switch s := j.qu.ix.server(numbersIn(k.Id)); {
		case s == nil:
		case s.CountedSince.IsZero():
			return math.MaxInt64
		default:
			return s.CountedSince.UnixMilli()
		}
	}
	return 0
}

// notZero gives an amount of a server that is not counted for all of its time. Something is what was counted, and nothing is not known.
func notZero(v *float64) *float64 {
	if v != nil && *v == 0 {
		return nil
	}
	return v
}

// whose names the servers of a question for a note.
func (q *question) whose() string {
	ids := q.serverIDs()
	if len(ids) == 1 {
		return q.ix.server(ids[0]).Name + " is"
	}
	return "The servers are"
}

// later notes the servers whose counting begins later than the period. In a chart by server that is about each one, and else about those of the
// question.
func (pl *planner) later(q *question, a int64) {
	ids, all := q.serverIDs(), []string{}
	for i := range q.ix.servers.list {
		s := &q.ix.servers.list[i]
		if !q.has("server") && !slices.Contains(ids, s.Number) || !s.CountedSince.IsZero() && s.CountedSince.UnixMilli() <= a {
			continue
		}
		since := "not yet"
		if !s.CountedSince.IsZero() {
			since = "since " + pl.day(s.CountedSince.UnixMilli())
		}
		all = append(all, s.Name+" ("+since+")")
	}
	if len(all) == 0 {
		return
	}
	where := ""
	if q.has("server") && !q.both {
		where = ", and it shows under No server"
	}
	pl.p.lacks = true
	pl.p.notes = append(pl.p.notes, "Counted later than this period begins: "+format.Some(all, few)+". What they had before is not known"+where+".")
}

// bare says that flows without a server are in the question. A flow has one row in site_pair, and the same one here once more when it has a server:
// so what site_pair has, and the rows by server with their server, and less the same rows without it, are all flows with their servers.
func (q *question) bare() bool {
	return q.ofServers() && q.heldTo() == nil && !(q.both && q.has("server"))
}

// byServer reads whole steps of a table by server: one of the two rows of each flow.
func (b *builder) byServer(spans []span, s shape) (out []string) {
	if ids := b.q.heldTo(); ids != nil {
		list := b.a.ids(ids)
		return []string{b.summary(spans, s, and(in("server", list), "(direction = 2 OR far_server NOT IN "+list+")"))}
	}
	const once = "(direction = 2 OR far_server = 0)"
	if !b.q.bare() {
		return []string{b.summary(spans, s, once)}
	}
	b.twice = true
	pairs := &builder{q: b.q, a: b.a, t: sitePairs[slices.Index(serverTables, b.t)], p: b.p}
	return []string{b.summary(spans, s, once), pairs.summary(spans, s, "")}
}

// added gives an amount of a row. The second time a row is read, it is taken away: the sum of a group runs over and comes back.
func (b *builder) added(amount string) string {
	if b.twice {
		return "if(c_none, bitNot(" + amount + ") + 1, " + amount + ")"
	}
	return amount
}

// notBelow holds a sum at 0. Where a correction changed one table and not yet the other, more is taken away than is there. The answer has a note
// about that then.
func (q *question) notBelow(sum string) string {
	if q.bare() {
		return "toUInt64(greatest(toInt64(" + sum + "), 0))"
	}
	return sum
}

// some leaves out the rows of which all was taken away: every flow in them has a server.
func (q *question) some() string {
	if q.bare() {
		return " HAVING sum(b) != 0 OR sum(p) != 0 OR sum(f) != 0"
	}
	return ""
}

// serverColumn gives the server of one end, in a table by server or in the one that stands for flows without a server.
func (b *builder) serverColumn(side string) string {
	if !b.t.ofServers() {
		return "toUInt32(0)"
	}
	mine := map[string]string{"src": "server, far_server", "dst": "far_server, server"}[side]
	if b.twice {
		return "if(c_none, 0, if(direction = 2, " + mine + "))"
	}
	return "if(direction = 2, " + mine + ")"
}
