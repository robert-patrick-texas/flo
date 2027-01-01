package tunnels

import (
	"context"
	"fmt"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/spread"
	"github.com/robert-patrick-texas/flo/internal/tally"
	"github.com/robert-patrick-texas/flo/internal/testdb"
	"github.com/robert-patrick-texas/flo/internal/tunnels"
	"github.com/robert-patrick-texas/flo/tests/rig"
)

var must = testdb.Must

var reader = model.Viewer{Key: "account:101", Account: 101, Name: "Example Reader", Role: model.ReadOnly}

// world is the network of case-vpn after the collector took its flows. Its tunnels are counted by a plain loop.
type world struct {
	*Page
	t        *testing.T
	db       *chpool.Pool
	settings *model.Settings
	truth    *model.Truth
	flows    []model.Flow // as flod stored them
	base     []*spool.Batch
	store    *chstore.Store
	batch    uint64               // the last one that is stored
	began    map[uint32]time.Time // what these tunnels had before is not counted. count leaves it out
	until    time.Time            // what was stored before is counted
	version  uint64
	period   model.TimeRange
}

// newWorld plays the scenario. change alters the settings before the collector gets them, and the scenario before it runs.
func newWorld(t *testing.T, change func(*model.Settings), faults ...flogen.Fault) *world {
	t.Helper()
	t.Parallel()
	s, err := flogen.Load(filepath.Join("../../../testdata/scenarios", "case-vpn.toml"))
	must(t, err)
	s.Faults = faults
	r := &flogen.Run{Scenario: s}
	must(t, r.Prepare())
	w := &world{t: t, db: testdb.ClickHouse(t), settings: r.Network.Settings}
	w.settings.ASFile = ""
	if change != nil {
		change(w.settings)
	}
	w.base, w.truth = rig.Collect(t, r, w.settings, new(model.TestClock))
	keep := chstore.Keep{Flows: 10, Minutes: 30, Hours: 400, RangeHours: 90, Health: 400, DiskPercent: 95}
	w.store = chstore.New(chstore.Options{Name: "main", Clock: model.SystemClock{}, WithoutTables: true, Keep: func() chstore.Keep { return keep }, Options: testdb.Reach(t, w.db)})
	t.Cleanup(w.store.Close)
	w.stored(w.base)
	w.period = model.TimeRange{From: w.truth.From, To: w.truth.To}
	w.until = w.truth.To.Add(5 * time.Minute)
	w.Page = w.asked(2 * time.Minute) // as soon as the last minute has arrived
	w.count()
	return w
}

// stored puts batches into the flow database, each with the next number.
func (w *world) stored(batches []*spool.Batch) {
	w.t.Helper()
	for _, b := range batches {
		w.batch++
		b.Number = w.batch
		w.flows = append(w.flows, b.Flows...)
		must(w.t, w.store.Prepare(b)(w.t.Context(), false))
	}
}

// asked is the page so long after the traffic.
func (w *world) asked(after time.Duration) *Page {
	clock := new(model.TestClock)
	clock.Set(w.truth.To.Add(after))
	return &Page{Settings: fake.Settings{S: w.settings}, Questions: query.New(query.Options{Pool: w.db, Settings: fake.Settings{S: w.settings}, Clock: clock, Directory: fake.Directory{}, Limits: func() query.Limits {
		return query.Limits{Timeout: 20 * time.Second, Memory: 4 << 30, ReadRecords: 1e9, AtOnce: 8, PerAccount: 6, Cores: 4}
	}})}
}

func (w *world) run(sql string) {
	w.t.Helper()
	must(w.t, w.db.Do(w.t.Context(), ch.Query{Body: sql}))
}

type tunnelKey struct {
	at          int64
	tunnel      uint32
	direction   model.Direction
	wrap        tunnels.Wrap
	six         bool
	stepSeconds int64
}

// count fills the two tables by the settings of now, as flo-worker does, and says that everything is counted.
func (w *world) count() {
	w.t.Helper()
	w.madeOf = nil // the tunnels can have changed in these very settings
	table, err := w.settings.Tunnels()
	must(w.t, err)
	sums := map[tunnelKey]model.Amount{}
	for i := range w.flows {
		f := &w.flows[i]
		if f.Mark != model.Outside {
			continue
		}
		from, to := f.Record.Span()
		tunnel, in, wrap := table.Find(f.Src, f.Dst, f.Protocol, f.SrcPort, f.DstPort)
		if tunnel == 0 || time.UnixMilli(from).Before(w.began[tunnel]) {
			continue
		}
		direction := model.Out
		if in {
			direction = model.In
		}
		for _, step := range []int64{spread.Five, spread.Hour} {
			spread.Over(from, to, model.Amount{Bytes: f.Bytes, Packets: f.Packets, Flows: 1}, step, func(at int64, part model.Amount) {
				k := tunnelKey{at / 1000, tunnel, direction, wrap, f.Src.Is6(), step / 1000}
				sum := sums[k]
				sum.Add(part)
				sums[k] = sum
			})
		}
	}
	for step, name := range map[int64]string{300: "tunnel_5m", 3600: "tunnel_1h"} {
		w.run("TRUNCATE TABLE " + name)
		var rows []string
		for k, a := range sums {
			if k.stepSeconds == step {
				rows = append(rows, fmt.Sprintf("(%d, %d, %d, %d, %d, 1, %d, %d, %d, 1)", k.at, k.tunnel, k.direction, k.wrap, 4+2*boolInt(k.six), a.Bytes, a.Packets, a.Flows))
			}
		}
		if len(rows) > 0 {
			w.run("INSERT INTO " + name + " (time, tunnel, direction, wrap, ip_version, collector, bytes, packets, flows, batch) SELECT toDateTime(c1, 'UTC'), c2, c3, c4, c5, c6, c7, c8, c9, c10 FROM VALUES (" + strings.Join(rows, ", ") + ")")
		}
	}
	w.said(tally.State{Until: uint32(w.until.Unix()), Rule: table.Mark()})
}

// said writes how far flo-worker counted: up to the last batch, when nothing else is said.
func (w *world) said(s tally.State) {
	w.version++
	s.Collector, s.Batch = 1, w.batch
	s.Taken = max(s.Taken, s.Batch)
	s.Version = w.version
	w.run(tally.Insert(tally.Tunnels, s))
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (w *world) connection(name string) *model.Connection {
	i := slices.IndexFunc(w.settings.Connections, func(c model.Connection) bool { return c.Name == name })
	return &w.settings.Connections[i]
}

func (w *world) siteOf(code string) *model.Site {
	i := slices.IndexFunc(w.settings.Sites, func(s model.Site) bool { return s.Code == code })
	return &w.settings.Sites[i]
}

func (w *world) compare(ctx context.Context) (*apitypes.ConnectionsCompared, map[string]*apitypes.ConnectionCompared) {
	w.t.Helper()
	got, err := w.Compare(ctx, reader, apitypes.ConnectionsCompare{Time: w.period})
	must(w.t, err)
	by := map[string]*apitypes.ConnectionCompared{}
	for i := range got.Items {
		by[got.Items[i].Connection.Name] = &got.Items[i]
	}
	return got, by
}

// plain adds up what the Internet routers saw between the addresses of a tunnel, without the rule of internal/tunnels.
func (w *world) plain(t *model.Tunnel, mine func(own uint16, protocol uint8) bool) (in, out float64) {
	for i := range w.flows {
		f := &w.flows[i]
		if f.Mark != model.Outside {
			continue
		}
		other := func(a netip.Addr) bool {
			return len(t.Other) == 0 || slices.ContainsFunc(t.Other, func(p netip.Prefix) bool { return p.Contains(a) })
		}
		switch {
		case slices.Contains(t.Outside, f.Dst) && other(f.Src) && mine(f.DstPort, f.Protocol):
			in += float64(f.Bytes)
		case slices.Contains(t.Outside, f.Src) && other(f.Dst) && mine(f.SrcPort, f.Protocol):
			out += float64(f.Bytes)
		}
	}
	return in, out
}
