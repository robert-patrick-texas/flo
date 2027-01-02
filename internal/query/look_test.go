package query

import (
	"cmp"
	"context"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// looked is what one look finds, in an order that can be compared.
func looked(t *testing.T, p *chpool.Pool, asksEach bool) *reading {
	t.Helper()
	q := querier(p, settings())
	q.memory.asksEach = asksEach
	r := q.nextLook(t.Context())
	<-r.done
	if r.err != nil || q.memory.asksEach != asksEach {
		t.Fatalf("asks each table %v, and then %v: %v", asksEach, q.memory.asksEach, r.err)
	}
	for _, list := range r.parts {
		slices.SortFunc(list, func(a, b tablePart) int { return cmp.Or(cmp.Compare(a.name, b.name), cmp.Compare(a.since, b.since)) })
	}
	return r
}

// TestTheListOfPartsSaysTheSame as each table says of its own parts, through all that can happen to a table.
func TestTheListOfPartsSaysTheSame(t *testing.T) {
	p, s, _ := troubled(t)
	exec := func(statements ...string) func() {
		return func() {
			for _, sql := range statements {
				if err := chdb.Exec(t.Context(), p, sql); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	steps := append([]change{{"nothing yet", func() {}}}, changes(t, p, s, func() {})...)
	steps = append(steps,
		change{"rows of a part are removed", exec("ALTER TABLE flow DELETE WHERE toYYYYMMDD(time) = 20261226 AND toHour(time) < 14 SETTINGS mutations_sync = 2")},
		change{"all rows of a part are removed", exec("ALTER TABLE flow DELETE WHERE toYYYYMMDD(time) = 20261226 SETTINGS mutations_sync = 2")},
		change{"values are changed", exec("ALTER TABLE flow UPDATE bytes = bytes + 1 WHERE bytes > 0 SETTINGS mutations_sync = 2")},
		change{"a column comes", exec("ALTER TABLE flow ADD COLUMN made_up UInt8 DEFAULT 1", "OPTIMIZE TABLE flow FINAL")},
		change{"a part is removed for its age", exec("INSERT INTO removed_part VALUES ('flow', 20261224, '2026-12-25', now(), 'limit')", "ALTER TABLE flow DROP PARTITION 20261224")},
		change{"a day is half corrected", exec("INSERT INTO half_day (day, begin, end) VALUES (20261223, '2026-12-23 00:00:00', '2026-12-24 00:00:00')")},
		change{"a table is emptied", exec("TRUNCATE TABLE flow", "TRUNCATE TABLE coverage_1m")},
		change{"and filled again", exec("INSERT INTO flow (time) VALUES ('2026-12-26 10:00:00'), ('2026-12-25 10:00:00')")},
	)
	for _, step := range steps {
		step.change()
		for tries := 0; ; tries++ { // ClickHouse joins parts at any moment: what counts is a look between two equal ones
			before, list, after := looked(t, p, true), looked(t, p, false), looked(t, p, true)
			if !reflect.DeepEqual(before.parts, after.parts) && tries < 20 {
				continue
			}
			for _, table := range slices.Sorted(maps.Keys(before.parts)) {
				if !slices.Equal(before.parts[table], list.parts[table]) {
					t.Errorf("%s: %s has\n%+v\nand in the list\n%+v", step.name, table, before.parts[table], list.parts[table])
				}
			}
			if len(list.parts) != len(before.parts) || !maps.Equal(list.times, before.times) || !maps.Equal(list.removed, before.removed) || !slices.Equal(list.half, before.half) {
				t.Errorf("%s: %v, %v, %v\nand in the list %v, %v, %v", step.name, before.times, before.removed, before.half, list.times, list.removed, list.half)
			}
			t.Logf("%s: %d tables with %d parts of flow", step.name, len(list.parts), len(list.parts["flow"]))
			break
		}
	}
}

// TestALookWithoutTheRight: a user who may read only the tables of flo gets every answer all the same.
func TestALookWithoutTheRight(t *testing.T) {
	p := database(t)
	if err := chdb.Exec(t.Context(), p, "INSERT INTO flow (time) VALUES ('2026-12-26 10:00:00')"); err != nil {
		t.Fatal(err)
	}
	for _, may := range []bool{false, true} {
		q := querier(asReader(t, p, may), settings())
		for range 2 {
			r := q.nextLook(t.Context())
			<-r.done
			known := slices.ContainsFunc(r.parts["flow"], func(p tablePart) bool { return p.name == "20261226_1_1_0" && p.rows == 1 && p.since == 1798279200 })
			if may && testdb.Text(t, q.o.Pool, "SELECT toString(uniqExact(database)) AS n FROM system.parts") != "1" {
				t.Error("the reader sees parts of tables that it may not read")
			}
			if r.err != nil || !known || q.memory.asksEach == may {
				t.Errorf("with the right %v: asks each table %v, %+v, %v", may, q.memory.asksEach, r.parts["flow"], r.err)
			}
		}
	}
}

// asReader opens the database as a user like clickhouse.read_user, with the right to read the list of parts or without it.
func asReader(t *testing.T, p *chpool.Pool, parts bool) *chpool.Pool {
	t.Helper()
	database := testdb.Text(t, p, "SELECT currentDatabase() AS n")
	user := database + "_reader"
	statements := []string{"GRANT SELECT ON " + database + ".* TO " + user}
	if parts {
		user = database + "_list"
		statements = []string{"GRANT SELECT ON " + database + ".* TO " + user, "GRANT SELECT ON system.parts TO " + user}
	}
	for _, sql := range append([]string{"CREATE USER " + user + " SETTINGS readonly = 2"}, statements...) {
		if err := chdb.Exec(t.Context(), p, sql); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { // the context of the test has ended by then
		if err := chdb.Exec(context.WithoutCancel(t.Context()), p, "DROP USER "+user); err != nil {
			t.Error(err)
		}
	})
	where := testdb.Text(t, p, "SELECT toString(tcpPort()) AS n")
	pool, err := chdb.Open(t.Context(), chdb.Options{Address: "127.0.0.1:" + where, Database: database, User: user, Read: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}
