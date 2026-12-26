// Package migrate brings the two databases to the form that this version of flo needs. Each file in
// contract/clickhouse and contract/postgres has a number of its own. A file runs once, and any file that
// is missing runs, whatever its number: several people add files at the same time. So no file may need
// one with a higher number. A file never changes after a release.
package migrate

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"
	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/chdb"
)

type file struct {
	number uint32
	name   string
	sql    string
}

var fileName = regexp.MustCompile(`^(\d{4})_[a-z0-9_]+\.sql$`)

// read lists the files of a folder in the order of their numbers.
func read(files fs.FS, dir string) ([]file, error) {
	entries, err := fs.ReadDir(files, dir)
	if err != nil {
		return nil, err
	}
	byNumber := map[uint32]file{}
	for _, e := range entries {
		m := fileName.FindStringSubmatch(e.Name())
		if m == nil {
			return nil, fmt.Errorf("%s/%s: a migration has a name such as 0010_store.sql", dir, e.Name())
		}
		n, _ := strconv.ParseUint(m[1], 10, 32) // four digits
		if other, twice := byNumber[uint32(n)]; twice {
			return nil, fmt.Errorf("%s: %s and %s have one number", dir, other.name, e.Name())
		}
		sql, err := fs.ReadFile(files, path.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		byNumber[uint32(n)] = file{uint32(n), e.Name(), string(sql)}
	}
	var out []file
	for _, n := range slices.Sorted(maps.Keys(byNumber)) {
		out = append(out, byNumber[n])
	}
	return out, nil
}

// Postgres runs what is missing in the folder postgres of files, each file in one transaction. Two
// programs that start together wait for each other. It returns the names of the files that ran.
func Postgres(ctx context.Context, db *pgx.Conn, files fs.FS) ([]string, error) {
	all, err := read(files, "postgres")
	if err != nil {
		return nil, err
	}
	const lock = 7_035_111 // any number that nothing else in this database uses
	if _, err := db.Exec(ctx, "SELECT pg_advisory_lock($1)", lock); err != nil {
		return nil, err
	}
	defer func() { _, _ = db.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", lock) }() // a closed connection gives it back too
	if _, err := db.Exec(ctx, "CREATE TABLE IF NOT EXISTS migration (number bigint PRIMARY KEY, name text NOT NULL, at timestamptz NOT NULL DEFAULT now())"); err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, "SELECT number FROM migration")
	if err != nil {
		return nil, err
	}
	have, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	var ran []string
	for _, f := range all {
		if slices.Contains(have, int64(f.number)) {
			continue
		}
		err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, f.sql); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, "INSERT INTO migration (number, name) VALUES ($1, $2)", int64(f.number), f.name)
			return err
		})
		if err != nil {
			return ran, fmt.Errorf("the settings database could not take %s: %w", f.name, err)
		}
		ran = append(ran, f.name)
	}
	return ran, nil
}

// ClickHouse runs what is missing in the folder clickhouse of files. ClickHouse has no transactions over
// tables, so a file that stopped half way runs again from its start: write CREATE TABLE IF NOT EXISTS
// and ADD COLUMN IF NOT EXISTS. Only flod runs it, so two never run at once.
func ClickHouse(ctx context.Context, db *chpool.Pool, files fs.FS) ([]string, error) {
	all, err := read(files, "clickhouse")
	if err != nil {
		return nil, err
	}
	if err := chdb.Exec(ctx, db, "CREATE TABLE IF NOT EXISTS migration (number UInt32, name String, at DateTime DEFAULT now()) ENGINE = MergeTree ORDER BY number"); err != nil {
		return nil, err
	}
	have := map[uint32]bool{}
	var col proto.ColUInt32
	err = db.Do(ctx, ch.Query{Body: "SELECT number FROM migration", Result: proto.Results{{Name: "number", Data: &col}},
		OnResult: func(context.Context, proto.Block) error {
			for i := range col.Rows() {
				have[col.Row(i)] = true
			}
			return nil
		}})
	if err != nil {
		return nil, err
	}
	var ran []string
	for _, f := range all {
		if have[f.number] {
			continue
		}
		for _, statement := range statements(f.sql) {
			if err := chdb.Exec(ctx, db, statement); err != nil {
				return ran, fmt.Errorf("the flow database could not take %s: %w", f.name, err)
			}
		}
		// Both values come from a file name that fileName has checked.
		if err := chdb.Exec(ctx, db, fmt.Sprintf("INSERT INTO migration (number, name) SELECT %d, '%s'", f.number, f.name)); err != nil {
			return ran, err
		}
		ran = append(ran, f.name)
	}
	return ran, nil
}

// statements cuts a file at each ";" that ends a line. ClickHouse takes one statement at a time.
func statements(sql string) []string {
	var code strings.Builder
	for line := range strings.Lines(sql) {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") {
			code.WriteString(line)
		}
	}
	var out []string
	for s := range strings.SplitSeq(code.String(), ";\n") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}
