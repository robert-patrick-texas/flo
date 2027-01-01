package servercount

import (
	"context"
	"encoding/json"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/jobs/rebuild"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/servers"
	flosettings "github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/tests/rig"
)

// rebuilt is what the real correction needs of the settings.
type rebuilt struct{ fake.Settings }

func (rebuilt) Refresh(context.Context) error                        { return nil }
func (rebuilt) NoteRebuilt(context.Context, uint32, time.Time) error { return nil }

// A router had no role, so nothing that it saw counted. After the correction every server and every host pair has the traffic that it would have had with
// the right role from the start, also from batches that came while flo corrected the day.
func TestACorrectionOfStoredFlows(t *testing.T) {
	t.Parallel()
	var table *servers.Table // the same for both: the order of the flows in a batch is another one each time
	play := func(right bool) (*world, *flogen.Run, []int64) {
		s, err := flogen.Load(filepath.Join("..", "..", "..", "testdata", "scenarios", "case-not-set.toml"))
		must(t, err)
		s.Faults, s.Minutes = nil, 4
		run := &flogen.Run{Scenario: s}
		must(t, run.Prepare())
		run.Network.Settings.ASFile = ""
		raw, err := json.Marshal(run.Network.Settings)
		must(t, err)
		used := new(model.Settings)
		must(t, json.Unmarshal(raw, used))
		var ids []int64
		if !right {
			ids = spoil(used)
		}
		w := newWorld(t)
		batches, _ := rig.Collect(t, run, used, w.clock)
		if table == nil {
			table = firstHosts(t, batches[0].Flows)
		}
		w.servers.table = table
		for i, b := range batches {
			if i == 1 {
				w.tick() // the first batch is there, and the others come while flo counts
				w.count()
			}
			must(t, w.store.Prepare(b)(t.Context(), false))
			w.know(1, b.Number, b.Flows)
		}
		if len(batches) < 2 {
			t.Fatal("one batch proves too little")
		}
		w.tick()
		return w, run, ids
	}
	good, _, _ := play(true)
	bad, run, ids := play(false)
	want := good.everything()
	good.right("with the right role", good.plain(good.servers.table, nil))
	if before := bad.everything(); len(want["server_5m"]) == len(before["server_5m"]) || len(want["host_pair_1h"]) == len(before["host_pair_1h"]) {
		t.Fatal("the role makes no difference")
	}
	bad.flod.status.Settings = run.Network.Settings.Version
	r := rebuild.New(rebuild.Options{Flows: bad.options().Flows, DB: bad.pg, Store: rebuilt{fake.Settings{S: run.Network.Settings}}, Collector: bad.flod, Counts: bad.c.Again})
	from := run.Scenario.From
	raw, err := json.Marshal(flosettings.RoleRebuild{Interfaces: ids, Rebuild: apitypes.Rebuild{Kind: "role", From: from.Add(-time.Hour), To: from.Add(2 * time.Hour)}})
	must(t, err)
	_, err = r.Kinds()[rebuild.Kind](t.Context(), raw, func(float64) {})
	must(t, err)
	bad.right("after the correction", want)
	bad.tick()
	if bad.jobs() != 0 {
		t.Error("the totals are right, and there is a job")
	}
	bad.right("a tick later", want)
}

// everything reads all tables.
func (w *world) everything() rows {
	out := rows{}
	for _, k := range w.c.kinds {
		for _, table := range k.tables() {
			out[table] = w.stored(table)
		}
	}
	return out
}

// firstHosts makes servers of the first hosts of a batch, and one of all the others.
func firstHosts(t *testing.T, flows []model.Flow) *servers.Table {
	t.Helper()
	list := []servers.Entry{{Server: 150, Range: netip.MustParsePrefix("198.18.0.0/15"), Own: true}}
	for i, f := range flows[:40] {
		list = append(list, servers.Entry{Server: uint32(200 + i/2), Range: netip.PrefixFrom(f.Src.Unmap(), f.Src.Unmap().BitLen()), Own: i%2 == 0, Public: i%3 == 0})
	}
	table, err := servers.New(list)
	must(t, err)
	return table
}

// spoil takes the roles of a router away, and gives its interfaces.
func spoil(s *model.Settings) (ids []int64) {
	for i := range s.Interfaces {
		for _, r := range s.Routers {
			if x := &s.Interfaces[i]; r.ID == x.Router && r.Name == "s03-wan-r01" && x.Role.Entry() {
				x.Role, ids = model.RoleNotSet, append(ids, int64(x.ID))
			}
		}
	}
	return ids
}

// Held is a hold that lasts.
func (f *collector) Held(_ context.Context, id string) (*control.Hold, error) {
	return &control.Hold{ID: id, Ends: time.Now().Add(control.MaxHold)}, nil
}
