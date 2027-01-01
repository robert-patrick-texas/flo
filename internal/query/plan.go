package query

import (
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// table is one table of the flow database, and family is a summary with its steps, the longest first, and the records
// last: they can answer whatever a summary can.
type table struct {
	name  string
	step  int64 // ms. 0: records
	month bool  // a partition is a month, else a day
}

type family []*table

var (
	flow       = &table{name: "flow"}
	records    = family{flow}
	sitePairs  = family{{"site_pair_1h", hour, true}, {"site_pair_1m", minute, false}, flow}
	rangePairs = family{{"range_pair_1h", hour, true}, {"range_pair_5m", 5 * minute, false}, flow}
	outside    = family{{"outside_1h", hour, true}, {"outside_5m", 5 * minute, false}, flow}
	lines      = family{{"interface_1h", hour, true}, {"interface_1m", minute, false}, flow}
	hosts5m    = family{{"host_5m", 5 * minute, false}, flow}
)

const (
	minute = int64(60_000)
	hour   = 60 * minute
	day    = 24 * hour
)

// longest is what a record can last: its amounts are spread over an hour at most (model.Record.Span).
const longest = hour

type span struct{ from, to int64 } // ms

type piece struct {
	t     *table
	spans []span
	late  bool // only the records that flo-worker has not counted yet
}

// period is one stretch of time and what is read for it. from and to can grow to whole steps of a table.
type period struct {
	from, to int64
	pieces   []piece
	uneven   bool  // not of the length of the period that it is compared with
	lacks    bool  // a note says what is missing
	first    int64 // when the oldest data begins: see filled
	notes    []string
	cov      *coverage
}

// NotYet says of a period why nothing is known of it.
const NotYet = "This period begins after the newest full minute, so no amount of it is known yet."

// filled is the part of a period that can have data. A question that reads each step by itself has a SELECT for each change of the clocks:
// with those of 56 years it is too long for the database.
func (p *period) filled() *period {
	x := *p
	x.from, x.pieces = max(p.from, min(p.first, p.to-minute)), nil
	for _, at := range p.pieces {
		var spans []span
		for _, s := range at.spans {
			if s.from = max(s.from, x.from); s.from < s.to {
				spans = append(spans, s)
			}
		}
		if len(spans) > 0 {
			x.pieces = append(x.pieces, piece{at.t, spans, at.late})
		}
	}
	return &x
}

type planner struct {
	family family
	kept   *kept
	p      *period
	cuts   []int64
	mixed  bool
	zone   *time.Location
}

// plan chooses what to read for a period: whole steps from the summary that fits its length, and the ends from a finer
// one that is still kept (contract/query.md, "Which table").
func (q *question) plan(k *kept, from, to time.Time) *period {
	p := &period{from: from.UnixMilli(), to: to.UnixMilli()}
	if (q.parts != 0 || q.points) && slices.ContainsFunc(offsets(q.zone, p.from, p.to), func(o offset) bool { return o.ahead%hour != 0 }) {
		if q.parts = hour / 4; q.ofPairs() {
			q.family = records // a day begins inside an hour of the table
		}
	}
	pl := &planner{family: q.family, kept: q.keptOf(k), p: p, zone: q.zone}
	switch {
	case p.from == p.to && q.onlyTables():
		p.notes = append(p.notes, "The traffic by server of this period is not counted yet.")
	case p.from == p.to:
		p.notes = append(p.notes, NotYet)
	}
	if q.view == apitypes.QueryViewInterface && len(q.family) > 1 {
		pl.cuts = q.cuts(p.from, p.to)
	}
	level := 0
	for level+1 < len(q.family)-1 && (p.to-p.from <= 3*day || (q.parts != 0 && q.parts < q.family[level].step)) {
		level++
	}
	a, b := p.from, p.to
	last := len(q.family) - 1
	if until := min(q.until, b); until > a && level < last && !q.ofPairs() { // Host pairs have the addresses
		have := min(max(a, k.since[flow.name]), until)
		switch {
		case have <= a:
		case q.family[0] == hosts5m[0]: // the summary does not have this host
			p.notes = append(p.notes, "This host is in a range that is newer than the start of this period. Its older records have expired. The period begins at "+pl.day(have)+".")
			p.from = have
		default:
			p.notes = append(p.notes, "Flows from before "+pl.day(have)+" are counted in the range around each new range: their records have expired.")
			pl.cover(a, have, level)
		}
		if have < until {
			p.notes = append(p.notes, "A range is newer than the start of this period. Up to "+pl.day(until)+" its flows are found by their addresses, in the records.")
		}
		pl.cover(have, until, last)
		a = until
	}
	switch {
	case q.ofServers():
		pl.servers(q, a, b, level)
	case q.ofPairs():
		pl.pairs(q, a, b)
	default:
		pl.cover(a, b, level)
	}
	if len(p.pieces) == 0 {
		p.from = min(p.from, p.to)
		p.pieces = []piece{{t: flow, spans: []span{{0, 0}}}} // nothing is kept: a SELECT that finds nothing
	}
	if pl.mixed {
		p.notes = append(p.notes, "A router gave its interfaces new numbers in this period, and the records have expired. In that hour or minute the figures of two interfaces are mixed.")
	}
	return p
}

// day writes a moment, with its year when the period ends in another one.
func (pl *planner) day(ms int64) string {
	at := time.UnixMilli(ms).In(pl.zone)
	if at.Year() != time.UnixMilli(pl.p.to).In(pl.zone).Year() {
		return at.Format("January 2, 2006, 15:04")
	}
	return at.Format("January 2, 15:04")
}

func (pl *planner) has(level int, at int64) bool {
	return level < len(pl.family) && pl.kept.since[pl.family[level].name] <= at
}

// cover reads [a, b) from one table of the family, and its ends from the next one.
func (pl *planner) cover(a, b int64, level int) {
	if a >= b {
		return
	}
	t := pl.family[level]
	if k := pl.kept.since[t.name]; a < k {
		gone := min(b, k)
		if level > 0 {
			pl.p.notes = append(pl.p.notes, "Detail before "+pl.day(gone)+" has expired. That part comes from the hourly summary.")
			pl.cover(a, gone, level-1)
		} else {
			pl.p.notes = append(pl.p.notes, "What this page needs is kept only since "+pl.day(k)+". It begins there.")
			pl.p.from = max(pl.p.from, gone)
		}
		if a = gone; a >= b {
			return
		}
	}
	if t.step == 0 {
		pl.add(t, a, b)
		return
	}
	lo, hi := (a+t.step-1)/t.step*t.step, b/t.step*t.step
	if lo > hi {
		if pl.has(level+1, a) {
			pl.cover(a, b, level+1)
			return
		}
		lo = hi // the period is inside one step: read all of it
		pl.p.from = min(pl.p.from, lo)
	}
	if a < lo {
		if pl.has(level+1, a) {
			pl.cover(a, lo, level+1)
		} else {
			lo -= t.step
			pl.p.from = min(pl.p.from, lo)
		}
	}
	if hi < b {
		if pl.has(level+1, hi) {
			pl.cover(hi, b, level+1)
		} else {
			hi += t.step
			pl.p.to = max(pl.p.to, hi)
		}
	}
	pl.whole(t, lo, hi, level)
}

// maxCuts is how many steps one question reads from a finer table because an index changed in them.
const maxCuts = 50

// whole adds whole steps of a table, without those in which an index began to mean another interface.
func (pl *planner) whole(t *table, lo, hi int64, level int) {
	done := 0
	for _, c := range pl.cuts {
		cell := c / t.step * t.step
		if cell < lo || cell >= hi || c == cell {
			continue
		}
		if done == maxCuts || !pl.has(level+1, cell) {
			pl.mixed = true
			continue
		}
		done++
		pl.add(t, lo, cell)
		pl.cover(cell, cell+t.step, level+1)
		lo = cell + t.step
	}
	pl.add(t, lo, hi)
}

func (pl *planner) add(t *table, a, b int64) {
	if a >= b {
		return
	}
	i := slices.IndexFunc(pl.p.pieces, func(x piece) bool { return x.t == t })
	if i < 0 {
		pl.p.pieces = append(pl.p.pieces, piece{t: t, spans: []span{{a, b}}})
		return
	}
	pl.p.pieces[i].spans = append(pl.p.pieces[i].spans, span{a, b})
}

// coarsest is the longest step that was read, in ms.
func (p *period) coarsest() int64 {
	step := int64(0)
	for _, x := range p.pieces {
		step = max(step, x.t.step)
	}
	return step
}

func (p *period) resolution() apitypes.InfoResolution {
	switch p.coarsest() {
	case 0:
		return apitypes.InfoResolutionRecords
	case minute:
		return apitypes.InfoResolutionMinute
	case hour:
		return apitypes.InfoResolutionHour
	}
	return apitypes.InfoResolutionN5Minutes
}
