package rebuild

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// reopen waits until the flow database is back.
func (w *world) reopen() {
	w.t.Helper()
	for end := time.Now().Add(time.Minute); ; time.Sleep(100 * time.Millisecond) {
		p, err := chdb.Open(w.t.Context(), chdb.Options{Address: os.Getenv("FLO_TEST_CLICKHOUSE"), Database: w.name, User: "default"})
		if err == nil {
			if _, err = chdb.Number(w.t.Context(), p, "SELECT toUInt64(1) AS n"); err == nil {
				w.t.Cleanup(p.Close)
				w.db = p
				return
			}
			p.Close()
		}
		if time.Now().After(end) {
			w.t.Fatal(err)
		}
	}
}

// ClickHouse is killed in each swap of a rebuild, one after the other, and the job begins again each time. No flow counts twice, also not
// those of the other days of the month: their records may be gone, so nothing could make their totals again. FLO_TEST_CONTAINER names the
// container, as in package chstore. Nothing else may use it.
func TestAServerThatIsKilledInASwap(t *testing.T) {
	container := os.Getenv("FLO_TEST_CONTAINER")
	if container == "" {
		t.Skip("set FLO_TEST_CONTAINER to a ClickHouse container that this test may kill")
	}
	docker := func(args ...string) {
		if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
			t.Errorf("docker %v: %v: %s", args, err, out)
		}
	}
	run := scenario(t, "case-not-set")
	right := run.Network.Settings
	wrong := clone(t, right)
	ids := without("s03-wan-r01", model.RoleNotSet)(wrong)
	a := collected(t, run, wrong)
	a.deliver(0)
	must(t, chdb.Exec(t.Context(), a.db, "INSERT INTO site_pair_1h (time, src_site, dst_site, category, initiator, collector, bytes, packets, flows, batch) SELECT toDateTime('2026-12-01 00:00:00', 'UTC') + 3600 * number, 101, 102, 101, 1, 1, 1000000, 1000, 10, 1 FROM numbers(300)"))
	raw, err := json.Marshal(settings.RoleRebuild{Interfaces: ids, Rebuild: apitypes.Rebuild{Kind: "role", From: run.Scenario.From.Add(-time.Hour), To: run.Scenario.From.Add(2 * time.Hour)}})
	must(t, err)
	records := a.records("true")
	pg := testdb.Postgres(t)
	for nth, killed := 1, true; killed; nth++ {
		killed = false
		swaps, gone := 0, make(chan struct{})
		f := &flod{world: a, version: right.Version}
		f.asked = func(what string) {
			if what != "held" {
				return
			}
			if swaps++; swaps == nth { // the swap begins when this comes back
				killed = true
				go func() { docker("kill", container); close(gone) }()
				time.Sleep(time.Duration(8+rand.IntN(12)) * time.Millisecond) // docker needs about as long, and a random moment is the point here
			}
		}
		_, err := a.rebuilder(pg, right, f).run(t.Context(), raw, func(float64) {})
		if killed {
			<-gone
			docker("start", container)
			a.reopen()
		} else {
			must(t, err)
		}
		if n := a.records("true"); n != records {
			t.Fatalf("after a kill in swap %d there are %d records, want %d", nth, n, records)
		}
		if n := a.count("SELECT toUInt64(sum(bytes)) AS n FROM site_pair_1h WHERE time < '2026-12-14 00:00:00'"); n != 300_000_000 {
			t.Fatalf("after a kill in swap %d the other days of the month have %d bytes, want 300000000", nth, n)
		}
	}
	must(t, chdb.Exec(t.Context(), a.db, "ALTER TABLE site_pair_1h DELETE WHERE time < '2026-12-14 00:00:00' SETTINGS mutations_sync = 2"))
	a.agrees()
}
