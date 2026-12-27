package settings

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Open connects to the settings database, for flo-api and flo-worker alike. connection is the option postgres.connection,
// and program shows in the list of the database's connections. A statement that runs for longer than a minute is stopped. A server that
// hangs, as on a disk that does not answer, cannot stop one: so a connection must answer before each use, also
// right after the last one. That is one short round trip.
func Open(ctx context.Context, connection, program string) (*pgxpool.Pool, error) {
	c, err := pgxpool.ParseConfig(connection)
	if err != nil {
		return nil, fmt.Errorf("the option postgres.connection cannot be read: %w", err)
	}
	c.MaxConns = 20
	c.PingTimeout = 2 * time.Second
	c.ShouldPing = func(context.Context, pgxpool.ShouldPingParams) bool { return true }
	if !strings.Contains(connection, "connect_timeout") {
		c.ConnConfig.ConnectTimeout = 5 * time.Second
	}
	p := c.ConnConfig.RuntimeParams
	p["application_name"], p["timezone"], p["statement_timeout"] = program, "UTC", "60s"
	db, err := pgxpool.NewWithConfig(ctx, c)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("the settings database does not answer. Look at systemctl status postgresql: %w", err)
	}
	return db, nil
}

// InDatabase names another database in a connection string of either form.
func InDatabase(connection, name string) string {
	u, err := url.Parse(connection)
	if err != nil || !strings.HasPrefix(u.Scheme, "postgres") {
		return connection + " dbname=" + name // the last one counts
	}
	q := u.Query() // a name there wins over the one in the path
	q.Del("dbname")
	q.Del("database")
	u.Path, u.RawQuery = "/"+name, q.Encode()
	return u.String()
}
