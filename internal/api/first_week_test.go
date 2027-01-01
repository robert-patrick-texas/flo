package api

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"
	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/auth"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/imports"
	"github.com/robert-patrick-texas/flo/internal/jobs/rebuild"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/testdb"
	"github.com/robert-patrick-texas/flo/tests/rig"
)

// scene is a made-up network of flogen in both databases: its files went through an import, and its packets through the collector.
type scene struct {
	*bench
	run   *flogen.Run
	truth *model.Truth
	last  uint64 // the newest batch
}

// play makes one. spoil changes what the files say. The scenario ends now.
func play(t *testing.T, name string, spoil func(*model.Settings)) *scene {
	t.Helper()
	b := newBench(t)
	s, err := flogen.Load(filepath.Join("..", "..", "testdata", "scenarios", name+".toml"))
	must(t, err)
	s.From, s.Clock = b.clock.Now().UTC().Truncate(time.Minute).Add(-time.Duration(s.Minutes)*time.Minute), ""
	x := &scene{bench: b, run: &flogen.Run{Scenario: s}}
	must(t, x.run.Prepare())
	if spoil != nil {
		spoil(x.run.Network.Settings)
	}
	dir := t.TempDir()
	must(t, x.run.Network.WriteFiles(dir))
	i := imports.New(imports.Options{DB: b.db, Store: b.store, Folder: dir, Stop: func() int { return 100 }})
	who := audit.Actor{Viewer: auth.Root}
	for _, kind := range []string{"sites", "organizations", "routers", "interfaces", "circuits", "ranges", "labels"} {
		file, err := os.ReadFile(filepath.Join(dir, kind+".csv"))
		must(t, err)
		made, err := i.Create(t.Context(), who, apitypes.ImportInput{Kind: apitypes.ImportInputKind(kind), Name: kind + ".csv", Content: onePrefix(string(file), kind == "ranges")})
		must(t, err)
		raw, _ := json.Marshal(map[string]int64{"import": made.Id})
		_, err = i.Kinds()["import-check"](t.Context(), raw, func(float64) {})
		must(t, err)
		done, err := i.Apply(t.Context(), who, made.Id, apitypes.ImportChoice{})
		if err != nil || done.State != "applied" {
			t.Fatalf("%s: %v %+v", kind, err, done)
		}
	}
	_, err = b.db.Exec(t.Context(), "UPDATE interface_index SET valid = tstzrange(now() - interval '1 month', NULL)")
	must(t, err)
	_, err = b.db.Exec(t.Context(), "UPDATE router SET created_at = $1", s.From.Add(-time.Minute))
	must(t, err)
	(&world{bench: b}).old()
	var batches []*spool.Batch
	batches, x.truth = rig.Collect(t, x.run, b.store.Current(), new(model.TestClock))
	b.clock.Set(s.From.Add(time.Duration(s.Minutes) * time.Minute))
	batches[0].Health = slices.DeleteFunc(batches[0].Health, func(h model.Health) bool { return h.Collector.Time >= b.clock.Now().Unix() }) // what comes later is not there yet
	st := chstore.New(chstore.Options{Name: "main", Clock: model.SystemClock{}, Options: testdb.Reach(t, b.flows), Keep: func() chstore.Keep {
		return chstore.Keep{Flows: 10, Minutes: 30, Hours: 400, RangeHours: 90, Health: 400, DiskPercent: 95}
	}})
	defer st.Close()
	for _, batch := range batches {
		must(t, st.Prepare(batch)(t.Context(), false))
		x.last = batch.Number
	}
	eventually(t, "the question layer sees the flows", func() bool {
		at, err := b.s.Questions.Newest(t.Context())
		return err == nil && !at.IsZero()
	})
	return x
}

// wrong gives what First week says of each router that is not good or not known, by check.
func (x *scene) wrong() map[string]string {
	x.t.Helper()
	out := map[string]string{}
	for _, r := range made[apitypes.RouterChecksList](x.bench, x.admin, "GET", "/routers/checks", nil).Items {
		for _, c := range r.Checks {
			if c.State == "fix" {
				out[r.Router.Name+" "+string(c.Id)] = c.Text
			}
		}
	}
	return out
}

// TestFirstWeekSaysWhatTheScenarioSays plays made-up routers with one thing wrong, or with nothing.
func TestFirstWeekSaysWhatTheScenarioSays(t *testing.T) {
	for name, want := range map[string]map[string]string{
		"case-egress-only":   {"s03-wan-r01 roles": "1 proposal. Not measured as it arrives"},
		"case-lans":          {"s16-wan-r01 roles": "Also measured as it arrives"},
		"case-lans-mute":     {"s06-wan-r01 roles": "A LAN is not measured as traffic leaves"},
		"case-not-set":       {"s03-wan-r01 roles": "1 interface without a role"},
		"case-sampled":       {"s03-wan-r01 loss": "One packet in 100"},
		"case-timeouts":      {"dc1-hub-r01 timeouts": "2 minutes, not 60 seconds", "dc1-inside-r01 timeouts": "5 minutes, not 60 seconds. Inactive 30 seconds, not 15"},
		"case-clock-ahead":   {"s03-wan-r01 clock": "The clock is 10 minutes ahead"},
		"case-vendor-fields": {},
	} {
		t.Run(name, func(t *testing.T) {
			x := play(t, name, nil)
			if got := x.wrong(); !maps.Equal(got, want) {
				t.Errorf("First week says %q, want %q", got, want)
			}
		})
	}
}

// stored is a flod that has stored every batch.
type stored struct {
	fake.Collector
	x    *scene
	hold control.Hold
}

func (f *stored) Hold(_ context.Context, limit time.Duration) (*control.Hold, error) {
	f.hold = control.Hold{ID: "x", Ends: time.Now().Add(limit)}
	return &f.hold, nil
}

func (f *stored) Held(context.Context, string) (*control.Hold, error) { return &f.hold, nil }

func (f *stored) Status(context.Context) (*control.Status, error) {
	return &control.Status{Settings: f.x.store.Current().Version, Spool: control.SpoolStatus{Batch: f.x.last, Hold: &f.hold, Databases: []control.Feed{{Name: "main", Stored: f.x.last}}}}, nil
}

// TestTheProposalsMendTheTotals: nobody has said that two routers measure where traffic leaves. An admin confirms what flo proposes for S06, and has the
// stored flows counted again. The line of S16 has a monitor too many, so flo proposes nothing there, and the admin says it by hand. Then every total is
// that of the truth.
func TestTheProposalsMendTheTotals(t *testing.T) {
	x := play(t, "case-lans", func(s *model.Settings) {
		for i := range s.Interfaces {
			s.Interfaces[i].Measured = ""
		}
	})
	names := func() (out []string) {
		for _, p := range made[listOf[apitypes.MeasuredProposal]](x.bench, x.admin, "GET", "/interfaces/proposals", nil).Items {
			out = append(out, p.Router.Name+" "+p.Interface.Name+" "+string(p.Measured)+" "+string(p.Propose))
		}
		return out
	}
	if got, want := names(), []string{"s06-wan-r01 Te0/0/2 arriving leaving", "s06-wan-r01 Tunnel1 arriving leaving"}; !slices.Equal(got, want) {
		t.Fatalf("flo proposes %q, want %q", got, want)
	}
	lines := func(router string) (ids []int64) {
		for _, i := range x.store.Current().Interfaces {
			if x.s.Questions.Ref("router", i.Router).Name == router && i.Role != model.RoleHosts {
				ids = append(ids, int64(i.ID))
			}
		}
		return ids
	}
	change := apitypes.MeasuredChange{Interfaces: lines("s06-wan-r01"), Measured: "leaving", Rebuild: true}
	version := x.store.Current().Version
	if e := made[apitypes.Effect](x.bench, x.admin, "POST", "/interfaces/measured?dry_run=true", change); e.RecordsChanged == nil || *e.RecordsChanged == 0 || len(e.Warnings) == 0 {
		t.Errorf("Check says %+v", e)
	}
	if len(names()) != 2 || x.store.Current().Version != version {
		t.Error("Check changed something")
	}
	made[apitypes.Effect](x.bench, x.admin, "POST", "/interfaces/measured", change)
	if got := names(); len(got) != 0 {
		t.Errorf("flo still proposes %q", got)
	}
	made[apitypes.Effect](x.bench, x.admin, "POST", "/interfaces/roles", apitypes.RoleChange{Interfaces: lines("s16-wan-r01"), Measured: "leaving", RebuildFrom: x.truth.From.Add(-time.Hour)})
	r := rebuild.New(rebuild.Options{Flows: func(context.Context) (*chpool.Pool, error) { return x.flows, nil }, DB: x.db, Store: x.store, Collector: &stored{x: x}})
	jobs, err := x.db.Query(t.Context(), "SELECT input FROM job WHERE kind = 'rebuild' ORDER BY id DESC LIMIT 2")
	must(t, err)
	inputs, err := pgx.CollectRows(jobs, pgx.RowTo[[]byte])
	must(t, err)
	for _, raw := range inputs {
		must(t, second(r.Kinds()[rebuild.Kind](t.Context(), raw, func(float64) {})))
	}
	x.truth.Groups, x.truth.Providers = nil, nil // flogen has others than an import
	rig.Equal(t, rig.Questions(x.flows, x.store.Current(), x.truth), x.store.Current(), x.truth)
}

func second[A, B any](_ A, b B) B { return b }

// onePrefix leaves out the first of two rows for one prefix: flogen gives two sites near each other one public address, and the later one is that of the
// scenario.
func onePrefix(file string, prefixes bool) string {
	lines := strings.SplitAfter(file, "\n")
	return strings.Join(slices.DeleteFunc(lines, func(line string) bool {
		prefix, _, _ := strings.Cut(line, ",")
		return prefixes && strings.LastIndex(file, "\n"+prefix+",") > strings.Index(file, "\n"+line)
	}), "")
}
