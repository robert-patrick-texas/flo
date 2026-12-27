package demo

import (
	"os"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// place gives a demo two databases of its own that go with the test.
func place(t testing.TB) Place {
	t.Helper()
	db := testdb.EmptyPostgres(t)
	flows := testdb.EmptyClickHouse(t)
	var name string
	must(t, db.QueryRow(t.Context(), "SELECT current_database()").Scan(&name))
	where := os.Getenv("FLO_TEST_POSTGRES")
	if where == "" {
		where = "host=/var/run/postgresql"
	}
	zone, err := time.LoadLocation("America/New_York")
	must(t, err)
	return Place{Postgres: within(where, name), Flows: chdb.Options{Address: os.Getenv("FLO_TEST_CLICKHOUSE"), Database: textOf(t, flows, "SELECT currentDatabase() AS n"), User: "default"}, Folder: t.TempDir(), Zone: zone}
}

func TestFill(t *testing.T) {
	p := place(t)
	now := time.Date(2026, 12, 16, 15, 23, 0, 0, time.UTC)
	how := How{Days: 1, Rate: 60, Now: func() time.Time { return now }, Report: func(line string) { t.Log(time.Now().Format("15:04:05.000"), line) }}
	must(t, Fill(t.Context(), p, how))
	w, err := Open(t.Context(), p)
	must(t, err)
	defer w.Close()
	for _, sql := range []string{"SELECT toString(count()) AS n FROM flow", "SELECT toString(formatReadableSize(sum(bytes))) AS n FROM flow WHERE mark=1", "SELECT toString(sum(bytes)) AS n FROM site_pair_1h", "SELECT toString(sum(bytes)) AS n FROM flow WHERE mark=1",
		"SELECT toString(groupArray((h, c, b))) AS n FROM (SELECT toHour(time) AS h, count() AS c, formatReadableSize(sum(bytes)) AS b FROM flow WHERE mark=1 GROUP BY h ORDER BY h)",
		"SELECT toString(groupArray((c, b))) AS n FROM (SELECT category AS c, formatReadableSize(sum(bytes)) AS b FROM flow WHERE mark=1 GROUP BY c ORDER BY sum(bytes) DESC)",
		"SELECT toString(groupArray((router, interface, r))) AS n FROM (SELECT router, interface, round(max(b)*8/3600/1e6,1) AS r FROM (SELECT router, interface, time, sum(bytes) AS b FROM interface_1h WHERE interface=1 GROUP BY ALL) GROUP BY ALL ORDER BY router)",
		"SELECT toString(formatReadableSize(sum(bytes_on_disk))) AS n FROM system.parts WHERE database=currentDatabase() AND active"} {
		t.Log(sql, "\n   ", textOf(t, w.Flows, sql))
	}
}
