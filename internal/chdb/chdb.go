// Package chdb opens the flow database, ClickHouse. Writers and readers use the pool of ch-go directly.
//
// Values from outside go into a query as parameters, never as text: write {name:UInt32} in the SQL and
// give ch.Query.Parameters. An insert needs async_insert = 0, which Open sets for every query.
package chdb

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"
)

// Options say where the database is.
type Options struct {
	Address  string // host:port of the native protocol
	Database string
	User     string
	Password string
	Conns    int32 // connections at once. 0: 8
}

var databaseName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

// Open connects, and makes the database if it is not there.
func Open(ctx context.Context, o Options) (*chpool.Pool, error) {
	if !databaseName.MatchString(o.Database) {
		return nil, fmt.Errorf("%q cannot be the name of a flow database: use small letters, digits and _", o.Database)
	}
	first, err := ch.Dial(ctx, options(o, "default"))
	if err != nil {
		return nil, fmt.Errorf("the flow database does not answer on %s: look at systemctl status clickhouse-server: %w", o.Address, err)
	}
	err = first.Do(ctx, ch.Query{Body: "CREATE DATABASE IF NOT EXISTS " + o.Database})
	_ = first.Close() // it did its one job
	if err != nil {
		return nil, fmt.Errorf("the flow database %s cannot be made: %w", o.Database, err)
	}
	if o.Conns == 0 {
		o.Conns = 8
	}
	return chpool.New(ctx, chpool.Options{ClientOptions: options(o, o.Database), MaxConns: o.Conns})
}

func options(o Options, database string) ch.Options {
	return ch.Options{Address: o.Address, Database: database, User: o.User, Password: o.Password, DialTimeout: 5 * time.Second,
		ClientName: "flo", Settings: []ch.Setting{ch.SettingInt("async_insert", 0)}}
}

// Exec runs one statement that gives no rows.
func Exec(ctx context.Context, p *chpool.Pool, sql string, params ...proto.Parameter) error {
	return p.Do(ctx, ch.Query{Body: sql, Parameters: params})
}

// Number runs a query whose answer is one UInt64 in a column with the name n.
func Number(ctx context.Context, p *chpool.Pool, sql string, params ...proto.Parameter) (uint64, error) {
	var n proto.ColUInt64
	var last uint64
	err := p.Do(ctx, ch.Query{Body: sql, Parameters: params, Result: proto.Results{{Name: "n", Data: &n}},
		OnResult: func(context.Context, proto.Block) error {
			if n.Rows() > 0 {
				last = n.Row(n.Rows() - 1)
			}
			return nil
		}})
	return last, err
}
