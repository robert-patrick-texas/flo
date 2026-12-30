package query

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/contract"
)

// tablePart is a piece of a table that never changes. since is its oldest row, in seconds. 0: the table does not go by time.
type tablePart struct {
	name        string
	rows, since uint64
	mark        mark128
}

// mark128 stands for the rows of some parts. The marks of two pieces add up to the one of both, whichever comes first.
type mark128 [2]uint64

func (m *mark128) add(x mark128) { m[0], m[1] = m[0]+x[0], m[1]+x[1] }

func markOf(name string, rows uint64) mark128 {
	h := sha256.Sum256([]byte(name + " " + strconv.FormatUint(rows, 10)))
	return mark128{binary.LittleEndian.Uint64(h[:8]), binary.LittleEndian.Uint64(h[8:16])}
}

// tableKind is what the memory knows of a table that has parts.
type tableKind struct {
	byTime bool // its parts know their oldest time
	keeps  bool // a merge keeps every row
	sums   bool // a merge adds up rows with one key, so every sum stays
}

// tables are all those that have parts.
var tables = tablesOf(contract.ClickHouse)

func tablesOf(files fs.FS) map[string]tableKind {
	made := regexp.MustCompile(`(?s)CREATE TABLE IF NOT EXISTS (\w+)\n.*?ENGINE = (\w+)([^;]*);`)
	out := map[string]tableKind{}
	list, err := fs.Glob(files, "clickhouse/*.sql")
	for _, name := range list {
		text, fault := fs.ReadFile(files, name)
		err = cmp.Or(err, fault)
		for _, m := range made.FindAllStringSubmatch(string(text), -1) {
			if strings.HasSuffix(m[2], "MergeTree") {
				out[m[1]] = tableKind{byTime: regexp.MustCompile(`PARTITION BY toYYYYMM(DD)?\(time\)`).MatchString(m[3]), keeps: m[2] == "MergeTree", sums: m[2] == "SummingMergeTree"}
			}
		}
	}
	if err != nil {
		panic(err) // the files are inside the program
	}
	return out
}

// readParts reads the names. The database knows them, and the number of rows of each part, without reading a row.
func (q *Querier) readParts(ctx context.Context, r *reading) {
	defer close(r.done)
	m := &q.memory
	m.turn.Lock()
	defer m.turn.Unlock()
	m.mu.Lock()
	m.next = nil
	m.mu.Unlock()
	ctx, stop := context.WithTimeout(ctx, newestTime)
	defer stop()
	var all []string
	for _, t := range slices.Sorted(maps.Keys(tables)) {
		times := "toUInt64(0) AS since, toUInt64(0) AS until"
		if tables[t].byTime {
			times = "toUInt64(toUnixTimestamp(min(time))) AS since, toUInt64(toUnixTimestamp(max(time))) AS until"
		}
		all = append(all, "SELECT '"+t+"' AS name, CAST(_part, 'String') AS part, count() AS n, "+times+" FROM "+t+" GROUP BY part")
	}
	// A new table counts its parts from 1 again. Its own number stands beside them, as a part without a time.
	all = append(all, "SELECT name, '"+tablePrefix+"' || toString(uuid), toUInt64(0), toUInt64(0), toUInt64(0) FROM system.tables WHERE database = currentDatabase()",
		// Parts of the records and of the summaries that went early: the oldest ones first. What comes late can fill such a part again. One
		// that is still to come went while the clock was ahead, and says nothing of the data of now.
		"SELECT '"+removedParts+"', CAST(table, 'String'), toUInt64(0), toUInt64(0), toUInt64(toUnixTimestamp(max(until))) FROM removed_part WHERE until <= "+strconv.FormatInt(q.o.Clock.Now().Add(24*time.Hour).Unix(), 10)+" GROUP BY table",
		"SELECT '"+halfDays+"', '', toUInt64(0), toUInt64(toUnixTimestamp(min(begin))), toUInt64(toUnixTimestamp(max(end))) FROM half_day GROUP BY day")
	var name, id proto.ColStr
	var rows, since, until proto.ColUInt64
	r.parts, r.times, r.removed = map[string][]tablePart{}, map[string]span{}, map[string]int64{}
	r.err = q.run(ctx, "SELECT name, part, n, since, until FROM ("+strings.Join(all, " UNION ALL ")+") ORDER BY name, part SETTINGS max_threads = 1", &args{},
		proto.Results{{Name: "name", Data: &name}, {Name: "part", Data: &id}, {Name: "n", Data: &rows}, {Name: "since", Data: &since}, {Name: "until", Data: &until}}, func(n int) error {
			for i := range n {
				x := span{int64(since.Row(i)) * 1000, int64(until.Row(i)) * 1000}
				switch t := name.Row(i); t {
				case removedParts:
					r.removed[id.Row(i)] = x.to
					continue
				case halfDays:
					r.half = append(r.half, x)
					continue
				default:
					r.see(t, x)
				}
				p := tablePart{name: id.Row(i), rows: rows.Row(i), since: since.Row(i)}
				p.mark = markOf(p.name, p.rows)
				r.parts[name.Row(i)] = append(r.parts[name.Row(i)], p)
			}
			return nil
		})
	if r.err != nil {
		return
	}
	if m.grew == nil {
		m.grew = map[string]*grown{}
	}
	for t, kind := range tables {
		if kind.byTime && (kind.keeps || kind.sums) {
			m.grew[t] = m.grew[t].next(r.parts[t], kind)
			r.parts[t] = m.grew[t].pieces()
		}
	}
}

// The rows of a look that are about no part, and what stands before the number of a table.
const removedParts, halfDays, tablePrefix = "removed parts", "half days", "table "

// see widens the time that a table has rows of.
func (r *reading) see(table string, x span) {
	if x.to == 0 {
		return
	}
	if all, ok := r.times[table]; ok {
		x = span{min(x.from, all.from), max(x.to, all.to)}
	}
	r.times[table] = x
}

// grown is what flo knows of the parts of a table from the look before. ClickHouse joins the small parts of new flows all the time. The rows
// stay the same, and only the names change. So a joined part keeps the marks of those that went into it, and the answers that were read from
// them stay good.
//
// A part is named by its partition and the numbers of its first and last insert, such as 20261227_101_105_1. An insert takes the next number of
// the table, in whichever partition. So flo knows all that went into 101 to 105 when it saw each of these numbers before: in a part that is
// inside, or as an insert into another partition. A number that it never saw can be an insert that came and was joined between two looks. Then the
// part is new.
type grown struct {
	table   string // the number of the table itself
	parts   map[string]*grownPart
	inserts map[int64]string // the partition of each insert that flo saw by itself
	newest  uint64
}

type grownPart struct {
	partition, change string // change is that of an ALTER: such a part has other rows
	first, last       int64
	rows              uint64
	pieces            map[uint64]mark128 // by the time of their oldest row
}

var partName = regexp.MustCompile(`^(\d+)_(\d+)_(\d+)_\d+(?:_(\d+))?$`)

// mostInserts is how many numbers of inserts flo remembers for a table: more than eight hours of them.
const mostInserts = 10_000

// next takes a new look. g is the one before, or nil.
func (g *grown) next(list []tablePart, kind tableKind) *grown {
	out := &grown{parts: map[string]*grownPart{}, inserts: map[int64]string{}}
	for _, p := range list {
		if strings.HasPrefix(p.name, tablePrefix) {
			out.table = p.name
		}
		out.newest = max(out.newest, p.since)
	}
	if g == nil || g.table != out.table {
		g = &grown{}
	}
	maps.Copy(out.inserts, g.inserts)
	var highest int64
	for _, p := range list {
		if was := g.parts[p.name]; was != nil && was.rows == p.rows {
			out.parts[p.name], highest = was, max(highest, was.last)
			continue
		}
		x := &grownPart{rows: p.rows, pieces: map[uint64]mark128{p.since: p.mark}}
		if m := partName.FindStringSubmatch(p.name); m != nil {
			x.partition, x.change = m[1], m[4]
			x.first, _ = strconv.ParseInt(m[2], 10, 64)
			x.last, _ = strconv.ParseInt(m[3], 10, 64)
			if x.first == x.last {
				out.inserts[x.first] = x.partition
			}
		}
		out.parts[p.name], highest = x, max(highest, x.last)
	}
	for name, x := range out.parts {
		if g.parts[name] != x && x.first < x.last {
			x.join(g, out, kind)
		}
	}
	if len(out.inserts) > 2*mostInserts {
		maps.DeleteFunc(out.inserts, func(n int64, _ string) bool { return n < highest-mostInserts })
	}
	return out
}

// join gives a part the pieces of those that went into it, when flo knows all of them.
func (x *grownPart) join(before, now *grown, kind tableKind) {
	inside := []*grownPart{}
	for _, was := range before.parts {
		if was.partition == x.partition && was.change == x.change && was.first >= x.first && was.last <= x.last && was.last > 0 {
			inside = append(inside, was)
		}
	}
	slices.SortFunc(inside, func(a, b *grownPart) int { return cmp.Compare(a.first, b.first) })
	pieces, rows, at := map[uint64]mark128{}, uint64(0), x.first
	elsewhere := func(until int64) bool { // the numbers from at to until are inserts into other partitions
		for ; at < until; at++ {
			if p, seen := now.inserts[at]; !seen || p == x.partition {
				return false
			}
		}
		return true
	}
	for _, was := range inside {
		if !elsewhere(was.first) {
			return
		}
		at, rows = was.last+1, rows+was.rows
		for since, m := range was.pieces {
			since = now.coarse(since)
			sum := pieces[since]
			sum.add(m)
			pieces[since] = sum
		}
	}
	if elsewhere(x.last+1) && (rows == x.rows || kind.sums && rows > x.rows) {
		x.pieces = pieces
	}
}

// coarse is the time under which a piece is kept: its minute, and its hour when it is old. A part of a day is then a few dozen pieces.
// An earlier time than the true one is never wrong: the piece then counts for a question that it does not touch.
func (g *grown) coarse(since uint64) uint64 {
	if since+3600 < g.newest {
		return since / 3600 * 3600
	}
	return since / 60 * 60
}

func (g *grown) pieces() []tablePart {
	out := []tablePart{{name: g.table, mark: markOf(g.table, 0)}}
	for name, x := range g.parts {
		for since, m := range x.pieces {
			out = append(out, tablePart{name: name, rows: x.rows, since: since, mark: m})
		}
	}
	return out
}
