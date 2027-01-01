package demo

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

func placeWith(t *testing.T, connection string) (Place, error) {
	t.Helper()
	dir := t.TempDir()
	must(t, os.WriteFile(dir+"/config.toml", []byte("clickhouse.password_file = \"\"\npostgres.connection = \""+connection+"\"\n"), 0o600))
	c, err := config.Load(dir)
	must(t, err)
	return PlaceOf(c, false)
}

// TestTheDemoHasASettingsDatabaseOfItsOwn: in whatever form the options name the real one, the demo never gets it.
func TestTheDemoHasASettingsDatabaseOfItsOwn(t *testing.T) {
	t.Parallel()
	for _, connection := range []string{
		"host=/var/run/postgresql dbname=flo",
		"host=/var/run/postgresql database=flo",
		"host=/var/run/postgresql dbname=flo options='-c role=flo'",
		"postgres://flo@192.0.2.1:5433/flo?sslmode=require",
		"postgresql:///?host=/var/run/postgresql&dbname=flo",
		"postgresql:///flo?host=/var/run/postgresql&database=flo",
	} {
		p, err := placeWith(t, connection)
		must(t, err)
		real, err := pgx.ParseConfig(connection)
		must(t, err)
		got, err := pgx.ParseConfig(p.Postgres)
		must(t, err)
		if got.Database != Database || got.Host != real.Host || got.Port != real.Port || got.User != real.User {
			t.Errorf("%s gives the demo the database %s of %s at %s:%d", connection, got.Database, got.User, got.Host, got.Port)
		}
	}
	for _, connection := range []string{"host=/var/run/postgresql dbname=flo_demo", "postgresql:///flo_demo?host=/var/run/postgresql", "postgresql:///?host=/var/run/postgresql&dbname=flo_demo", "host=/var/run/postgresql user=flo_demo"} {
		if p, err := placeWith(t, connection); !refused(err, "postgres.connection") {
			t.Errorf("the real settings are in %s, and the demo gets %s, %v", connection, p.Postgres, err)
		}
	}
}

// refused says that an error is a Problem, which a page and the command line show as it is.
func refused(err error, about string) bool {
	p, ok := errors.AsType[apitypes.Problem](err)
	return ok && p.Status == 422 && strings.Contains(p.Title, about)
}

// TestFillLeavesOtherSettingsAlone: only an empty database becomes a demo.
func TestFillLeavesOtherSettingsAlone(t *testing.T) {
	t.Parallel()
	p, db := place(t), testdb.Postgres(t)
	p.Postgres = settings.InDatabase(p.Postgres, nameOf(db))
	if err := Fill(t.Context(), p, oneDay(t)); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Errorf("filling it gives %v", err)
	}
	if n := numberOf(t, db, "SELECT count(*) FROM site"); n != 0 {
		t.Errorf("the real network has %d sites of the demo", n)
	}
}

func numberOf(t *testing.T, db *pgxpool.Pool, sql string) (n int64) {
	t.Helper()
	must(t, db.QueryRow(t.Context(), sql).Scan(&n))
	return n
}

// TestTheDemoKnowsThePeople: the copy has everybody as they are now, also when a sign-in name went from one person to another.
func TestTheDemoKnowsThePeople(t *testing.T) {
	t.Parallel()
	real, copied := testdb.Postgres(t), testdb.Postgres(t)
	w := &World{DB: copied, State: State{Full: true, Begin: now}}
	must(t, w.State.write(t.Context(), copied))
	const people = "SELECT coalesce(string_agg(concat_ws(' ', id, sign_in, role, deleted_at IS NOT NULL), ', ' ORDER BY id), '') FROM account"
	for _, change := range []string{
		"INSERT INTO account (sign_in, name, role, password_hash) VALUES ('first', 'Example 1', 'operator', 'x'), ('second', 'Example 2', 'admin', 'x'), ('third', 'Example 3', 'read-only', 'x')",
		"UPDATE account SET sign_in = 'fourth' WHERE sign_in = 'second'; UPDATE account SET sign_in = 'second' WHERE sign_in = 'first'",
		"UPDATE account SET sign_in = 'spare' WHERE sign_in = 'second'; UPDATE account SET sign_in = 'second' WHERE sign_in = 'fourth'; UPDATE account SET sign_in = 'fourth' WHERE sign_in = 'spare'",
		"UPDATE account SET deleted_at = now() WHERE sign_in = 'third'; UPDATE account SET sign_in = 'third' WHERE sign_in = 'fourth'",
		"UPDATE account SET role = 'read-only' WHERE sign_in = 'third'",
	} {
		_, err := real.Exec(t.Context(), change)
		must(t, err)
		if err := w.Know(t.Context(), real); err != nil {
			t.Errorf("after %s: %v", change, err)
		}
		var want, got string
		must(t, real.QueryRow(t.Context(), people).Scan(&want))
		must(t, copied.QueryRow(t.Context(), people).Scan(&got))
		if got != want {
			t.Errorf("the demo knows %s, and there are %s", got, want)
		}
	}
	if n := numberOf(t, copied, "SELECT count(*) FROM account WHERE password_hash = 'x'"); n != 0 {
		t.Errorf("%d passwords are in the demo", n)
	}
}
