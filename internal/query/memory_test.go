package query

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// TestReads: a table is read up to a moment only when every place in the SQL says so, and nothing but AND follows it.
func TestReads(t *testing.T) {
	a := &args{}
	when := "time >= " + a.seconds(100) + " AND time < " + a.seconds(200)
	later := "time >= " + a.seconds(100) + " AND time < " + a.seconds(300)
	const always = uint64(math.MaxUint64)
	for sql, want := range map[string]map[string]uint64{
		"SELECT 1 FROM flow WHERE " + when:                                                                        {"flow": 200},
		"SELECT 1 FROM flow WHERE (" + when + " AND mark = 1) GROUP BY router":                                    {"flow": 200},
		"SELECT 1 FROM (SELECT 1 FROM coverage_1m FINAL WHERE " + when + ")":                                      {"coverage_1m": 200},
		"SELECT 1 FROM router_1m FINAL WHERE " + when + " AND x IN (SELECT x FROM router_1m WHERE " + later + ")": {"router_1m": 300},
		"SELECT 1 FROM router_1m WHERE " + when + " AND x IN (SELECT x FROM router_1m)":                           {"router_1m": always},
		"SELECT 1 FROM site_pair_1h WHERE ((" + when + ") OR (" + later + "))":                                    {"site_pair_1h": always},
		"SELECT 1 FROM flow WHERE " + when + " AND mark = 1 OR mark = 2":                                          {"flow": always},
		"SELECT 1 FROM flow WHERE (" + when + " AND (mark = 1 OR mark = 2)) GROUP BY mark OR mark":                {"flow": 200},
		"SELECT 1 FROM flow WHERE ((" + when + ") AND mark = 1 OR mark = 2)":                                      {"flow": always},
		"SELECT 1 FROM flow WHERE ((" + when + " AND mark = 1) AND if(x, y OR z, y))":                             {"flow": 200},
		"SELECT 1 FROM flow WHERE ((" + when + " AND (x OR y)) AND if(x, y, z) OR z)":                             {"flow": always},
		"SELECT x OR y FROM (SELECT 1 FROM flow WHERE " + when + ") WHERE x OR y":                                 {"flow": 200},
		"SELECT 1 FROM flow WHERE " + when + " + 5":                                                               {"flow": always},
		"SELECT 1 FROM flow WHERE NOT (" + when + ")":                                                             {"flow": always},
		"SELECT 1 FROM flow WHERE time >= " + a.seconds(100):                                                      {"flow": always},
		"SELECT 1 FROM flow WHERE " + when + " OR mark = 1":                                                       {"flow": always},
		"SELECT 1 FROM router_state FINAL WHERE " + when:                                                          {"router_state": always},
		"SELECT 1 FROM flow_extra WHERE " + when:                                                                  {},
	} {
		got := reads(sql, a)
		if len(got) != len(want) {
			t.Errorf("%s: %v, want %v", sql, got, want)
		}
		for table, until := range want {
			if got[table] != until {
				t.Errorf("%s: %s up to %d, want %d", sql, table, got[table], until)
			}
		}
	}
}

// TestQuestionsAreHeld: the statements of a chart end with its period. Else each batch of new flows would end its answer.
func TestQuestionsAreHeld(t *testing.T) {
	q := querier(nil, settings())
	for _, by := range []string{"near.host", "near.site", "app", "far.provider", "service"} {
		for _, terms := range [][]model.Term{nil, {is("site", "101")}, {is("label", "101")}, {is("group", "101")}, {is("host", "198.18.2.10")}, {is("router", "305")}} {
			for _, hosts := range []bool{false, true} {
				view := model.ViewFor("counted", terms)
				qu, err := q.question(t.Context(), operator, model.Question{View: view, GroupBy: []string{by}}, terms, "")
				if err != nil {
					t.Fatal(err)
				}
				qu.hosts = hosts
				if err := qu.prepare(); err != nil {
					t.Fatal(err)
				}
				p := qu.plan(&kept{since: map[string]int64{}, begin: at(0, 0).UnixMilli()}, at(12, 0), at(13, 7))
				a := &args{}
				for _, sql := range qu.selects(a, p, shape{keys: qu.by}) {
					for table, until := range reads(sql, a) {
						if until > uint64(at(13, 7).Unix()) {
							t.Errorf("%s of %v, hosts %v: %s has no end in %s", by, terms, hosts, table, sql)
						}
					}
				}
			}
		}
	}
}

// TestEveryTableIsKnown: the memory looks at the parts of every table that has some.
func TestEveryTableIsKnown(t *testing.T) {
	p := database(t)
	healthy(t, p, at(12, 0), at(12, 10), nil)
	q := querier(p, settings())
	look := q.nextLook(t.Context())
	<-look.done
	if got := look.parts["coverage_1m"]; look.err != nil || len(got) != 2 || got[0].rows != 80 || got[0].since != uint64(at(12, 0).Unix()) {
		t.Errorf("%+v %v", look.parts, look.err)
	}
	var name proto.ColStr
	err := q.ask(t.Context(), "SELECT name FROM system.tables WHERE database = currentDatabase() AND engine LIKE '%MergeTree' AND name != 'migration'", &args{}, proto.Results{{Name: "name", Data: &name}}, func(rows int) error {
		for i := range rows {
			if _, ok := tables[name.Row(i)]; !ok {
				t.Errorf("the table %s is not known", name.Row(i))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

const countFlows = "SELECT n, sleep(2) AS s FROM (SELECT count() AS n FROM flow)"

// count asks how many flows there are, slowly, and gives what it got.
func (q *Querier) count(ctx context.Context) (n uint64, err error) {
	var rows proto.ColUInt64
	var s proto.ColUInt8
	err = q.ask(ctx, countFlows, &args{}, proto.Results{{Name: "n", Data: &rows}, {Name: "s", Data: &s}}, func(int) error { n = rows.Row(0); return nil })
	return n, err
}

// running is how many of these questions the database works on.
func running(t *testing.T, p *chpool.Pool) uint64 {
	t.Helper()
	n, err := chdb.Number(t.Context(), p, "SELECT count() AS n FROM system.processes WHERE current_database = currentDatabase() AND query LIKE '%sleep(2)%' AND query NOT LIKE '%system.processes%'")
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// waitFor says whether so many need one answer.
func (q *Querier) waitFor(n int) bool {
	q.memory.mu.Lock()
	defer q.memory.mu.Unlock()
	for _, x := range q.memory.said {
		if x.waiting == n {
			return true
		}
	}
	return false
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(what)
		}
	}
}

// TestOneFlight: many ask the same, and the database hears it once. The one who began it leaves, and the others still get their answer. When
// all leave, the database stops.
func TestOneFlight(t *testing.T) {
	p, s := testdb.ClickHouse(t), settings() // not beside the others: the question must still run when they join it
	insert := func() {
		if err := chdb.Exec(t.Context(), p, "INSERT INTO flow (time) VALUES ('2026-12-26 10:00:00')"); err != nil {
			t.Fatal(err)
		}
	}
	insert()
	q := querier(p, s)
	heard := func(n uint64) func() bool { return func() bool { return running(t, p) == n } }
	first, leave := context.WithTimeout(t.Context(), 20*time.Second)
	defer leave()
	left := make(chan error, 1)
	go func() { _, err := q.count(q.arrived(first)); left <- err }()
	until(t, "the first question did not begin", heard(1))
	var got atomic.Int64
	others := make(chan error, 5)
	for range cap(others) {
		go func() {
			n, err := q.count(q.arrived(t.Context()))
			got.Add(int64(n))
			others <- err
		}()
	}
	until(t, "the others do not wait", func() bool { return q.waitFor(1 + cap(others)) })
	leave()
	if err := <-left; !errors.Is(err, context.Canceled) {
		t.Errorf("the one who left got %v", err)
	}
	for range cap(others) {
		if err := <-others; err != nil {
			t.Error(err)
		}
	}
	if got.Load() != int64(cap(others)) {
		t.Errorf("the others counted %d flows, want 1 each", got.Load())
	}
	insert()
	if n, err := q.count(q.arrived(t.Context())); n != 2 || err != nil {
		t.Errorf("after another flow: %d, %v", n, err)
	}
	insert()
	alone, leave := context.WithCancel(t.Context())
	defer leave()
	go func() { _, err := q.count(q.arrived(alone)); left <- err }()
	until(t, "the last question did not begin", heard(1))
	leave()
	if err := <-left; !errors.Is(err, context.Canceled) {
		t.Errorf("the one who left alone got %v", err)
	}
	until(t, "the database goes on, and nobody waits", heard(0))
}

// TestMemoryHasALimit: old answers go when there are too many bytes, and a long answer is not kept.
func TestMemoryHasALimit(t *testing.T) {
	m := &memory{}
	for i := range 100 {
		x, first := m.enter([32]byte{byte(i)})
		if !first {
			t.Fatal("nobody asked this before")
		}
		x.whole, x.size = true, maxSaid/10
		m.close(x)
	}
	if m.size > maxSaid || len(m.said) != 10 || len(m.kept) != 10 {
		t.Errorf("%d bytes, %d and %d answers", m.size, len(m.said), len(m.kept))
	}
	if _, first := m.enter([32]byte{99}); first {
		t.Error("the newest answer is gone")
	}
	if _, first := m.enter([32]byte{0}); !first {
		t.Error("the oldest answer is still there")
	}
	p := database(t)
	q := querier(p, settings())
	if err := chdb.Exec(t.Context(), p, "INSERT INTO flow (time) SELECT '2026-12-26 10:00:00' FROM numbers(100)"); err != nil {
		t.Fatal(err)
	}
	var text proto.ColStr
	size := 0
	for range 2 {
		err := q.ask(q.arrived(t.Context()), "SELECT repeat('x', 200000) AS x FROM flow", &args{}, proto.Results{{Name: "x", Data: &text}}, func(rows int) error {
			size += len(strings.Repeat("x", rows))
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if size != 200 || q.memory.size != 0 {
		t.Errorf("%d rows, and %d bytes are kept", size, q.memory.size)
	}
}

// TestAFaultInTheMiddle: a question that stops in the middle of a result leaves nothing of it to the next one.
func TestAFaultInTheMiddle(t *testing.T) {
	p := database(t)
	q := querier(p, settings())
	var n proto.ColUInt64
	stopped := errors.New("the disk of the export is full")
	for range 3 {
		err := q.ask(t.Context(), "SELECT number AS n FROM numbers(1000000)", &args{}, proto.Results{{Name: "n", Data: &n}}, func(int) error { return stopped })
		if !errors.Is(err, stopped) {
			t.Fatal(err)
		}
		var other proto.ColUInt64
		got := uint64(0)
		err = q.ask(t.Context(), "SELECT toUInt64(7) AS other", &args{}, proto.Results{{Name: "other", Data: &other}}, func(int) error { got = other.Row(0); return nil })
		if err != nil || got != 7 {
			t.Fatalf("the next question got %d, %v", got, err)
		}
	}
}

// TestAFlightThatFails: the one who asks has too little time. Those who wait ask again, one for all of them, and get their answer.
func TestAFlightThatFails(t *testing.T) {
	p := testdb.ClickHouse(t) // not beside the others: see TestOneFlight
	if err := chdb.Exec(t.Context(), p, "INSERT INTO flow (time) VALUES ('2026-12-26 10:00:00')"); err != nil {
		t.Fatal(err)
	}
	q := querier(p, settings())
	hurried, leave := context.WithTimeout(t.Context(), time.Second)
	defer leave()
	failed := make(chan error, 1)
	go func() { _, err := q.count(q.arrived(hurried)); failed <- err }()
	until(t, "the first question did not begin", func() bool { return running(t, p) == 1 })
	others := make(chan uint64, 5)
	for range cap(others) {
		go func() {
			n, err := q.count(q.arrived(t.Context()))
			if err != nil {
				t.Error(err)
			}
			others <- n
		}()
	}
	if err := <-failed; err == nil {
		t.Error("an answer of two seconds came within one")
	}
	most, sum := uint64(0), uint64(0)
	for left := cap(others); left > 0; {
		select {
		case n := <-others:
			sum += n
			left--
		default:
			most = max(most, running(t, p))
		}
	}
	if most > 2 || sum != uint64(cap(others)) { // the one that failed can still be on its way out
		t.Errorf("%d ran at once, want 2 at most, and all counted %d", most, sum)
	}
}
