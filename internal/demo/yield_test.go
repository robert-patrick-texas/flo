package demo

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// TestTheDemoGivesWay: the disk is fuller than its limit allows, and other files fill it. The oldest day of the demo goes all the same, for its flows
// are made up, and also while nobody looks at it. Nothing of the real network does. Where there is no demo, none is made. After an update the demo is
// of the version before, and lacks the newest tables.
func TestTheDemoGivesWay(t *testing.T) {
	t.Parallel()
	p, real := place(t), testdb.ClickHouse(t)
	small := oneDay(t)
	small.Rate = 1
	must(t, Fill(t.Context(), p, small))
	must(t, chdb.Exec(t.Context(), real, "INSERT INTO flow (time) SELECT toDateTime('2026-12-01 10:00:00', 'UTC') + INTERVAL number DAY FROM numbers(5)"))
	demo, err := chdb.Open(t.Context(), p.Flows)
	must(t, err)
	defer demo.Close()
	p.Limits.Beside, p.Limits.DiskPercent = testdb.Text(t, real, "SELECT currentDatabase() AS n"), 1
	const days = "SELECT toString(arraySort(groupUniqArray(toYYYYMMDD(time)))) AS n FROM flow"
	must(t, chdb.Exec(t.Context(), demo, "DROP TABLE removed_part"))
	must(t, chdb.Exec(t.Context(), demo, "ALTER TABLE migration DELETE WHERE number >= 503 SETTINGS mutations_sync = 1"))
	before, others := strings.Split(testdb.Text(t, demo, days), ","), testdb.Text(t, real, days)
	clock := now
	k := keeper(t, p, &clock)
	k.shown = shownIs(false)
	for range 2 { // the second time it waits its ten minutes
		must(t, k.Tick(t.Context()))
		if after := testdb.Text(t, demo, days); len(before) < 2 || after != "["+strings.Join(before[1:], ",") {
			t.Errorf("the demo had %s, and has %s", before, after)
		}
	}
	if got := testdb.Text(t, real, days); got != others {
		t.Errorf("the real network had %s, and has %s", others, got)
	}
	noSpace(t, Room(t.Context(), p))
	must(t, Clear(t.Context(), p))
	must(t, k.Tick(t.Context()))
	if n := testdb.Text(t, real, "SELECT toString(count()) AS n FROM system.databases WHERE name = '"+p.Flows.Database+"'"); n != "0" {
		t.Error("a demo that is gone has a flow database again")
	}
	must(t, chdb.Exec(t.Context(), real, "CREATE DATABASE "+p.Flows.Database)) // the test removes it
}

// TestARemovedDemoStaysAway: flo demo remove takes the demo away just after flo-worker saw it. Nothing makes its flow database again, for flo demo
// refuses one that it did not make.
func TestARemovedDemoStaysAway(t *testing.T) {
	t.Parallel()
	p, real := place(t), testdb.ClickHouse(t)
	small := oneDay(t)
	small.Rate = 1
	must(t, Fill(t.Context(), p, small))
	s := p.store()
	defer s.Close()
	must(t, Clear(t.Context(), p))
	_, cleaned := s.Tidy(t.Context())
	if cleaned == nil {
		t.Error("a clean-up of nothing says that all is well")
	}
	w, err := Open(t.Context(), p) // the settings go last
	must(t, err)
	defer w.Close()
	if n := testdb.Text(t, real, "SELECT toString(count()) AS n FROM system.databases WHERE name = '"+p.Flows.Database+"'"); n != "0" {
		t.Error("its flow database is there again")
	}
	p.Postgres = place(t).Postgres
	must(t, Fill(t.Context(), p, small))
}

// TestTheLimitsOfTheDemo come from the options of flod.
func TestTheLimitsOfTheDemo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	must(t, os.WriteFile(dir+"/config.toml", []byte("clickhouse.password_file = \"\"\nretention.disk_percent = 60\nretention.disk_free = \"100 GB\"\nretention.max_size = \"2 TB\"\n"), 0o600))
	c, err := config.Load(dir)
	must(t, err)
	p, err := PlaceOf(c, false)
	must(t, err)
	if k := p.keep(); k.DiskPercent != 60 || k.DiskFree != 100<<30 || k.MaxSize != 2<<40 || k.Beside != "flo" || k.Apart != apart || k.Flows != Days+1 {
		t.Errorf("%+v", k)
	}
}

// TestAShownDemoGivesWay: the pages show the demo. An admin makes a limit smaller, or flo-worker stopped inside a batch and the disk is full since then.
// The next look removes the oldest day all the same, and writes nothing.
func TestAShownDemoGivesWay(t *testing.T) {
	t.Parallel()
	const days = "SELECT toString(arraySort(groupUniqArray(toYYYYMMDD(time)))) AS n FROM flow"
	for name, stopped := range map[string]bool{"a new limit": false, "a batch that was stopped": true} {
		t.Run(name, func(t *testing.T) {
			p := place(t)
			small := oneDay(t)
			small.Rate = 1
			must(t, Fill(t.Context(), p, small))
			clock := now
			k := keeper(t, p, &clock)
			must(t, k.Tick(t.Context()))
			if stopped {
				s := k.world.State
				s.Next = clock.Add(5 * time.Minute)
				must(t, s.write(t.Context(), k.world.DB))
				k.leave()
			}
			demo, err := chdb.Open(t.Context(), p.Flows)
			must(t, err)
			defer demo.Close()
			before := strings.Split(testdb.Text(t, demo, days), ",")
			p.Limits.MaxSize = 1
			k.place = func() (Place, error) { return p, nil }
			clock = clock.Add(10 * time.Minute)
			noSpace(t, k.Tick(t.Context()))
			if after := testdb.Text(t, demo, days); len(before) < 2 || after != "["+strings.Join(before[1:], ",") {
				t.Errorf("the demo had %s, and has %s", before, after)
			}
		})
	}
}
