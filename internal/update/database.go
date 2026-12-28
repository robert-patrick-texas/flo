package update

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/auth"
)

// database is the settings database on this server. Its own programs save it and put it back, as the user postgres.
type database struct {
	host, port, name string
	run              Run
}

const databaseLimit = 30 * time.Minute

func openDatabase(connection string, run Run) (database, error) {
	c, err := pgx.ParseConfig(connection)
	if err != nil {
		return database{}, fmt.Errorf("the option postgres.connection cannot be read: %w", err)
	}
	if !strings.HasPrefix(c.Host, "/") {
		return database{}, fmt.Errorf("the settings database is on %s. flo self-update can save only one on this server, over its socket. Save it yourself, and install the package with apt", c.Host)
	}
	return database{c.Host, strconv.Itoa(int(c.Port)), c.Database, run}, nil
}

// older is the name of the database that a way back fills beside the one of now, and newer that of the one which then leaves its place.
func (d database) older() string { return d.name + "_older" }
func (d database) newer() string { return d.name + "_newer" }

func (d database) command(program string, args ...string) []string {
	return append([]string{"runuser", "-u", "postgres", "--", program, "--host=" + d.host, "--port=" + d.port, "--no-password"}, args...)
}

// dump writes the whole database to a new file.
func (d database) dump(ctx context.Context, file string) error {
	out, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = d.run(ctx, Command{Args: d.command("pg_dump", "--format=custom", "--dbname="+d.name), Out: out, Limit: databaseLimit})
	return errors.Join(err, out.Sync(), out.Close())
}

// sql runs statements in a database and gives the lines of the answer.
func (d database) sql(ctx context.Context, in, statements string) ([]string, error) {
	said, err := d.run(ctx, Command{Args: d.command("psql", "--no-psqlrc", "--quiet", "--no-align", "--tuples-only", "--set=ON_ERROR_STOP=1", "--dbname="+in), In: strings.NewReader(statements), Limit: databaseLimit})
	if err != nil {
		return nil, err
	}
	return strings.FieldsFunc(said, func(r rune) bool { return r == '\n' }), nil
}

func name(s string) string { return pgx.Identifier{s}.Sanitize() }
func text(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

const maxChanges = 1000

// changes lists what people changed in the database since a time. A clearing of the audit is such a change: the older database has the entries
// again. When the list is not whole, it says so at its end: it was too long, or somebody cleared the audit of a time after since.
func (d database) changes(ctx context.Context, since time.Time) ([]string, error) {
	from := text(since.UTC().Format(time.RFC3339Nano))
	lines, err := d.sql(ctx, d.name, `SELECT concat_ws(' ', to_char(at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI "UTC"'), actor, action, kind, translate(left(coalesce(name, object_id), 200), E'\n\r', '  '))
		FROM audit WHERE at > `+from+` AND action IN ('created', 'changed', 'disabled', 'enabled', 'deleted', 'corrected', 'cleared') ORDER BY id LIMIT `+strconv.Itoa(maxChanges+1)+`;`)
	if len(lines) > maxChanges {
		lines = append(lines[:maxChanges], fmt.Sprintf("and more: this list has only the first %d", maxChanges))
	}
	cleared, noAnswer := d.sql(ctx, d.name, `SELECT 'and perhaps more: somebody cleared the audit, so this list has no change from before ' || to_char(upto AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI "UTC"')
		FROM (SELECT max(CASE action WHEN 'cleared' THEN (after->>'before')::timestamptz END) AS upto FROM audit) c WHERE upto > `+from+`;`)
	return append(lines, cleared...), errors.Join(err, noAnswer)
}

// restore puts the database of a dump in the place of the one that is there. It fills another one beside it, and then both change their names
// in one step: so there is always a whole database in place, also after a loss of power. One that PostgreSQL was removing at that moment stays
// as a ruin that nobody can open. So nothing reads the two others, and a new way back removes them first.
func (d database) restore(ctx context.Context, file string) error {
	err := d.fill(ctx, file)
	if err == nil {
		_, err = d.sql(ctx, "postgres", d.drop(d.newer())+d.alone(d.name)+d.alone(d.older())+"BEGIN;\n"+rename(d.name, d.newer())+rename(d.older(), d.name)+"COMMIT;\n")
	}
	if err != nil {
		_, left := d.sql(ctx, "postgres", d.drop(d.older()))
		return errors.Join(fmt.Errorf("the settings database cannot be put back, and the newer one stays: %w", err), left)
	}
	_, err = d.sql(ctx, "postgres", d.drop(d.newer()))
	return err
}

// fill makes the older database, with the owner and the order of text of the one that is there, and brings it up to what must not go back.
func (d database) fill(ctx context.Context, file string) error {
	create, err := d.sql(ctx, "postgres", `SELECT format('CREATE DATABASE %I OWNER %I TEMPLATE template0 ENCODING %L LC_COLLATE %L LC_CTYPE %L LOCALE_PROVIDER ', `+text(d.older())+`, pg_get_userbyid(datdba), pg_encoding_to_char(encoding), datcollate, datctype)
		|| CASE datlocprovider WHEN 'b' THEN format('builtin BUILTIN_LOCALE %L', datlocale) WHEN 'i' THEN format('icu ICU_LOCALE %L', datlocale) ELSE 'libc' END || ';' FROM pg_database WHERE datname = `+text(d.name)+";")
	if err != nil {
		return err
	}
	if _, err := d.sql(ctx, "postgres", d.drop(d.older())+strings.Join(create, "\n")); err != nil {
		return err
	}
	dump, err := os.Open(file)
	if err != nil {
		return err
	}
	defer dump.Close()
	if _, err := d.run(ctx, Command{Args: d.command("pg_restore", "--exit-on-error", "--single-transaction", "--dbname="+d.older()), In: dump, Limit: databaseLimit}); err != nil {
		return err
	}
	if err := d.keepNumbers(ctx); err != nil {
		return err
	}
	return d.keepEnded(ctx)
}

func (d database) drop(which string) string {
	return "DROP DATABASE IF EXISTS " + name(which) + " WITH (FORCE);\n"
}

// alone ends the connections to a database: one that is in use keeps its name.
func (d database) alone(which string) string {
	return "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = " + text(which) + " AND backend_type = 'client backend' AND pid <> pg_backend_pid();\n"
}

func rename(from, to string) string {
	return "ALTER DATABASE " + name(from) + " RENAME TO " + name(to) + ";\n"
}

// keepNumbers moves each sequence of the older database to where the newer one is. So a number that was given out since
// the backup is never given to another thing, whether a flow has it or not.
func (d database) keepNumbers(ctx context.Context) error {
	statements, err := d.sql(ctx, d.name, `SELECT format('SELECT setval(s, greatest(%s, coalesce(pg_sequence_last_value(s), 0))) FROM (SELECT to_regclass(%L) AS s) q WHERE s IS NOT NULL;', last_value, format('%I.%I', schemaname, sequencename))
		FROM pg_sequences WHERE last_value IS NOT NULL;`)
	if err != nil {
		return err
	}
	_, err = d.sql(ctx, d.older(), strings.Join(statements, "\n"))
	return err
}

// keepEnded ends in the older database what has ended in the newer one: sessions and tokens. A rebuild that has begun comes along.
func (d database) keepEnded(ctx context.Context) error {
	statements, err := d.sql(ctx, d.name, auth.AfterOlder("flo self-update, back to the version before"))
	if err != nil {
		return err
	}
	_, err = d.sql(ctx, d.older(), strings.Join(statements, "\n"))
	return err
}
