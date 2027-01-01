package demo

import (
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

type flogenSpec = flogen.Spec

var must = testdb.Must

// place gives a demo two databases of its own that go with the test.
func place(t testing.TB) Place {
	t.Helper()
	db := testdb.EmptyPostgres(t)
	flows := testdb.EmptyClickHouse(t)
	where := os.Getenv("FLO_TEST_POSTGRES")
	if where == "" {
		where = "host=/var/run/postgresql"
	}
	zone, err := time.LoadLocation("America/New_York")
	must(t, err)
	return Place{Postgres: settings.InDatabase(where, nameOf(db)), Flows: testdb.Reach(t, flows), Folder: t.TempDir() + "/demo", Zone: zone, Limits: chstore.Keep{DiskPercent: 99, Pairs: 30, PairPercent: 50}}
}

func nameOf(db *pgxpool.Pool) string { return db.Config().ConnConfig.Database }
