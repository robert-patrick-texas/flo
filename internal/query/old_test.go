package query

import (
	"sync"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// change is something that happens to the flow database or the settings while people ask.
type change struct {
	name   string
	change func()
}

func changes(t *testing.T, p *chpool.Pool, s *model.Settings, newSettings func()) []change {
	t.Helper()
	exec := func(statements ...string) func() {
		return func() {
			for _, sql := range statements {
				if err := chdb.Exec(t.Context(), p, sql); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	flows := func(when time.Time) func() {
		return func() {
			store(t, p, counted([]talk{between(s, "198.18.1.10", "203.0.113.200", when, 1<<44), between(s, "198.18.2.10", "198.18.5.10", when, 1<<43), between(s, "198.18.200.5", "198.18.1.11", when, 1<<42)}))
		}
	}
	const rows = "INSERT INTO coverage_1m (time, site, direction, collector, expected, reporting, share) "
	return []change{
		{"flod corrects a minute that was complete", exec(rows+"VALUES ('2026-12-26 14:50:00', 101, 2, 1, 1, 0, 0)", "INSERT INTO router_1m (time, router, domain, collector, site, reporting, sampling) VALUES ('2026-12-26 14:50:00', 301, 0, 1, 101, false, 1)")},
		{"and says that it was complete", exec(rows + "VALUES ('2026-12-26 14:50:00', 101, 2, 1, 1, 1, 1)")},
		{"the parts are joined", exec("OPTIMIZE TABLE coverage_1m FINAL", "OPTIMIZE TABLE router_1m FINAL")},
		{"a rebuild puts another month in place", exec("CREATE TABLE rebuild_coverage_1m AS coverage_1m", "INSERT INTO rebuild_coverage_1m SELECT * REPLACE (if(site = 102 AND toHour(time) = 12, 0.25, share) AS share) FROM coverage_1m FINAL WHERE toYYYYMM(time) = 202612",
			"ALTER TABLE coverage_1m REPLACE PARTITION 202612 FROM rebuild_coverage_1m")},
		{"a router reports less often", exec(`INSERT INTO router_state (router, domain, collector, time, state) VALUES (305, 0, 1, '2026-12-26 15:00:00', '{"active_ms":900000}')`)},
		{"the collector was off after all", exec("ALTER TABLE collector_1m DELETE WHERE time >= '2026-12-26 11:00:00' AND time < '2026-12-26 11:30:00' SETTINGS mutations_sync = 2", "ALTER TABLE coverage_1m DELETE WHERE time >= '2026-12-26 11:00:00' AND time < '2026-12-26 11:30:00' SETTINGS mutations_sync = 2")},
		{"new settings", newSettings},
		{"flows arrive that begin after the newest full minute", flows(at(15, 1))},
		{"a flow arrives late", flows(at(14, 58))},
		{"a flow of two days ago arrives", flows(december(24, 12, 30))},
		{"a rebuild puts a day of flows in place", exec("CREATE TABLE rebuild_flow AS flow", "INSERT INTO rebuild_flow SELECT * REPLACE (bytes * 3 AS bytes) FROM flow WHERE toYYYYMMDD(time) = 20261226", "ALTER TABLE flow REPLACE PARTITION 20261226 FROM rebuild_flow",
			"CREATE TABLE rebuild_site_pair_1m AS site_pair_1m", "INSERT INTO rebuild_site_pair_1m SELECT * REPLACE (bytes * 3 AS bytes) FROM site_pair_1m WHERE toYYYYMMDD(time) = 20261226", "ALTER TABLE site_pair_1m REPLACE PARTITION 20261226 FROM rebuild_site_pair_1m")},
		{"the oldest month goes", exec("ALTER TABLE coverage_1m DROP PARTITION 202611", "ALTER TABLE router_1m DROP PARTITION 202611")},
	}
}

// TestNoOldAnswer: one Querier answers through every change of the flow database and of the settings, and says at once what one that
// was made a moment ago says.
func TestNoOldAnswer(t *testing.T) {
	p, s, more := troubled(t)
	var list []probe
	for i, x := range many(t) {
		if i%6 == 0 {
			list = append(list, x)
		}
	}
	source := &changing{s: s}
	kept := querier(p, s, func(o *Options) { o.Settings = source })
	before := answers(t, kept, list)
	for _, step := range changes(t, p, s, func() { source.set(more) }) {
		step.change()
		got := answers(t, kept, list)
		fresh := answers(t, querier(p, source.Current()), list)
		differences(t, step.name, got, fresh)
		moved := 0
		for i := range fresh {
			if fresh[i] != before[i] {
				moved++
			}
		}
		t.Logf("%s: %d of %d answers changed", step.name, moved, len(list))
		if moved == 0 && step.name != "the parts are joined" {
			t.Errorf("%s: no answer changed, so this proves nothing", step.name)
		}
		before = fresh
	}
}

// changing is a source of settings that a test changes.
type changing struct {
	mu sync.Mutex
	s  *model.Settings
}

func (c *changing) set(s *model.Settings) { c.mu.Lock(); defer c.mu.Unlock(); c.s = s }

func (c *changing) Current() *model.Settings { c.mu.Lock(); defer c.mu.Unlock(); return c.s }
