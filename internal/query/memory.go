package query

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/contract"
)

// memory keeps what the database said for a short time. The panels of a page ask for the same coverage within a second, and people who
// look at the same page ask the same questions: the first one asks the database, and the others wait for that answer or find it here.
//
// It never gives an old answer. ClickHouse never changes a part of a table: an insert, a correction, a rebuild, a removal and a merge
// each make parts with new names. So each question reads the names of the parts first (nextLook), and an answer counts only while
// every table in its SQL is the same one, with the same parts. A part that begins after the period of the SQL does not matter, because no row of it is in the
// answer: else each batch of new flows would end all answers. The SQL with its values holds all else that an answer of the database
// depends on: the period, the sites, the ranges that a reader may not see. Names and words are added to it later, from the settings of
// the moment. One thing it does not notice: a part that came and went between the look and a later one. That is a late record in a
// month or a day that flod removes in the same minute.
type memory struct {
	mu   sync.Mutex
	said map[[32]byte]*said
	kept []*said // of said, those that are complete: the oldest first
	size int     // bytes of kept
	next *reading
	turn sync.Mutex // held by who reads the names of the parts
}

// said is one answer, or one that is on its way.
type said struct {
	key     [32]byte
	done    chan struct{} // closed when the database has said all
	blocks  []proto.Buffer
	size    int
	whole   bool // blocks hold all of it
	long    bool // it is too long to keep, so each one asks the database himself
	at      time.Time
	waiting int // who needs it, with the one who asked
	stop    context.CancelFunc
}

const (
	saidFor = time.Minute
	maxSaid = 256 << 20 // bytes of all answers
	maxOne  = 16 << 20  // bytes of one answer. A longer one, such as an export, is not kept
)

type momentKey struct{}

// arrived marks the moment in which a question came: from here on, flo reads what the tables are made of. Without it, ask goes to the
// database at any rate.
func (q *Querier) arrived(ctx context.Context) context.Context {
	return context.WithValue(ctx, momentKey{}, q.nextLook(ctx))
}

// tablePart is a piece of a table that never changes. since is its oldest row, in seconds. 0: the table does not go by time.
type tablePart struct {
	name        string
	rows, since uint64
}

// tables are all those that have parts: true for those whose parts know their oldest time.
var tables = tablesOf(contract.ClickHouse)

func tablesOf(files fs.FS) map[string]bool {
	made := regexp.MustCompile(`(?s)CREATE TABLE IF NOT EXISTS (\w+)\n.*?ENGINE = (\w+)([^;]*);`)
	out := map[string]bool{}
	list, err := fs.Glob(files, "clickhouse/*.sql")
	for _, name := range list {
		text, fault := fs.ReadFile(files, name)
		err = cmp.Or(err, fault)
		for _, m := range made.FindAllStringSubmatch(string(text), -1) {
			if strings.HasSuffix(m[2], "MergeTree") {
				out[m[1]] = regexp.MustCompile(`PARTITION BY toYYYYMM(DD)?\(time\)`).MatchString(m[3])
			}
		}
	}
	if err != nil {
		panic(err) // the files are inside the program
	}
	return out
}

var (
	// inSQL finds each table of a statement. heldTo finds those that are read up to a moment only: the condition stands right behind the
	// table. Its second group begins with what follows the condition.
	inSQL  = regexp.MustCompile(`\b(` + strings.Join(slices.Sorted(maps.Keys(tables)), "|") + `)\b`)
	heldTo = regexp.MustCompile(`^(?: FINAL| ARRAY JOIN \[in_if, out_if\] AS c_if, \[1, 2\] AS c_side)? WHERE (\(*)time >= toDateTime\(\{p\d+:Int64\}\) AND time < toDateTime\(\{p(\d+):Int64\}\)( AND |\)| GROUP BY |$)`)
)

// reads gives the tables that a statement reads, and up to which second. More than one place can read a table.
func reads(sql string, a *args) map[string]uint64 {
	out := map[string]uint64{}
	for _, at := range inSQL.FindAllStringIndex(sql, -1) {
		name, rest, until := sql[at[0]:at[1]], sql[at[1]:], uint64(math.MaxUint64)
		if m := heldTo.FindStringSubmatchIndex(rest); m != nil && tables[name] && always(rest[m[6]:], m[3]-m[2]) {
			if i, err := strconv.Atoi(rest[m[4]:m[5]]); err == nil && i < len(a.list) {
				if n, err := strconv.ParseUint(strings.Trim(a.list[i].Value, "'"), 10, 64); err == nil {
					until = n
				}
			}
		}
		out[name] = max(out[name], until)
	}
	return out
}

// always says that a condition holds for every row, whatever follows it: up to the end of its WHERE there is no OR beside it. It stands
// inside so many open brackets.
func always(rest string, open int) bool {
	depth, ground := 0, 0 // ground is the deepest bracket that the condition still stands in
	for i := range len(rest) {
		switch rest[i] {
		case '(':
			depth++
		case ')':
			if depth--; depth < -open {
				return true
			}
			ground = min(ground, depth)
		case ' ':
			if after := rest[i+1:]; depth == ground && strings.HasPrefix(after, "OR ") {
				return false
			} else if depth == -open && (strings.HasPrefix(after, "GROUP BY ") || strings.HasPrefix(after, "UNION ")) {
				return true
			}
		}
	}
	return true
}

// keyOf names a statement on the tables as they are. false: it is not one to keep.
func (q *Querier) keyOf(ctx context.Context, sql string, a *args, result proto.Results) (key [32]byte, ok bool) {
	came, _ := ctx.Value(momentKey{}).(*reading)
	if came == nil {
		return key, false
	}
	used := reads(sql, a)
	if len(used) == 0 {
		return key, false
	}
	select {
	case <-came.done:
	case <-ctx.Done():
	}
	if came.err != nil || ctx.Err() != nil {
		return key, false // the question itself will say what is wrong
	}
	h := sha256.New()
	write := func(s string) { fmt.Fprintf(h, "%d %s\n", len(s), s) }
	write(sql)
	for _, p := range a.list {
		write(p.Value)
	}
	for _, c := range result {
		write(c.Name + " " + string(c.Data.Type()))
	}
	for _, table := range slices.Sorted(maps.Keys(used)) {
		write(table)
		for _, p := range came.parts[table] {
			if p.since < used[table] {
				write(p.name + " " + strconv.FormatUint(p.rows, 10))
			}
		}
	}
	return [32]byte(h.Sum(nil)), true
}

// reading is one look at the names of all parts.
type reading struct {
	done  chan struct{}
	parts map[string][]tablePart
	err   error
}

// nextLook gives a look that has not begun. The one on its way can have missed what was stored since it began, so those who come
// while it runs share the next one. One look at a time is enough for everybody.
func (q *Querier) nextLook(ctx context.Context) *reading {
	m := &q.memory
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.next == nil {
		m.next = &reading{done: make(chan struct{})}
		go q.readParts(context.WithoutCancel(ctx), m.next)
	}
	return m.next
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
		since := "toUInt64(0)"
		if tables[t] {
			since = "toUInt64(toUnixTimestamp(min(time)))"
		}
		all = append(all, "SELECT '"+t+"' AS name, CAST(_part, 'String') AS part, count() AS n, "+since+" AS since FROM "+t+" GROUP BY part")
	}
	// A new table counts its parts from 1 again. Its own number stands beside them, as a part without a time.
	all = append(all, "SELECT name, 'table ' || toString(uuid), toUInt64(0), toUInt64(0) FROM system.tables WHERE database = currentDatabase()")
	var name, id proto.ColStr
	var rows, since proto.ColUInt64
	r.parts = map[string][]tablePart{}
	r.err = q.run(ctx, "SELECT name, part, n, since FROM ("+strings.Join(all, " UNION ALL ")+") ORDER BY name, part SETTINGS max_threads = 1", &args{},
		proto.Results{{Name: "name", Data: &name}, {Name: "part", Data: &id}, {Name: "n", Data: &rows}, {Name: "since", Data: &since}}, func(n int) error {
			for i := range n {
				r.parts[name.Row(i)] = append(r.parts[name.Row(i)], tablePart{id.Row(i), rows.Row(i), since.Row(i)})
			}
			return nil
		})
}

// enter gives the answer for a key, and true to the one who has to ask the database for it.
func (m *memory) enter(key [32]byte) (*said, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tidy(0)
	if x := m.said[key]; x != nil {
		x.waiting++
		return x, false
	}
	if m.said == nil {
		m.said = map[[32]byte]*said{}
	}
	x := &said{key: key, done: make(chan struct{}), waiting: 1}
	m.said[key] = x
	return x, true
}

// leave is for one who needs the answer no more. When nobody does, the database can stop.
func (m *memory) leave(x *said) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if x.waiting--; x.waiting == 0 {
		x.stop()
	}
}

// close ends an answer, and keeps it when it is whole.
func (m *memory) close(x *said) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if x.whole {
		m.tidy(x.size)
		x.at = time.Now()
		m.kept, m.size = append(m.kept, x), m.size+x.size
	} else {
		delete(m.said, x.key)
	}
	close(x.done)
}

// tidy removes what is too old, and the oldest answers until there is room for more bytes.
func (m *memory) tidy(more int) {
	for len(m.kept) > 0 && (time.Since(m.kept[0].at) >= saidFor || m.size+more > maxSaid) {
		delete(m.said, m.kept[0].key)
		m.size -= m.kept[0].size
		m.kept[0] = nil
		m.kept = m.kept[1:]
	}
}

// ask runs one SELECT, or gives what the database said to it a moment ago. each is called for every block of the result.
func (q *Querier) ask(ctx context.Context, sql string, a *args, result proto.Results, each func(rows int) error) error {
	key, ok := q.keyOf(ctx, sql, a, result)
	if !ok {
		return q.run(ctx, sql, a, result, each)
	}
	for {
		x, first := q.memory.enter(key)
		if first {
			return q.first(ctx, x, sql, a, result, each)
		}
		select {
		case <-x.done:
		case <-ctx.Done():
		}
		q.memory.leave(x)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case x.whole:
			return x.again(result, each)
		case x.long:
			return q.run(ctx, sql, a, result, each)
		}
		// The one who asked had a fault, or no more time. One of those who waited asks again, and the others wait for that one: all at once
		// would only be slower.
	}
}

// first asks the database for himself and for all who wait, and writes down what it says. The work goes on when he leaves and others
// wait. It never lasts longer than the time that he had.
func (q *Querier) first(ctx context.Context, x *said, sql string, a *args, result proto.Results, each func(rows int) error) error {
	work, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer stop()
	if end, has := ctx.Deadline(); has {
		var free context.CancelFunc
		work, free = context.WithDeadline(work, end)
		defer free()
	}
	x.stop = stop // nobody calls it before he leaves
	gone := func() bool { return ctx.Err() == context.Canceled }
	here := context.AfterFunc(ctx, func() {
		if gone() {
			q.memory.leave(x)
		}
	})
	defer here()
	keeps := true
	err := q.run(work, sql, a, result, func(rows int) error {
		if keeps && !x.write(result, rows) {
			keeps, x.long, x.blocks = false, true, nil
			q.memory.close(x) // the others need not wait for the end of it
		}
		if gone() {
			return nil // he left, and the others want the rest
		}
		return each(rows)
	})
	if keeps {
		x.whole = err == nil
		q.memory.close(x)
	}
	if err == nil && gone() {
		return context.Canceled // each did not see all
	}
	return err
}

// protocol is the form in which blocks are kept: any one, when it is the same for both ways.
const protocol = proto.Version

// write keeps a block. false: it cannot be kept.
func (x *said) write(result proto.Results, rows int) bool {
	var columns []proto.InputColumn
	for _, c := range result {
		data, ok := c.Data.(proto.ColInput)
		if !ok {
			return false
		}
		columns = append(columns, proto.InputColumn{Name: c.Name, Data: data})
	}
	var b proto.Buffer
	if err := (proto.Block{Columns: len(columns), Rows: rows}).EncodeRawBlock(&b, protocol, columns); err != nil {
		return false
	}
	x.blocks = append(x.blocks, b)
	x.size += len(b.Buf)
	return x.size <= maxOne
}

// again says it once more.
func (x *said) again(result proto.Results, each func(rows int) error) error {
	for _, b := range x.blocks {
		var block proto.Block
		if err := block.DecodeRawBlock(proto.NewReader(bytes.NewReader(b.Buf)), protocol, result); err != nil {
			return err
		}
		if err := each(block.Rows); err != nil {
			return err
		}
	}
	return nil
}
