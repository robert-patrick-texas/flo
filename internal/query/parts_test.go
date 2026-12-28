package query

import (
	"context"
	"errors"
	"testing"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/chdb"
)

// marks adds up what a table holds before a moment, as the key of an answer does.
func marks(g *grown, until uint64) (all mark128) {
	for _, p := range g.pieces() {
		if p.since < until {
			all.add(p.mark)
		}
	}
	return all
}

// TestJoinedParts: a merge of parts that flo knew changes nothing. Everything that can bring or take a row does.
func TestJoinedParts(t *testing.T) {
	const table, noon, end = "table 1", 43_200, 43_800
	flows, sums := tableKind{byTime: true, keeps: true}, tableKind{byTime: true, sums: true}
	look := func(list ...tablePart) []tablePart {
		out := []tablePart{{name: table}}
		for _, p := range list {
			p.mark = markOf(p.name, p.rows)
			out = append(out, p)
		}
		return out
	}
	part := func(name string, rows, since uint64) tablePart {
		return tablePart{name: name, rows: rows, since: since}
	}
	old, a, b := part("20261226_1_90_7", 900, 3600), part("20261226_91_91_0", 10, noon), part("20261226_92_92_0", 20, noon+61)
	late, other := part("20261226_93_93_0", 5, end+30), part("20261225_93_93_0", 7, 100)
	for name, c := range map[string]struct {
		before, then []tablePart
		kind         tableKind
		same         bool
	}{
		"nothing happened":                      {look(old, a), look(old, a), flows, true},
		"known parts are joined":                {look(old, a, b), look(old, part("20261226_91_92_1", 30, noon)), flows, true},
		"all of them are joined":                {look(old, a, b), look(part("20261226_1_92_8", 930, 3600)), flows, true},
		"joined with one that begins later":     {look(old, a, late, part("20261226_92_92_0", 20, noon)), look(part("20261226_1_93_8", 935, 3600)), flows, true},
		"rows with one key are added up":        {look(old, a, b), look(part("20261226_1_92_8", 911, 3600)), sums, true},
		"an insert into another day is between": {look(old, a, b, other, part("20261226_94_94_0", 1, noon)), look(part("20261226_1_94_8", 931, 3600), other), flows, true},
		"a new part":                            {look(old, a), look(old, a, b), flows, false},
		"a new part that begins later":          {look(old, a), look(old, a, late), flows, true},
		"joined with one that nobody saw":       {look(old, a), look(part("20261226_1_92_8", 930, 3600)), flows, false},
		"the unseen one is between":             {look(old, a, part("20261226_93_93_0", 5, noon)), look(part("20261226_1_93_8", 935, 3600)), flows, false},
		"the unseen one has the first number":   {look(a, b), look(part("20261226_90_92_1", 31, noon)), flows, false},
		"added up with one that nobody saw":     {look(old, a), look(part("20261226_1_92_8", 905, 3600)), sums, false},
		"other rows under the same name":        {look(old, a), look(old, part("20261226_91_91_0", 11, noon)), flows, false},
		"rows are gone":                         {look(old, a, b), look(part("20261226_1_92_8", 929, 3600)), flows, false},
		"more rows than went in":                {look(old, a, b), look(part("20261226_1_92_8", 931, 3600)), sums, false},
		"an ALTER":                              {look(old, a), look(part("20261226_1_90_7_92", 900, 3600), part("20261226_91_91_0_92", 10, noon)), flows, false},
		"an ALTER, and joined":                  {look(old, a), look(part("20261226_1_91_8_92", 910, 3600)), flows, false},
		"a part is gone":                        {look(old, a), look(old), flows, false},
		"another day":                           {look(old, a, b), look(old, part("20261225_91_92_1", 30, noon)), flows, false},
		"another table with the same parts":     {look(old, a), append(look(old, a)[1:], tablePart{name: "table 2"}), flows, false},
	} {
		g := (*grown)(nil).next(c.before, c.kind)
		if again := g.next(c.then, c.kind); (marks(g, end) == marks(again, end)) != c.same {
			t.Errorf("%s: the same %v, want %v", name, !c.same, c.same)
		} else if third := again.next(c.then, c.kind); marks(third, end) != marks(again, end) {
			t.Errorf("%s: one more look changes it", name)
		}
	}
}

// TestPiecesStayFew: a day of batches every three seconds, that ClickHouse joins, is a few dozen pieces. An answer about the morning stays good.
func TestPiecesStayFew(t *testing.T) {
	kind, day := tableKind{byTime: true, keeps: true}, uint64(20_000*86400)
	list, rows := []tablePart{{name: "table 1"}, {name: "20261226_1_1_0", rows: 1, since: day}}, uint64(1)
	g := (*grown)(nil).next(list, kind)
	morning := marks(g, day+3600)
	for n := int64(2); n < 25_000; n++ {
		since := day + uint64(n)*3
		list = append(list, tablePart{name: "20261226_" + itoa(n) + "_" + itoa(n) + "_0", rows: 1, since: since, mark: markOf(itoa(n), 1)})
		if rows++; n%10 == 0 {
			g = g.next(list, kind)
			list = []tablePart{{name: "table 1"}, {name: "20261226_1_" + itoa(n) + "_" + itoa(n), rows: rows, since: day}}
		}
		if n == 1300 {
			morning = marks(g.next(list, kind), day+3600)
		}
	}
	g = g.next(list, kind)
	if n := len(g.pieces()); n > 24+61+10 {
		t.Errorf("%d pieces", n)
	}
	if len(g.inserts) > 2*mostInserts+10 {
		t.Errorf("%d inserts are remembered", len(g.inserts))
	}
	if marks(g, day+3600) != morning {
		t.Error("what came later ends an answer about the first hour")
	}
}

// TestAMergeEndsNoAnswer: ClickHouse joins the parts of the flows between two equal questions, and the second one reads nothing.
func TestAMergeEndsNoAnswer(t *testing.T) {
	p := database(t)
	q := querier(p, settings())
	insert := func(at string) {
		if err := chdb.Exec(t.Context(), p, "INSERT INTO flow (time) VALUES ('"+at+"')"); err != nil {
			t.Fatal(err)
		}
	}
	key := func() [32]byte {
		a := &args{}
		k, ok := q.keyOf(q.arrived(t.Context()), "SELECT count() AS n FROM flow WHERE time >= "+a.seconds(at(9, 0).Unix())+" AND time < "+a.seconds(at(12, 0).Unix()), a, proto.Results{})
		if !ok {
			t.Fatal("no key")
		}
		return k
	}
	insert("2026-12-26 10:00:00")
	insert("2026-12-26 11:00:00")
	first := key()
	insert("2026-12-26 13:00:00")
	if key() != first {
		t.Error("a flow after the period ends the answer")
	}
	if err := chdb.Exec(context.WithoutCancel(t.Context()), p, "OPTIMIZE TABLE flow FINAL"); err != nil {
		t.Fatal(err)
	}
	if n, err := chdb.Number(t.Context(), p, "SELECT uniqExact(_part) AS n FROM flow"); err != nil || n != 1 {
		t.Fatalf("%d parts are left, %v", n, err)
	}
	if key() != first {
		t.Error("a merge ends the answer")
	}
	insert("2026-12-26 11:30:00")
	if key() == first {
		t.Error("a new flow in the period does not end the answer")
	}
}

// One who leaves before the look is done must not touch it: the race detector sees it.
func TestWhoLeavesDoesNotReadTheLook(t *testing.T) {
	look := &reading{done: make(chan struct{})}
	ctx, leave := context.WithCancel(context.WithValue(t.Context(), momentKey{}, look))
	leave()
	go func() {
		look.err = errors.New("the database is away")
		close(look.done)
	}()
	if _, ok := (&Querier{}).keyOf(ctx, "SELECT count() FROM flow", &args{}, nil); ok {
		t.Error("an answer is kept for one who left")
	}
	<-look.done
}
