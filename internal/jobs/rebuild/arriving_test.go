package rebuild

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// arriving is the delivery of a real spool.
type arriving struct {
	fake.Collector
	spool   *spool.Spool
	version uint32
}

func (a *arriving) Status(context.Context) (*control.Status, error) {
	return &control.Status{Settings: a.version, Spool: a.spool.Status()}, nil
}
func (a *arriving) Hold(ctx context.Context, limit time.Duration) (*control.Hold, error) {
	return a.spool.Hold(ctx, limit)
}
func (a *arriving) Held(ctx context.Context, id string) (*control.Hold, error) {
	return a.spool.Held(ctx, id)
}
func (a *arriving) Release(ctx context.Context, id string) error { return a.spool.Release(ctx, id) }

// sorted gives the flows that wait in one order: the routers hand theirs over side by side, so each run has another one.
func (w *world) sorted() (out []model.Flow) {
	for _, x := range w.waiting {
		out = append(out, x.Flows...)
	}
	slices.SortFunc(out, func(x, y model.Flow) int {
		return cmp.Or(cmp.Compare(x.Received, y.Received), cmp.Compare(x.Router, y.Router), cmp.Compare(x.Start, y.Start), x.Src.Compare(y.Src), x.Dst.Compare(y.Dst), cmp.Compare(x.SrcPort, y.SrcPort), cmp.Compare(x.DstPort, y.DstPort),
			cmp.Compare(x.Protocol, y.Protocol), cmp.Compare(x.InIf, y.InIf), cmp.Compare(x.Bytes, y.Bytes))
	})
	return out
}

// Flows go on arriving while the day is copied and swapped, through the real spool. None is lost, and none is there twice.
func TestARebuildWhileFlowsArrive(t *testing.T) {
	t.Parallel()
	run := scenario(t, "case-not-set")
	right := run.Network.Settings
	wrong := clone(t, right)
	ids := without("s03-wan-r01", model.RoleNotSet)(wrong)
	a, b := collected(t, run, wrong), collected(t, scenario(t, "case-not-set"), right)
	before, after := a.sorted(), b.sorted()
	half := len(before) / 2
	b.deliver(0)
	s, err := spool.Open(t.Context(), spool.Options{Directory: t.TempDir(), Collector: 1, Databases: []spool.Database{a.store}, Settings: fake.Settings{S: right}, Clock: model.SystemClock{}, Log: slog.New(slog.DiscardHandler),
		Limits: func() spool.Limits { return spool.Limits{Bytes: 1 << 30, Records: 700, Wait: 10 * time.Millisecond} }})
	must(t, err)
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- s.Run(ctx) }()
	var arrives sync.WaitGroup
	defer arrives.Wait() // a test that failed must not end before them
	defer stop()
	put := func(list []model.Flow, wait time.Duration) {
		for some := range slices.Chunk(list, 300) {
			if err := s.Put(ctx, some); err != nil && ctx.Err() == nil {
				t.Error(err)
			}
			if ctx.Err() != nil {
				return
			}
			time.Sleep(wait) // the pace of the arrival, not a wait for something
		}
	}
	must(t, s.PutHealth(ctx, a.waiting[0].Health[0]))
	put(before[:half], 0)
	for end := time.Now().Add(20 * time.Second); a.records("true") < uint64(half); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the first half is not stored")
		}
	}
	arrived := make(chan struct{})
	arrives.Go(func() { put(after[half:], 30*time.Millisecond); close(arrived) })
	c := &arriving{spool: s, version: right.Version}
	r := New(Options{Flows: func(context.Context) (*chpool.Pool, error) { return a.db, nil }, DB: testdb.Postgres(t), Store: &published{fake.Settings{S: right}, map[uint32]time.Time{}}, Collector: c, poll: 10 * time.Millisecond})
	in := settings.RoleRebuild{Interfaces: ids, Rebuild: apitypes.Rebuild{Kind: "role", From: run.Scenario.From.Add(-time.Hour), To: run.Scenario.From.Add(2 * time.Hour)}}
	runs := 0
	for more := true; more; runs++ { // at least once while flows arrive
		a.rebuild(r, in)
		select {
		case <-arrived:
			more = false
		default:
		}
	}
	must(t, s.Drain(ctx))
	stop()
	must(t, <-ended)
	t.Logf("%d rebuilds while %d flows arrived", runs, len(after)-half)
	a.only = []string{"flow", "interface_1m", "interface_1h", "site_pair_1m", "site_pair_1h", "range_pair_5m", "range_pair_1h", "outside_5m", "outside_1h", "host_5m"} // the measures did not go this way
	a.same(b)
}
