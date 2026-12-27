package alerts

import (
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/chstore"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/secret"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// The network of these tests: three field sites, a gateway with a hub, and a router outside the firewall.
const (
	r01, r02, hub, edge = 301, 302, 401, 900
	circuit01           = 801
	threatRange         = 2001
)

// noon is a Saturday. The clock starts so that model.Settled gives noon.
var noon = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

const late = 2*time.Minute + 20*time.Second

type bench struct {
	*Engine
	t        *testing.T
	pg       *pgxpool.Pool
	store    *settings.Store
	clock    *model.TestClock
	settings *model.Settings
	flows    *chstore.Store
	pool     *chpool.Pool // reads them
	batch    uint64
}

func network() *model.Settings {
	s := fake.Network()
	keep := []uint32{101, 102, 103, 201}
	kept := func(site uint32) bool { return slices.Contains(keep, site) }
	s.Sites = slices.DeleteFunc(s.Sites, func(x model.Site) bool { return !kept(x.ID) })
	s.Ranges = slices.DeleteFunc(s.Ranges, func(x model.Range) bool { return !kept(x.Site) })
	s.Routers = slices.DeleteFunc(s.Routers, func(x model.Router) bool { return !kept(x.Site) })
	has := func(router uint32) bool {
		return slices.ContainsFunc(s.Routers, func(x model.Router) bool { return x.ID == router })
	}
	s.Interfaces = slices.DeleteFunc(s.Interfaces, func(x model.Interface) bool { return !has(x.Router) })
	s.Circuits = slices.DeleteFunc(s.Circuits, func(x model.Circuit) bool {
		return !slices.ContainsFunc(s.Interfaces, func(i model.Interface) bool { return i.ID == x.Interface })
	})
	old := noon.AddDate(-1, 0, 0)
	for i := range s.Ranges {
		s.Ranges[i].Since = old
	}
	for i := range s.Interfaces {
		s.Interfaces[i].Indexes[0].From = old
	}
	s.Ranges = append(s.Ranges, model.Range{Number: threatRange, Prefix: netip.MustParsePrefix("203.0.113.200/32"), Parent: model.RangeInternet, Since: old, Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassThreat | model.ClassInternet})
	s.Routers = append(s.Routers, model.Router{ID: edge, Name: "dc1-inet-r01", Site: 201})
	for i := range uint32(2) {
		s.Interfaces = append(s.Interfaces, model.Interface{ID: 9001 + i, Router: edge, Name: "Te0/0/" + string('0'+rune(i)), Role: model.RoleOutside, Indexes: []model.IndexPeriod{{Index: i + 1, From: old}}})
	}
	s.Interfaces = append(s.Interfaces, model.Interface{ID: 9003, Router: hub, Name: "Te0/0/3", Role: model.RoleFirewall, Indexes: []model.IndexPeriod{{Index: 3, From: old}}})
	return s
}

// places is how many of these tests run at once: each holds connections to the PostgreSQL server that all of the host shares.
var places = make(chan struct{}, 8)

func newBench(t *testing.T) *bench {
	t.Helper()
	t.Parallel()
	places <- struct{}{}
	t.Cleanup(func() { <-places })
	b := &bench{t: t, pg: testdb.Postgres(t), clock: new(model.TestClock), settings: network(), pool: testdb.ClickHouse(t)}
	b.clock.Set(noon.Add(late))
	b.flows = chstore.New(chstore.Options{Name: "main", Clock: b.clock, Keep: func() chstore.Keep {
		return chstore.Keep{Flows: 60, Minutes: 60, Hours: 400, RangeHours: 90, Health: 400, DiskPercent: 95}
	},
		Options: chdb.Options{Address: os.Getenv("FLO_TEST_CLICKHOUSE"), Database: databaseOf(t, b.pool), User: "default"}})
	t.Cleanup(b.flows.Close)
	private, public, err := secret.NewKey()
	must(t, err)
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "key"), private, 0o600))
	must(t, os.WriteFile(filepath.Join(dir, "pub"), public, 0o600))
	sealer, err := secret.NewSealer(filepath.Join(dir, "pub"))
	must(t, err)
	opener, err := secret.NewOpener(filepath.Join(dir, "key"))
	must(t, err)
	b.store = settings.New(b.pg, settings.Options{Directory: t.TempDir(), Sealer: sealer})
	b.Engine = New(Options{DB: b.pg, Settings: fake.Settings{S: b.settings}, Channels: b.store.Channels, Opener: opener, Clock: b.clock,
		Query: b.questions(b.pool, fake.Directory{Hosts: map[netip.Addr]string{addr("198.18.0.10"): "s01-ws-010.example.com"}})})
	return b
}

func (b *bench) questions(flows *chpool.Pool, names model.Directory) *query.Querier {
	return query.New(query.Options{Pool: flows, Settings: fake.Settings{S: b.settings}, Clock: b.clock, Directory: names, Limits: func() query.Limits {
		return query.Limits{Timeout: 20 * time.Second, Memory: 4 << 30, ReadRecords: 1e9, AtOnce: 8, PerAccount: 6, Cores: 4}
	}})
}

func databaseOf(t *testing.T, p *chpool.Pool) string {
	t.Helper()
	return textOf(t, p, "SELECT currentDatabase() AS n")
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func addr(s string) netip.Addr { return netip.MustParseAddr(s) }

// facts says what the collector would write of an address.
func (b *bench) facts(a netip.Addr) model.Facts {
	for _, r := range b.settings.Ranges {
		if r.Prefix.Contains(a) {
			f := model.Facts{Range: r.Number, Site: r.Site, Scope: r.Scope, Class: r.Class}
			if r.Scope == model.ScopeInternet {
				f.AS = 64500
			}
			return f
		}
	}
	return model.Facts{Range: model.RangeInternet, Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet, AS: 64500}
}

func hop(router uint32, in, out uint32, role model.Role, mark model.Mark) model.Flow {
	return model.Flow{Record: model.Record{Router: router, InIf: in, OutIf: out}, InRole: role, Mark: mark}
}

// path gives what each router between two ends sends.
func (b *bench) path(src, dst netip.Addr) (hops []model.Flow) {
	from, to := b.facts(src).Site, b.facts(dst).Site
	router := map[uint32]uint32{101: r01, 102: r02, 103: 303}
	switch {
	case router[from] != 0:
		hops = append(hops, hop(router[from], 2, 1, model.RoleHosts, model.Counted))
	default:
		hops = append(hops, hop(hub, 2, 1, model.RoleHosts, model.Counted))
	}
	switch {
	case router[to] != 0:
		hops = append(hops, hop(router[to], 1, 2, model.RoleWAN, model.Kept))
	case to == 201:
		hops = append(hops, hop(hub, 1, 2, model.RoleWAN, model.Kept))
	default:
		hops = append(hops, hop(edge, 2, 1, model.RoleOutside, model.Outside))
	}
	return hops
}

// talk is steady traffic: one record a minute from every router on the way.
func (b *bench) talk(src, dst string, bps float64, from, to time.Time, change ...func(*model.Flow)) (out []model.Flow) {
	a, z := addr(src), addr(dst)
	for at := from; at.Before(to); at = at.Add(time.Minute) {
		for _, f := range b.path(a, z) {
			f.Start, f.End = at.UnixMilli(), at.Add(time.Minute).UnixMilli()
			f.Exported, f.Received = f.End, f.End
			f.Src, f.Dst, f.SrcPort, f.DstPort, f.Protocol = a, z, 50000, 443, 6
			f.Bytes, f.Packets = uint64(bps*60/8), 1000
			f.SrcFacts, f.DstFacts = b.facts(a), b.facts(z)
			f.Category, f.Rule, f.Initiator, f.Settings = 104, 500, model.BySource, 57
			for _, c := range change {
				c(&f)
			}
			out = append(out, f)
		}
	}
	return out
}

func (b *bench) put(h []model.Health, flows ...[]model.Flow) {
	b.t.Helper()
	b.batch++
	all := &spool.Batch{Number: b.batch, Collector: 1, Flows: slices.Concat(flows...), Health: h}
	must(b.t, b.flows.Prepare(all)(b.t.Context(), true))
}

// healthy says that every router reported in each minute. change makes one of them silent, or lets it lose records.
func (b *bench) healthy(from, to time.Time, change ...func(*model.RouterMinute)) (out []model.Health) {
	for at := from; at.Before(to); at = at.Add(time.Minute) {
		h := model.Health{Collector: model.CollectorMinute{Time: at.Unix(), Name: "flo"}}
		on := map[uint32]bool{}
		for _, r := range b.settings.Routers {
			m := model.RouterMinute{Time: at.Unix(), Router: r.ID, Site: r.Site, Reporting: true, Records: 100, Sampling: 1}
			for _, c := range change {
				c(&m)
			}
			on[r.Site] = on[r.Site] || m.Reporting && r.ID != edge
			h.Routers = append(h.Routers, m)
		}
		for _, s := range b.settings.Sites {
			for _, d := range []model.Direction{model.In, model.Out} {
				// What comes in to a field site is counted at the hub: number 6 of contract/flows.md.
				c := model.CoverageMinute{Time: at.Unix(), Site: s.ID, Direction: d, Expected: 1}
				if d == model.Out && on[s.ID] || d == model.In && on[201] {
					c.Reporting, c.Share = 1, 1
				}
				h.Coverage = append(h.Coverage, c)
			}
		}
		out = append(out, h)
	}
	return out
}

// rule adds a rule as an operator would, without the checks of the store: the network of this test is not in PostgreSQL.
func (b *bench) rule(kind string, c apitypes.RuleContent) (id int64) {
	b.t.Helper()
	must(b.t, b.pg.QueryRow(b.t.Context(), "INSERT INTO alert_rule (name, kind, restricted, severity, content) VALUES ($1, $2, $3, 'critical', $4) RETURNING id",
		"Example "+kind, kind, kind == "contact", c).Scan(&id))
	return id
}

// threat puts the threat range of the network on the list.
func (b *bench) threat() (id int64) {
	b.t.Helper()
	must(b.t, b.pg.QueryRow(b.t.Context(), "INSERT INTO watch_range (prefix, class, owner, reason, source) VALUES ('203.0.113.200/32', 'threat', 'example', 'ticket-1234', 'flo') RETURNING id").Scan(&id))
	return id
}

var (
	operator = model.Viewer{Key: "account:100", Account: 100, Name: "Example Operator", Role: model.Operator}
	reader   = model.Viewer{Key: "account:101", Account: 101, Name: "Example Reader", Role: model.ReadOnly}
)

func (b *bench) list(v model.Viewer, state apitypes.ListAlertsParamsState) []apitypes.Alert {
	b.t.Helper()
	l, err := List(b.t.Context(), b.pg, v, apitypes.ListAlertsParams{State: state})
	must(b.t, err)
	return l.Items
}

// check judges once at a moment of the flows.
func (b *bench) check(at time.Time) *Result {
	b.t.Helper()
	b.clock.Set(at.Add(late))
	r, err := b.Check(b.t.Context())
	must(b.t, err)
	return r
}

// watch judges each minute, and gives when alerts opened and closed.
func (b *bench) watch(from, to time.Time, step time.Duration) (opened, closed []time.Time) {
	b.t.Helper()
	for at := from; !at.After(to); at = at.Add(step) {
		r := b.check(at)
		for range r.Opened {
			opened = append(opened, at)
		}
		for range r.Closed {
			closed = append(closed, at)
		}
	}
	return opened, closed
}

// problem is what the page of the rules says of a rule.
func (b *bench) problem(id int64) string {
	b.t.Helper()
	r := &apitypes.AlertRule{Id: id, Enabled: true}
	must(b.t, dress(b.t.Context(), b.pg, b.clock.Now(), r))
	return r.Problem
}
