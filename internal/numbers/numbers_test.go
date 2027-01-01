package numbers

import (
	"path/filepath"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// The copy that was put back is a day old: it does not know the last sites and ranges. Without Raise the next site
// would get the number of one that stored flows still name.
func TestNumbersAfterARestore(t *testing.T) {
	pool, flows := testdb.Postgres(t), testdb.ClickHouse(t)
	conn, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	for _, sql := range []string{
		"INSERT INTO site_pair_1h (time, src_site, dst_site, category) VALUES (now(), 140, 1, 120)",
		"INSERT INTO range_pair_1h (time, src_range, dst_range) VALUES (now(), 1, 2400)",
		"INSERT INTO server_1h (time, server, far_server, direction) VALUES (now(), 4000000, 4000007, 1)",
		"INSERT INTO tunnel_1h (time, tunnel, direction) VALUES (now(), 4000010, 1)",
		"INSERT INTO flow (time, rule, tags, settings) VALUES (now(), 180, [101, 107], 60)",
	} {
		if err := chdb.Exec(t.Context(), flows, sql); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(t.TempDir(), "settings.json")
	if err := Raise(t.Context(), conn.Conn(), flows, file); err != nil {
		t.Fatalf("without a settings file: %v", err)
	}
	s := &model.Settings{Version: 61, Interfaces: []model.Interface{{ID: 512, Role: model.RoleHosts}}, Ranges: []model.Range{{Number: 2300, Scope: model.ScopePrivate}}, Providers: []model.Provider{{Number: 2410}},
		Connections: []model.Connection{{ID: 140, Tunnels: []model.Tunnel{{ID: 4000001}}}}}
	if err := model.WriteSettings(file, s); err != nil {
		t.Fatal(err)
	}
	for range 2 { // safe to repeat
		if err := Raise(t.Context(), conn.Conn(), flows, file); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		table, column string
		want          int64
	}{
		{"site", "id", 141}, {"category", "id", 121}, {"range_number", "number", 2411}, {"tag", "id", 108},
		{"rule", "number", 181}, {"settings_version", "version", 62}, {"interface", "id", 513}, {"server", "id", 4000008}, {"tunnel", "id", 4000011}, {"connection", "id", 141},
		{"router", "id", 100}, {"label", "id", 100}, // nothing used one: the sequence begins as it should
	} {
		var next int64
		if err := conn.QueryRow(t.Context(), "SELECT nextval(pg_get_serial_sequence($1, $2))", c.table, c.column).Scan(&next); err != nil || next != c.want {
			t.Errorf("the next %s is %d, want %d (%v)", c.table, next, c.want, err)
		}
	}
}
