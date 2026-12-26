package settings

import (
	"context"
	"fmt"
	"reflect"
	"time"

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

// utc turns each time in a value to UTC. PostgreSQL writes a time into JSON in the zone of the connection, and the API,
// the published file and the comparison of two versions must not depend on that.
func utc(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			utc(v.Elem())
		}
	case reflect.Slice, reflect.Array:
		if k := v.Type().Elem().Kind(); k != reflect.Struct && k != reflect.Pointer {
			return
		}
		for i := range v.Len() {
			utc(v.Index(i))
		}
	case reflect.Struct:
		if at, ok := v.Interface().(time.Time); ok {
			if v.CanSet() && !at.IsZero() {
				v.Set(reflect.ValueOf(at.UTC()))
			}
			return
		}
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				utc(v.Field(i))
			}
		}
	}
}
