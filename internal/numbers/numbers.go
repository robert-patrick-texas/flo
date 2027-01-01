// Package numbers keeps the promise that a number in a flow record is never given to another thing, also after an
// older copy of the settings database is put back. Stored flows and the published settings are newer than the copy, so
// they know numbers that the copy would give out again. flo restore and the rollback of flo self-update both call
// Raise, before any service starts.
package numbers

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"github.com/ClickHouse/ch-go/chpool"
	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// column is one that gives out numbers, and where stored flows have them.
type column struct {
	table, name string
	stored      []string // queries with one number, n
}

var columns = []column{
	{"region", "id", nil},
	{"site", "id", []string{"SELECT toUInt64(greatest(max(src_site), max(dst_site))) AS n FROM site_pair_1h", "SELECT toUInt64(greatest(max(src_site), max(dst_site))) AS n FROM flow"}},
	{"router", "id", []string{"SELECT toUInt64(max(router)) AS n FROM interface_1h", "SELECT toUInt64(max(router)) AS n FROM router_1m"}},
	{"interface", "id", nil}, // flows have the index and not this number
	{"circuit", "id", nil},
	{"organization", "id", nil},
	{"label", "id", nil},
	{"traffic_group", "id", nil},
	{"category", "id", []string{"SELECT toUInt64(max(category)) AS n FROM site_pair_1h", "SELECT toUInt64(max(category)) AS n FROM flow"}},
	{"tag", "id", []string{"SELECT toUInt64(max(arrayMax(tags))) AS n FROM flow"}},
	{"rule", "number", []string{"SELECT toUInt64(max(rule)) AS n FROM flow"}},
	{"range_number", "number", []string{"SELECT toUInt64(greatest(max(src_range), max(dst_range))) AS n FROM range_pair_1h", "SELECT toUInt64(greatest(max(src_range), max(dst_range))) AS n FROM flow"}},
	{"server", "id", []string{"SELECT toUInt64(greatest(max(server), max(far_server))) AS n FROM server_1h", "SELECT toUInt64(greatest(max(server), max(far_server))) AS n FROM server_5m"}},
	{"connection", "id", nil},
	{"tunnel", "id", []string{"SELECT toUInt64(max(tunnel)) AS n FROM tunnel_1h", "SELECT toUInt64(max(tunnel)) AS n FROM tunnel_5m"}},
	{"settings_version", "version", []string{"SELECT toUInt64(max(settings)) AS n FROM flow", "SELECT toUInt64(max(settings)) AS n FROM collector_1m"}},
}

// Raise moves each sequence of the settings database above every number that the flow database or the published
// settings file uses. It never lowers one, so it is safe to repeat. A settings file that is not there is no mistake.
func Raise(ctx context.Context, settings *pgx.Conn, flows *chpool.Pool, file string) error {
	published, err := model.ReadSettings(file)
	if errors.Is(err, fs.ErrNotExist) {
		published = new(model.Settings)
	} else if err != nil {
		return err
	}
	used := highest(published)
	for _, c := range columns {
		n := used[c.table]
		for _, sql := range c.stored {
			stored, err := chdb.Number(ctx, flows, sql)
			if err != nil {
				return fmt.Errorf("the flow database cannot say which numbers of %s are used: start it, and try again: %w", c.table, err)
			}
			n = max(n, stored)
		}
		// A fixed number such as 1 for "outside" is lower than every sequence.
		_, err := settings.Exec(ctx, `SELECT setval(s, $3) FROM (SELECT pg_get_serial_sequence($1, $2)::regclass AS s) q
			WHERE $3 >= $4 AND $3 > coalesce(pg_sequence_last_value(s), 0)`, c.table, c.name, int64(n), first(c.table))
		if err != nil {
			return fmt.Errorf("the numbers of %s cannot be raised: %w", c.table, err)
		}
	}
	return nil
}

func first(table string) int64 {
	if table == "settings_version" {
		return 1
	}
	return model.FirstNumber
}

// highest gives the highest number of each list of a settings file, by the name of its table.
func highest(s *model.Settings) map[string]uint64 {
	used := map[string]uint64{"settings_version": uint64(s.Version)}
	top(used, "region", s.Regions, func(x model.Region) uint32 { return x.ID })
	top(used, "site", s.Sites, func(x model.Site) uint32 { return x.ID })
	top(used, "router", s.Routers, func(x model.Router) uint32 { return x.ID })
	top(used, "interface", s.Interfaces, func(x model.Interface) uint32 { return x.ID })
	top(used, "circuit", s.Circuits, func(x model.Circuit) uint32 { return x.ID })
	top(used, "organization", s.Organizations, func(x model.Organization) uint32 { return x.ID })
	top(used, "label", s.Labels, func(x model.Label) uint32 { return x.ID })
	top(used, "traffic_group", s.Groups, func(x model.Group) uint32 { return x.ID })
	top(used, "category", s.Categories, func(x model.Category) uint32 { return uint32(x.ID) })
	top(used, "tag", s.Tags, func(x model.Tag) uint32 { return x.ID })
	top(used, "range_number", s.Ranges, func(x model.Range) uint32 { return x.Number })
	top(used, "range_number", s.Providers, func(x model.Provider) uint32 { return x.Number })
	top(used, "connection", s.Connections, func(x model.Connection) uint32 { return x.ID })
	for _, c := range s.Connections {
		top(used, "tunnel", c.Tunnels, func(x model.Tunnel) uint32 { return x.ID })
	}
	rule := func(r model.Rule) uint32 { return r.Number }
	for _, c := range s.Categories {
		top(used, "rule", c.Rules, rule)
	}
	for _, t := range s.Tags {
		top(used, "rule", t.Rules, rule)
	}
	return used
}

func top[T any](used map[string]uint64, table string, list []T, number func(T) uint32) {
	for _, x := range list {
		used[table] = max(used[table], uint64(number(x)))
	}
}
