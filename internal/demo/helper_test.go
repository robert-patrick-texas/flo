package demo

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

func textOf(t testing.TB, p *chpool.Pool, sql string) (out string) {
	t.Helper()
	var n proto.ColStr
	must(t, p.Do(t.Context(), ch.Query{Body: sql, Result: proto.Results{{Name: "n", Data: &n}}, OnResult: func(context.Context, proto.Block) error {
		for i := range n.Rows() {
			out += n.Row(i)
		}
		return nil
	}}))
	return out
}

type flogenSpec = flogen.Spec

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
	where := os.Getenv("FLO_TEST_POSTGRES")
	if where == "" {
		where = "host=/var/run/postgresql"
	}
	zone, err := time.LoadLocation("America/New_York")
	must(t, err)
	return Place{Postgres: settings.InDatabase(where, nameOf(db)), Flows: chdb.Options{Address: os.Getenv("FLO_TEST_CLICKHOUSE"), Database: textOf(t, flows, "SELECT currentDatabase() AS n"), User: "default"}, Folder: t.TempDir() + "/demo", Zone: zone}
}

func nameOf(db *pgxpool.Pool) string { return db.Config().ConnConfig.Database }
