package update

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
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

// newer is the name of the database that a way back sets aside, until the older one is whole in its place.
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

// changes lists what people changed in the database since a time. When the list is too long, it says so at its end.
func (d database) changes(ctx context.Context, since time.Time) ([]string, error) {
	lines, err := d.sql(ctx, d.name, `SELECT concat_ws(' ', to_char(at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI "UTC"'), actor, action, kind, translate(left(coalesce(name, object_id), 200), E'\n\r', '  '))
		FROM audit WHERE at > `+text(since.UTC().Format(time.RFC3339Nano))+` AND action IN ('created', 'changed', 'disabled', 'enabled', 'deleted', 'corrected') ORDER BY id LIMIT `+strconv.Itoa(maxChanges+1)+`;`)
	if len(lines) > maxChanges {
		lines = append(lines[:maxChanges], fmt.Sprintf("and more: this list has only the first %d", maxChanges))
	}
	return lines, err
}

// restore puts the database of a dump in the place of the one that is there. That one is set aside first, and comes back
// when anything fails. So there is always one whole database, also after a loss of power.
func (d database) restore(ctx context.Context, file string) error {
	if err := d.setAside(ctx); err != nil {
		return fmt.Errorf("the settings database cannot be set aside: %w", err)
	}
	dump, err := os.Open(file)
	if err == nil {
		// It takes the name, the owner and the order of text from the dump.
		_, err = d.run(ctx, Command{Args: d.command("pg_restore", "--create", "--exit-on-error", "--dbname=postgres"), In: dump, Limit: databaseLimit})
		_ = dump.Close() // it was only read
	}
	if err == nil {
		err = d.keepNumbers(ctx)
	}
	if err == nil {
		err = d.keepEnded(ctx)
	}
	if err != nil {
		_, back := d.sql(ctx, "postgres", d.drop(d.name)+d.rename(d.newer(), d.name))
		return errors.Join(fmt.Errorf("the settings database cannot be put back, and the newer one stays: %w", err), back)
	}
	_, err = d.sql(ctx, "postgres", d.drop(d.newer()))
	return err
}

func (d database) drop(which string) string {
	return "DROP DATABASE IF EXISTS " + name(which) + " WITH (FORCE);\n"
}

func (d database) rename(from, to string) string {
	return "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = " + text(from) + " AND backend_type = 'client backend' AND pid <> pg_backend_pid();\n" +
		"ALTER DATABASE " + name(from) + " RENAME TO " + name(to) + ";\n"
}

// setAside gives the database its other name. When a database has that name already, a way back stopped half way: that one
// is whole, and the one in its place was never used.
func (d database) setAside(ctx context.Context) error {
	there, err := d.sql(ctx, "postgres", "SELECT datname FROM pg_database WHERE datname = "+text(d.newer())+";")
	if err != nil {
		return err
	}
	if slices.Contains(there, d.newer()) {
		_, err = d.sql(ctx, "postgres", d.drop(d.name))
		return err
	}
	_, err = d.sql(ctx, "postgres", d.rename(d.name, d.newer()))
	return err
}

// keepNumbers moves each sequence of the older database to where the newer one is. So a number that was given out since
// the backup is never given to another thing, whether a flow has it or not.
func (d database) keepNumbers(ctx context.Context) error {
	statements, err := d.sql(ctx, d.newer(), `SELECT format('SELECT setval(s, greatest(%s, coalesce(pg_sequence_last_value(s), 0))) FROM (SELECT to_regclass(%L) AS s) q WHERE s IS NOT NULL;', last_value, format('%I.%I', schemaname, sequencename))
		FROM pg_sequences WHERE last_value IS NOT NULL;`)
	if err != nil {
		return err
	}
	_, err = d.sql(ctx, d.name, strings.Join(statements, "\n"))
	return err
}

// keepEnded ends in the older database what has ended in the newer one: sessions and tokens. A rebuild that has begun comes along.
func (d database) keepEnded(ctx context.Context) error {
	statements, err := d.sql(ctx, d.newer(), auth.AfterOlder("flo self-update, back to the version before"))
	if err != nil {
		return err
	}
	_, err = d.sql(ctx, d.name, strings.Join(statements, "\n"))
	return err
}
