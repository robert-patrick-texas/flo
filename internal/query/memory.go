package query

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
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
// each make parts with new names. So each question reads the names of the parts first (partsOf), and an answer counts only while
// every table in its SQL has the same parts. The SQL with its values holds all else that an answer of the database depends on: the
// period, the sites, the ranges that a reader may not see. Names and words are added to it later, from the settings of the moment.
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
	whole   bool // blocks hold all of it. Else each one asks for himself
	at      time.Time
	waiting int
	stop    context.CancelFunc
}

const (
	saidFor  = time.Minute
	maxSaid  = 128 << 20 // bytes of all answers
	maxBlock = 4 << 20   // bytes of one answer. A longer one, such as an export, is not kept
)

// moment is the moment in which a question came: what the tables were made of then, or later.
type moment struct {
	mu    sync.Mutex
	parts map[string]string // by table
}

type momentKey struct{}

// arrived marks the beginning of a question. Without it, ask goes to the database at any rate.
func arrived(ctx context.Context) context.Context {
	return context.WithValue(ctx, momentKey{}, new(moment))
}

// tables are all those that have parts, and inSQL finds them in a statement.
var tables, inSQL = tablesOf(contract.ClickHouse)

func tablesOf(files fs.FS) (names []string, find *regexp.Regexp) {
	made := regexp.MustCompile(`(?s)CREATE TABLE IF NOT EXISTS (\w+)\n.*?ENGINE = (\w+)`)
	list, err := fs.Glob(files, "clickhouse/*.sql")
	for _, name := range list {
		text, fault := fs.ReadFile(files, name)
		if err == nil {
			err = fault
		}
		for _, m := range made.FindAllStringSubmatch(string(text), -1) {
			if strings.HasSuffix(m[2], "MergeTree") {
				names = append(names, m[1])
			}
		}
	}
	if err != nil {
		panic(err) // the files are inside the program
	}
	return names, regexp.MustCompile(`\b(` + strings.Join(names, "|") + `)\b`)
}

// keyOf names a statement on the tables as they are. false: it is not one to keep.
func (q *Querier) keyOf(ctx context.Context, sql string, a *args, result proto.Results) (key [32]byte, ok bool) {
	came, _ := ctx.Value(momentKey{}).(*moment)
	used := inSQL.FindAllString(sql, -1)
	if came == nil || len(used) == 0 {
		return key, false
	}
	came.mu.Lock()
	defer came.mu.Unlock()
	if came.parts == nil {
		parts, err := q.partsOf(ctx)
		if err != nil {
			return key, false // the question itself will say what is wrong
		}
		came.parts = parts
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
	slices.Sort(used)
	for _, table := range slices.Compact(used) {
		write(table + " " + came.parts[table])
	}
	return [32]byte(h.Sum(nil)), true
}

// reading is one look at the names of all parts.
type reading struct {
	done  chan struct{}
	parts map[string]string
	err   error
}

// partsOf says what each table is made of now. Those who come while a look is on its way share the next one: the one on its way can
// have missed what was stored since it began. So one look at a time is enough for everybody.
func (q *Querier) partsOf(ctx context.Context) (map[string]string, error) {
	m := &q.memory
	m.mu.Lock()
	r := m.next
	if r == nil {
		r = &reading{done: make(chan struct{})}
		m.next = r
		go q.readParts(context.WithoutCancel(ctx), r)
	}
	m.mu.Unlock()
	select {
	case <-r.done:
		return r.parts, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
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
	for _, t := range tables {
		all = append(all, "SELECT '"+t+"' AS name, _part AS part, count() AS n FROM "+t+" GROUP BY part")
	}
	var name, parts proto.ColStr
	r.parts = map[string]string{}
	r.err = q.run(ctx, "SELECT name, hex(sipHash128(arraySort(groupArray((part, n))))) AS parts FROM ("+strings.Join(all, " UNION ALL ")+") GROUP BY name", &args{},
		proto.Results{{Name: "name", Data: &name}, {Name: "parts", Data: &parts}}, func(rows int) error {
			for i := range rows {
				r.parts[name.Row(i)] = parts.Row(i)
			}
			return nil
		})
}

// enter gives the answer for a key, and true to the one who has to ask the database for it.
func (m *memory) enter(key [32]byte, stop context.CancelFunc) (*said, bool) {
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
	x := &said{key: key, done: make(chan struct{}), waiting: 1, stop: stop}
	m.said[key] = x
	return x, true
}

// leave is for one who waits no more. When nobody waits, the database can stop.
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
	// The work goes on when the one who began it leaves and others wait. It never lasts longer than the time that he had.
	work, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer stop()
	if end, has := ctx.Deadline(); has {
		var free context.CancelFunc
		work, free = context.WithDeadline(work, end)
		defer free()
	}
	x, first := q.memory.enter(key, stop)
	if first {
		return q.first(ctx, work, x, sql, a, result, each)
	}
	select {
	case <-x.done:
		if x.whole {
			return x.again(result, each)
		}
		return q.run(ctx, sql, a, result, each)
	case <-ctx.Done():
		q.memory.leave(x)
		return ctx.Err()
	}
}

// first asks the database for himself and for all who wait, and writes down what it says.
func (q *Querier) first(ctx, work context.Context, x *said, sql string, a *args, result proto.Results, each func(rows int) error) error {
	defer q.memory.close(x)
	here := context.AfterFunc(ctx, func() {
		if ctx.Err() == context.Canceled {
			q.memory.leave(x)
		}
	})
	defer here()
	keeps := true
	err := q.run(work, sql, a, result, func(rows int) error {
		if keeps = keeps && x.write(result, rows); !keeps {
			x.blocks = nil
		}
		if ctx.Err() == context.Canceled {
			return nil // he left, and the others want the rest
		}
		return each(rows)
	})
	x.whole = keeps && err == nil
	if err == nil && ctx.Err() == context.Canceled {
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
	return x.size <= maxBlock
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
