package update

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// asMe runs the programs of PostgreSQL as the person who tests: the role may make databases. It may not stop the server while that cleans up
// in one of them (autovacuum), so the removal of that one waits for its end. The user postgres of a real server may.
func asMe(ctx context.Context, c Command) (string, error) {
	c.Args = c.Args[4:] // runuser -u postgres --
	if c.Args[0] != "psql" {
		return Exec(ctx, c)
	}
	statements, err := io.ReadAll(c.In)
	if err != nil {
		return "", err
	}
	for end := time.Now().Add(2 * time.Minute); ; time.Sleep(50 * time.Millisecond) {
		c.In = bytes.NewReader(statements)
		said, err := Exec(ctx, c)
		if err == nil || !strings.Contains(err.Error(), "permission denied to terminate process") || time.Now().After(end) {
			return said, err
		}
	}
}

func testDatabase(t *testing.T) (database, *pgxpool.Pool) {
	t.Helper()
	pool := testdb.Postgres(t)
	c := pool.Config().ConnConfig
	d := database{c.Host, strconv.Itoa(int(c.Port)), c.Database, asMe}
	t.Cleanup(func() { // when a test ends half way
		if _, err := d.sql(context.WithoutCancel(t.Context()), "postgres", d.drop(d.newer())+d.drop(d.older())); err != nil {
			t.Error(err)
		}
	})
	return d, pool
}

// one gives a single value, on a new connection when the old one was closed by the way back.
func one[T any](t *testing.T, pool *pgxpool.Pool, sql string) (v T) {
	t.Helper()
	pool.Reset()
	if err := pool.QueryRow(t.Context(), sql).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

// What was added after the backup goes, with the tables of the newer release. Its numbers are never given out again.
func TestTheSettingsDatabaseGoesBack(t *testing.T) {
	t.Parallel()
	d, pool := testDatabase(t)
	const addSite = "INSERT INTO site (code, name) VALUES ($1, 'Example') RETURNING id"
	add := func(code string) (id int) {
		t.Helper()
		pool.Reset()
		must(t, pool.QueryRow(t.Context(), addSite, code).Scan(&id))
		return id
	}
	add("S01")
	properties := "SELECT concat_ws(' ', pg_encoding_to_char(encoding), datlocprovider, datlocale, datcollate, pg_get_userbyid(datdba)) FROM pg_database WHERE datname = current_database()"
	was := one[string](t, pool, properties)
	dump := filepath.Join(t.TempDir(), "dump")
	must(t, d.dump(t.Context(), dump))
	since := one[time.Time](t, pool, "SELECT now()")

	last := add("S02")
	_, err := pool.Exec(t.Context(), `CREATE TABLE later (n integer); ALTER TABLE site ADD COLUMN later text;
		INSERT INTO audit (actor, action, kind, name) VALUES ('Example Admin', 'created', 'site', E'S02\nx'), ('Example Admin', 'viewed', 'site', 'S01')`)
	must(t, err)
	lost, err := d.changes(t.Context(), since)
	if err != nil || len(lost) != 1 || !strings.HasSuffix(lost[0], "UTC Example Admin created site S02 x") {
		t.Errorf("the changes since then: %q, %v", lost, err)
	}

	// A dump that is damaged changes nothing.
	damaged := filepath.Join(t.TempDir(), "damaged")
	data, err := os.ReadFile(dump)
	must(t, err)
	must(t, os.WriteFile(damaged, data[:len(data)/2], 0o600))
	if err := d.restore(t.Context(), damaged); err == nil {
		t.Error("half a dump was put back")
	}
	if n := one[int](t, pool, "SELECT count(*) FROM site"); n != 2 {
		t.Errorf("after half a dump there are %d sites", n)
	}

	// The power went twice in a way back: while it filled the older database, and while PostgreSQL removed the newer one. Nobody can open what
	// is left of that.
	_, err = d.sql(t.Context(), "postgres", "CREATE DATABASE "+name(d.older())+"; CREATE DATABASE "+name(d.newer())+"; ALTER DATABASE "+name(d.newer())+" ALLOW_CONNECTIONS false;")
	must(t, err)

	must(t, d.restore(t.Context(), dump))
	if got := one[string](t, pool, "SELECT string_agg(code, ' ') FROM site"); got != "S01" {
		t.Errorf("the sites are %q", got)
	}
	if got := one[*string](t, pool, "SELECT to_regclass('later')::text"); got != nil {
		t.Error("a table of the newer release is still there: its migration could not run again")
	}
	if got := one[string](t, pool, properties); got != was {
		t.Errorf("the database is now %q, and was %q", got, was)
	}
	if next := add("S03"); next <= last {
		t.Errorf("the next site gets the number %d, and %d was given out already", next, last)
	}
	if n := one[int](t, pool, "SELECT count(*) FROM pg_database WHERE datname IN ("+text(d.newer())+", "+text(d.older())+")"); n != 0 {
		t.Error("a database that nobody needs any more is still there")
	}
}

// The power goes after each step of a way back, and the server starts again: the settings database is a whole one then, and the way back that
// begins again ends.
func TestAWholeDatabaseIsAlwaysInPlace(t *testing.T) {
	t.Parallel()
	d, pool := testDatabase(t)
	dump := filepath.Join(t.TempDir(), "dump")
	must(t, d.dump(t.Context(), dump))
	_, err := pool.Exec(t.Context(), "INSERT INTO site (code, name) VALUES ('S01', 'Example')")
	must(t, err)
	sites := func() int { return one[int](t, pool, "SELECT count(*) FROM site") }
	for steps, cut := 0, true; cut; steps++ {
		done := 0
		cut = false
		half := d
		half.run = func(ctx context.Context, c Command) (string, error) {
			if done++; done > steps {
				cut = true
				return "", errors.New("the power went")
			}
			return d.run(ctx, c)
		}
		if err := half.restore(t.Context(), dump); (err != nil) != cut {
			t.Fatalf("after %d steps: %v", steps, err)
		}
		if n := sites(); n > 1 || !cut && n != 0 {
			t.Errorf("after %d steps there are %d sites", steps, n)
		}
	}
	must(t, d.restore(t.Context(), dump))
	if n := sites(); n != 0 {
		t.Errorf("%d sites are left of the newer database", n)
	}
}

// A list that is not whole says so.
func TestALongListOfChanges(t *testing.T) {
	t.Parallel()
	d, pool := testDatabase(t)
	since := one[time.Time](t, pool, "SELECT now()")
	add := func(n int) {
		pool.Reset()
		_, err := pool.Exec(t.Context(), "INSERT INTO audit (at, actor, action, kind, name) SELECT now() + interval '1 second', 'Example Admin', 'created', 'label', 'L' || n FROM generate_series(1, $1::int) n", n)
		must(t, err)
	}
	add(maxChanges)
	if lost, err := d.changes(t.Context(), since); err != nil || len(lost) != maxChanges || strings.Contains(lost[maxChanges-1], "and more") {
		t.Errorf("%d lines, %v", len(lost), err)
	}
	add(1)
	if lost, err := d.changes(t.Context(), since); err != nil || len(lost) != maxChanges+1 || !strings.HasPrefix(lost[maxChanges], "and more") {
		t.Errorf("%d lines, %v", len(lost), err)
	}
}

// TestTheListAfterAClearing: a clearing takes changes since the backup out of the audit. The list says so, and never that nobody changed anything.
func TestTheListAfterAClearing(t *testing.T) {
	t.Parallel()
	d, pool := testDatabase(t)
	_, err := pool.Exec(t.Context(), "INSERT INTO audit (at, actor, action, kind, name) VALUES (now() - interval '1 hour', 'Example Admin', 'created', 'label', 'Contractors')")
	must(t, err)
	since := time.Now().Add(-24 * time.Hour)
	for _, x := range []struct {
		before time.Time
		want   []string
	}{
		{since.Add(-time.Minute), []string{"Example Admin created label Contractors", "root cleared audit Entries before "}}, // of a time before the backup: the list is whole
		{time.Now().Add(-time.Minute), []string{"root cleared audit Entries before ", "root cleared audit Entries before ", "and perhaps more: somebody cleared the audit"}},
	} {
		must(t, pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
			_, err := audit.Clear(t.Context(), tx, audit.Actor{Viewer: model.Viewer{Name: "root"}}, x.before, false)
			return err
		}))
		lost, err := d.changes(t.Context(), since)
		if err != nil || !slices.EqualFunc(lost, x.want, strings.Contains) {
			t.Errorf("cleared before %s: %q, %v", x.before, lost, err)
		}
	}
}

func TestADatabaseElsewhereIsRefused(t *testing.T) {
	t.Parallel()
	if _, err := openDatabase("host=db.example.com dbname=flo", nil); err == nil || !strings.Contains(err.Error(), "db.example.com") {
		t.Errorf("got %v", err)
	}
	d, err := openDatabase("host=/var/run/postgresql port=5433 dbname=flo options='-c role=flo'", nil)
	if err != nil || d.port != "5433" || d.name != "flo" {
		t.Errorf("%+v, %v", d, err)
	}
}

// Who signed out is not signed in again by an older database, and a token that an admin ended does not work again.
func TestWhatEndedStaysEndedInTheOlderDatabase(t *testing.T) {
	t.Parallel()
	d, pool := testDatabase(t)
	do := func(sql string) {
		t.Helper()
		pool.Reset()
		_, err := pool.Exec(t.Context(), sql)
		must(t, err)
	}
	do(`INSERT INTO account (sign_in, name, role, password_hash) VALUES ('jsmith', 'Jo Smith', 'admin', 'x');
		INSERT INTO session (token_hash, account_id, expires_at) SELECT 'cookie', id, now() + interval '1 day' FROM account;
		INSERT INTO token (kind, name, role, token_hash, expires_at) VALUES ('service', 'ended', 'admin', '\x01ff', now() + interval '1 day'), ('service', 'in use', 'admin', '\x02', now() + interval '1 day')`)
	dump := filepath.Join(t.TempDir(), "dump")
	must(t, d.dump(t.Context(), dump))
	do(`DELETE FROM session; UPDATE token SET deleted_at = now() WHERE name = 'ended';
		INSERT INTO job (kind, state, input, kept) VALUES ('rebuild', 'running', '{"reason": "it''s\nhalf"}', '{"20261214": 7}')`)
	must(t, d.restore(t.Context(), dump))
	if n := one[int](t, pool, "SELECT count(*) FROM session"); n != 0 {
		t.Errorf("%d people are signed in again", n)
	}
	if got := one[string](t, pool, "SELECT string_agg(name, ', ') FROM token WHERE deleted_at IS NULL"); got != "in use" {
		t.Errorf("these tokens work: %s", got)
	}
	if got := one[string](t, pool, "SELECT concat_ws(' ', (SELECT state FROM job), (SELECT input->>'reason' FROM job), (SELECT kept FROM job))"); got != "waiting it's\nhalf {\"20261214\": 7}" {
		t.Errorf("a rebuild that has begun does not go on: %q", got)
	}
	if got := one[string](t, pool, "SELECT concat_ws(' ', actor, action, kind, name, reason) FROM audit ORDER BY id DESC LIMIT 1"); !strings.HasPrefix(got, "root changed settings back to an older copy flo self-update") {
		t.Errorf("the audit ends with %q", got)
	}
}
