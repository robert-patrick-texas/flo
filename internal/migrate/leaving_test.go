package migrate_test

import (
	"fmt"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/migrate"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// A record from before the column leaving says what its mark and its amounts say: each one with the mark extra left the router, but one that
// no router can have seen. That holds when it is read, and when its part is joined with a newer one.
func TestTheRecordsOfBeforeSayWhetherTheyLeft(t *testing.T) {
	t.Parallel()
	const file = "clickhouse/0502_leaving.sql"
	pool, before := testdb.EmptyClickHouse(t), fstest.MapFS{}
	testdb.Must(t, fs.WalkDir(contract.ClickHouse, "clickhouse", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path == file {
			return err
		}
		raw, err := fs.ReadFile(contract.ClickHouse, path)
		before[path] = &fstest.MapFile{Data: raw}
		return err
	}))
	_, err := migrate.ClickHouse(t.Context(), pool, before)
	testdb.Must(t, err)
	records := []struct {
		mark model.Mark
		is   model.Record
	}{
		{model.Extra, model.Record{Bytes: 1000, Packets: 2}},
		{model.Extra, model.Record{Bytes: 0, Packets: 2}},
		{model.Extra, model.Record{Bytes: 1000, Packets: 0}},
		{model.Extra, model.Record{Bytes: 131072 * 3, Packets: 3}},
		{model.Extra, model.Record{Bytes: 131073*3 - 1, Packets: 3}},
		{model.Extra, model.Record{Bytes: 131073 * 3, Packets: 3}},
		{model.Extra, model.Record{Bytes: 1, Packets: 2}},
		{model.Extra, model.Record{Bytes: 1<<64 - 1, Packets: 3}},
		{model.Extra, model.Record{Bytes: 1<<64 - 1, Packets: 1<<64 - 1}},
		{model.Counted, model.Record{Bytes: 1000, Packets: 2}},
		{model.Kept, model.Record{Bytes: 1000, Packets: 2}},
		{model.Outside, model.Record{Bytes: 1000, Packets: 2}},
	}
	insert := func() {
		for i, r := range records {
			testdb.Must(t, chdb.Exec(t.Context(), pool, fmt.Sprintf("INSERT INTO flow (time, router, mark, bytes, packets) VALUES (1798279200, %d, %d, %d, %d)", i, r.mark, r.is.Bytes, r.is.Packets)))
		}
	}
	insert()
	for i, r := range records {
		if got, err := chdb.Number(t.Context(), pool, fmt.Sprintf("SELECT count() AS n FROM flow WHERE router = %d AND %s", i, model.ImpossibleSQL)); err != nil || (got == 1) != r.is.Impossible() {
			t.Errorf("%d bytes in %d packets: impossible %d times in SQL, and %t in Go (%v)", r.is.Bytes, r.is.Packets, got, r.is.Impossible(), err)
		}
	}
	ran, err := migrate.ClickHouse(t.Context(), pool, contract.ClickHouse)
	if err != nil || len(ran) != 1 {
		t.Fatalf("%v ran, %v", ran, err)
	}
	insert()                                                                                                             // a flod of before knows no such column
	for _, step := range []string{"", "OPTIMIZE TABLE flow FINAL", "ALTER TABLE flow MODIFY COLUMN leaving DEFAULT 7"} { // the last one: it is written down now
		if step != "" {
			testdb.Must(t, chdb.Exec(t.Context(), pool, step))
		}
		for i, r := range records {
			want := map[bool]uint64{true: 2}[r.mark == model.Extra && !r.is.Impossible()]
			if got, err := chdb.Number(t.Context(), pool, fmt.Sprintf("SELECT sum(leaving) AS n FROM flow WHERE router = %d", i)); err != nil || got != want {
				t.Errorf("after %s, a record that is %s with %d bytes in %d packets left %d times, want %d (%v)", step, r.mark, r.is.Bytes, r.is.Packets, got, want, err)
			}
		}
	}
}
