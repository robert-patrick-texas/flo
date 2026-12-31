// Package chdb opens the flow database, ClickHouse. Writers and readers use the pool of ch-go directly.
//
// Values from outside go into a query as parameters, never as text: write {name:UInt32} in the SQL and
// give ch.Query.Parameters. An insert needs async_insert = 0, which Open sets for every query.
package chdb

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/config"
)

// Options say where the database is.
type Options struct {
	Address  string // host:port of the native protocol
	Database string
	User     string
	Password string
	Conns    int32 // connections at once. 0: 8
	Read     bool  // the user may only read (clickhouse.read_user). Then nothing is made. A question sets its own limits
	There    bool  // the database was there a moment ago. When it is gone, it is not made, and each question fails
}

// OptionsFrom reads the options clickhouse.*, with the password from its file. read takes the user who may only read. When
// the file cannot be read, the options have no password, and the error says so.
func OptionsFrom(c *config.Config, read bool) (Options, error) {
	o := Options{Address: c.Text("clickhouse.address"), Database: c.Text("clickhouse.database"), User: c.Text("clickhouse.user"), Read: read}
	key := "clickhouse.password_file"
	if read {
		o.User, key = c.Text("clickhouse.read_user"), "clickhouse.read_password_file"
	}
	file := c.Text(key)
	if file == "" {
		return o, nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return o, fmt.Errorf("the password of the user %s of the flow database cannot be read. flo setup makes the file that %s names: %w", o.User, key, err)
	}
	o.Password = strings.TrimSpace(string(data))
	return o, nil
}

var databaseName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

// Open connects, and makes the database if it is not there. With Read or There it makes nothing: flod and flo setup do that.
func Open(ctx context.Context, o Options) (*chpool.Pool, error) {
	if !databaseName.MatchString(o.Database) {
		return nil, fmt.Errorf("%q cannot be the name of a flow database: use small letters, digits and _", o.Database)
	}
	if !o.Read && !o.There {
		if err := create(ctx, o); err != nil {
			return nil, err
		}
	}
	if o.Conns == 0 {
		o.Conns = 8
	}
	pool, err := chpool.New(ctx, chpool.Options{ClientOptions: options(o, o.Database), MaxConns: o.Conns})
	if err != nil {
		return nil, away(o, err)
	}
	return pool, nil
}

func create(ctx context.Context, o Options) error {
	first, err := ch.Dial(ctx, options(o, "default"))
	if err != nil {
		return away(o, err)
	}
	err = first.Do(ctx, ch.Query{Body: "CREATE DATABASE IF NOT EXISTS " + o.Database})
	_ = first.Close() // it did its one job
	if err != nil {
		return fmt.Errorf("the flow database %s cannot be made: %w", o.Database, err)
	}
	return nil
}

func away(o Options, err error) error {
	return fmt.Errorf("the flow database does not answer on %s: look at systemctl status clickhouse-server: %w", o.Address, err)
}

func options(o Options, database string) ch.Options {
	out := ch.Options{Address: o.Address, Database: database, User: o.User, Password: o.Password, DialTimeout: 5 * time.Second, ClientName: "flo"}
	if !o.Read {
		out.Settings = []ch.Setting{ch.SettingInt("async_insert", 0)}
	}
	return out
}

// Exec runs one statement that gives no rows.
func Exec(ctx context.Context, p *chpool.Pool, sql string, params ...proto.Parameter) error {
	return p.Do(ctx, ch.Query{Body: sql, Parameters: params})
}

// Number runs a query whose answer is one UInt64 in a column with the name n. Write toUInt64(max(batch)) for the batch
// of a summary: that column has a type of its own.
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

// Numbers runs a query whose answer is a list of UInt32 in a column with the name n.
func Numbers(ctx context.Context, db *chpool.Pool, sql string, settings ...ch.Setting) (out []uint32, err error) {
	var n proto.ColUInt32
	err = db.Do(ctx, ch.Query{Body: sql, Settings: settings, Result: proto.Results{{Name: "n", Data: &n}}, OnResult: func(context.Context, proto.Block) error {
		out = append(out, n...)
		return nil
	}})
	return out, err
}
