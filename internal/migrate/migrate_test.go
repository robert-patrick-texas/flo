package migrate_test

import (
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/migrate"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

func count(t *testing.T, files fs.FS, dir string) int {
	t.Helper()
	all, err := fs.ReadDir(files, dir)
	if err != nil {
		t.Fatal(err)
	}
	return len(all)
}

func runPostgres(t *testing.T, pool *pgxpool.Pool, files fs.FS) []string {
	t.Helper()
	conn, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	ran, err := migrate.Postgres(t.Context(), conn.Conn(), files)
	if err != nil {
		t.Fatal(err)
	}
	return ran
}

func TestPostgresRunsEachFileOnce(t *testing.T) {
	t.Parallel()
	pool := testdb.EmptyPostgres(t)
	if got, want := len(runPostgres(t, pool, contract.Postgres)), count(t, contract.Postgres, "postgres"); got != want {
		t.Fatalf("%d files ran, want %d", got, want)
	}
	if again := runPostgres(t, pool, contract.Postgres); len(again) != 0 {
		t.Fatalf("these ran twice: %v", again)
	}
}

// Somebody adds number 20 after number 30 of another branch is in the database.
func TestPostgresRunsALowerNumberLater(t *testing.T) {
	t.Parallel()
	pool := testdb.EmptyPostgres(t)
	files := fstest.MapFS{"postgres/0030_b.sql": {Data: []byte("CREATE TABLE b (n int);")}}
	runPostgres(t, pool, files)
	files["postgres/0020_a.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE a (n int);")}
	if ran := runPostgres(t, pool, files); len(ran) != 1 || ran[0] != "0020_a.sql" {
		t.Fatalf("ran %v, want 0020_a.sql", ran)
	}
}

func TestPostgresKeepsNothingOfAFileThatFails(t *testing.T) {
	t.Parallel()
	pool := testdb.EmptyPostgres(t)
	conn, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	files := fstest.MapFS{"postgres/0001_bad.sql": {Data: []byte("CREATE TABLE a (n int); SELECT nothing;")}}
	if _, err := migrate.Postgres(t.Context(), conn.Conn(), files); err == nil {
		t.Fatal("a file with a mistake gave no error")
	}
	var there bool
	if err := conn.QueryRow(t.Context(), "SELECT to_regclass('a') IS NOT NULL").Scan(&there); err != nil || there {
		t.Fatalf("half a file stayed: %v, %v", there, err)
	}
}

func TestClickHouseRunsEachFileOnce(t *testing.T) {
	t.Parallel()
	pool := testdb.EmptyClickHouse(t)
	ran, err := migrate.ClickHouse(t.Context(), pool, contract.ClickHouse)
	if want := count(t, contract.ClickHouse, "clickhouse"); err != nil || len(ran) != want {
		t.Fatalf("%d files ran, want %d: %v", len(ran), want, err)
	}
	if again, err := migrate.ClickHouse(t.Context(), pool, contract.ClickHouse); err != nil || len(again) != 0 {
		t.Fatalf("these ran twice: %v: %v", again, err)
	}
}

// A kill can come after the last statement of a file, and before ClickHouse knows that the file ran. So each statement runs again, over
// what it made.
func TestClickHouseRunsAFileAgain(t *testing.T) {
	t.Parallel()
	pool := testdb.ClickHouse(t)
	if err := chdb.Exec(t.Context(), pool, "TRUNCATE TABLE migration"); err != nil {
		t.Fatal(err)
	}
	ran, err := migrate.ClickHouse(t.Context(), pool, contract.ClickHouse)
	if want := count(t, contract.ClickHouse, "clickhouse"); err != nil || len(ran) != want {
		t.Fatalf("%d files ran again, want %d: %v", len(ran), want, err)
	}
}

// The question "is there a row with batch >= N?" needs the highest number to survive a merge.
func TestASummaryKeepsTheHighestBatch(t *testing.T) {
	t.Parallel()
	pool := testdb.ClickHouse(t)
	for _, batch := range []string{"7", "9", "8"} {
		row := "INSERT INTO site_pair_1m (time, src_site, dst_site, category, initiator, collector, bytes, packets, flows, batch) SELECT '2026-12-26 10:00:00', 101, 102, 104, 1, 1, 100, 10, 1, " + batch
		if err := chdb.Exec(t.Context(), pool, row); err != nil {
			t.Fatal(err)
		}
	}
	if err := chdb.Exec(t.Context(), pool, "OPTIMIZE TABLE site_pair_1m FINAL"); err != nil {
		t.Fatal(err)
	}
	for sql, want := range map[string]uint64{
		"SELECT count() AS n FROM site_pair_1m":              1,
		"SELECT toUInt64(max(batch)) AS n FROM site_pair_1m": 9,
		"SELECT sum(bytes) AS n FROM site_pair_1m":           300,
	} {
		if got, err := chdb.Number(t.Context(), pool, sql); err != nil || got != want {
			t.Errorf("%s: got %d, want %d (%v)", sql, got, want, err)
		}
	}
}
