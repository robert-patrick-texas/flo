package migrate_test

import (
	"testing"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// Flows 1, 5 and 6 of contract/flows.md with 100, 1,000 and 10,000 bytes: host_5m has two rows for each, and the rule of
// contract/query.md keeps the one of the near end. S01 is 101, S02 is 102 and DC1 is 201.
func TestAHostRankingAddsUpToTheTotal(t *testing.T) {
	t.Parallel()
	flows := testdb.ClickHouse(t)
	const insert = `INSERT INTO host_5m (time, site, far_site, host, direction, collector, bytes) VALUES
		(now(), 101, 201, '198.18.0.10', 2, 1, 100), (now(), 201, 101, '198.18.200.10', 1, 1, 100),
		(now(), 101, 102, '198.18.0.10', 2, 1, 1000), (now(), 102, 101, '198.18.1.10', 1, 1, 1000),
		(now(), 101, 101, '198.18.0.10', 2, 1, 10000), (now(), 101, 101, '198.18.0.20', 1, 1, 10000)`
	if err := chdb.Exec(t.Context(), flows, insert); err != nil {
		t.Fatal(err)
	}
	// The rank of each site: a field site, a data center, not known, outside, none.
	rank := func(site string) string {
		return "transform(" + site + ", [101, 102, 201, 2, 1, 3], [1, 1, 2, 3, 4, 5], 9)"
	}
	for _, c := range []struct {
		name, where string
		want        uint64
	}{
		{"nothing selected", rank("site") + "<" + rank("far_site") + " OR (" + rank("site") + "=" + rank("far_site") + " AND direction = 2)", 11_100},
		{"S01 selected", "site IN (101) AND (far_site NOT IN (101) OR direction = 2)", 11_100},
		{"S02 selected", "site IN (102) AND (far_site NOT IN (102) OR direction = 2)", 1_000},
		{"S01 and S02 selected", "site IN (101, 102) AND (far_site NOT IN (101, 102) OR direction = 2)", 11_100},
	} {
		got, err := chdb.Number(t.Context(), flows, "SELECT sum(bytes) AS n FROM host_5m WHERE "+c.where)
		if err != nil || got != c.want {
			t.Errorf("%s: %d bytes, want %d (%v)", c.name, got, c.want, err)
		}
	}
}
