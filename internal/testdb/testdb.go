// Package testdb gives a test a database of its own and removes it afterward. Tests that need one run with
// `make test-db`; in `make test` they are skipped.
//
//	FLO_TEST_DB=1                    the databases are there: a test that cannot reach one fails
//	FLO_TEST_POSTGRES                a connection string. tools/pg-test.sh starts a server. Without it: the socket of this host
//	FLO_TEST_CLICKHOUSE              host:port. tools/ch-test.sh starts a server
package testdb

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/migrate"
	"github.com/robert-patrick-texas/flo/internal/secret"
)

// prefix begins the name of every test database. Nothing without it is ever dropped.
const prefix = "flo_test_"

// longest is how long making or removing a database may take. Each has a time of its own: a test may take minutes between.
const longest = 60 * time.Second

func name() string { return prefix + strings.ToLower(rand.Text()[:12]) }

func need(t testing.TB) context.Context {
	t.Helper()
	if os.Getenv("FLO_TEST_DB") == "" {
		t.Skip("needs a database: run make test-db")
	}
	_ = os.Getenv("FLO_TEST_VERSIONS") // read, so that Go's cache keeps the results of each version of the databases apart
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), longest)
	t.Cleanup(cancel)
	return ctx
}

// Must ends the test where a step before the question fails.
func Must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Keys gives the two ends of stored secrets, from a new pair of keys.
func Keys(t testing.TB) (*secret.Sealer, *secret.Opener) {
	t.Helper()
	private, public, err := secret.NewKey()
	Must(t, err)
	dir := t.TempDir()
	Must(t, os.WriteFile(filepath.Join(dir, "key"), private, 0o600))
	Must(t, os.WriteFile(filepath.Join(dir, "pub"), public, 0o600))
	sealer, err := secret.NewSealer(filepath.Join(dir, "pub"))
	Must(t, err)
	opener, err := secret.NewOpener(filepath.Join(dir, "key"))
	Must(t, err)
	return sealer, opener
}

func where() string {
	return cmp.Or(os.Getenv("FLO_TEST_POSTGRES"), "host=/var/run/postgresql dbname=postgres")
}

// ReachPostgres says how a program reaches the settings database behind a pool.
func ReachPostgres(pool *pgxpool.Pool) string {
	return where() + " dbname=" + pool.Config().ConnConfig.Database
}

// place connects to the server when there is room for one more test, over all programs that test at this moment. The server allows so many
// connections, 100 as a rule, and a test with its programs takes some six. The place is free again when the connection ends.
func place(where string) (*pgx.Conn, error) {
	const wait = 20 * time.Minute
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	for {
		admin, err := pgx.Connect(ctx, where)
		if err == nil {
			var mine int
			err = admin.QueryRow(ctx, "SELECT i FROM generate_series(1, greatest(1, (current_setting('max_connections')::int - 10) / 6)) AS i WHERE pg_try_advisory_lock(hashtext('flo_test'), i) LIMIT 1").Scan(&mine)
			if err == nil {
				return admin, nil
			}
			_ = admin.Close(ctx)
		}
		full, _ := errors.AsType[*pgconn.PgError](err)
		if !errors.Is(err, pgx.ErrNoRows) && (full == nil || full.Code != "53300") { // too_many_connections
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// EmptyPostgres makes a settings database without tables.
func EmptyPostgres(t testing.TB) *pgxpool.Pool {
	t.Helper()
	need(t)
	where := where()
	admin, err := place(where)
	if err != nil {
		t.Fatalf("PostgreSQL does not answer: %v", err)
	}
	ctx, db := need(t), name()
	// COLLATE differs from "C" on purpose: a test then sees an order that depends on the server.
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+db+" TEMPLATE template0 ENCODING 'UTF8' LOCALE_PROVIDER icu ICU_LOCALE 'en-US' LOCALE 'C.UTF-8'"); err != nil {
		t.Fatal(err)
	}
	config, err := pgxpool.ParseConfig(where)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.Database = db
	config.MaxConns = 20 // by default one for each processor, and the server allows 100 for everybody
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		ctx, cancel := context.WithTimeout(context.Background(), longest)
		defer cancel()
		// The server may be cleaning up in it (autovacuum), and a plain role cannot stop that. It ends by itself.
		drop := func() error {
			_, err := admin.Exec(ctx, "DROP DATABASE "+prefix+strings.TrimPrefix(db, prefix)+" WITH (FORCE)")
			return err
		}
		err := drop()
		for end := time.Now().Add(20 * time.Second); err != nil && time.Now().Before(end); err = drop() {
			time.Sleep(50 * time.Millisecond)
		}
		if err != nil {
			t.Errorf("the test database %s stays: %v", db, err)
		}
		_ = admin.Close(ctx) // the test is over
	})
	return pool
}

// Postgres makes a settings database with the tables of this version.
func Postgres(t testing.TB) *pgxpool.Pool {
	t.Helper()
	pool := EmptyPostgres(t)
	conn, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := migrate.Postgres(t.Context(), conn.Conn(), contract.Postgres); err != nil {
		t.Fatal(err)
	}
	return pool
}

// EmptyClickHouse makes a flow database without tables.
func EmptyClickHouse(t testing.TB) *chpool.Pool {
	t.Helper()
	ctx := need(t)
	where := os.Getenv("FLO_TEST_CLICKHOUSE")
	if where == "" {
		t.Fatal("set FLO_TEST_CLICKHOUSE to host:port, or run make test-db, which starts a server")
	}
	db := name()
	pool, err := chdb.Open(context.WithoutCancel(ctx), chdb.Options{Address: where, Database: db, User: "default"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), longest)
		defer cancel()
		if err := chdb.Exec(ctx, pool, "DROP DATABASE "+prefix+strings.TrimPrefix(db, prefix)+" SYNC"); err != nil {
			t.Errorf("the test database %s stays: %v", db, err)
		}
		pool.Close()
	})
	return pool
}

// Reach says how a program reaches the flow database behind a pool.
func Reach(t testing.TB, pool *chpool.Pool) chdb.Options {
	t.Helper()
	return chdb.Options{Address: os.Getenv("FLO_TEST_CLICKHOUSE"), Database: Text(t, pool, "SELECT currentDatabase() AS n"), User: "default"}
}

// Text gives the column n of a question to the flow database, one line for each row.
func Text(t testing.TB, pool *chpool.Pool, sql string) string {
	t.Helper()
	var n proto.ColStr
	var lines []string
	err := pool.Do(t.Context(), ch.Query{Body: sql, Result: proto.Results{{Name: "n", Data: &n}}, OnResult: func(context.Context, proto.Block) error {
		for i := range n.Rows() {
			lines = append(lines, n.Row(i))
		}
		return nil
	}})
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return strings.Join(lines, "\n")
}

// ClickHouse makes a flow database with the tables of this version.
func ClickHouse(t testing.TB) *chpool.Pool {
	t.Helper()
	pool := EmptyClickHouse(t)
	if _, err := migrate.ClickHouse(t.Context(), pool, contract.ClickHouse); err != nil {
		t.Fatal(err)
	}
	return pool
}
