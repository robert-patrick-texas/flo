package settings

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Open connects to the settings database, for flo-api and flo-worker alike. connection is the option postgres.connection,
// and program shows in the list of the database's connections. A statement that runs for longer than a minute is stopped.
func Open(ctx context.Context, connection, program string) (*pgxpool.Pool, error) {
	c, err := pgxpool.ParseConfig(connection)
	if err != nil {
		return nil, fmt.Errorf("the option postgres.connection cannot be read: %w", err)
	}
	c.MaxConns = 20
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
