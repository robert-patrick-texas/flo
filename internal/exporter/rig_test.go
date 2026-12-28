package exporter

import (
	"log/slog"
	"net/netip"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/capture"
	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
)

// The network of the tests: S01 to S03 with a router each, DC1 with one, and S99, which sends and has none.
const (
	s01, s02, s03, dc1, s99 = 101, 102, 103, 201, 199
	r01, r02, r03, hub      = 301, 302, 303, 401
	start                   = int64(1_798_000_020_000) // in ms: the begin of a minute
)

var addresses = map[uint32]netip.Addr{r01: netip.MustParseAddr("192.0.2.1"), r02: netip.MustParseAddr("192.0.2.2"), r03: netip.MustParseAddr("192.0.2.3"), hub: netip.MustParseAddr("2001:db8::1")}

func network() *model.Settings {
	s := &model.Settings{Format: model.SettingsFormat, Version: 1}
	for _, x := range []struct {
		site, router uint32
		kind         model.SiteKind
	}{{s01, r01, model.FieldSite}, {s02, r02, model.FieldSite}, {s03, r03, model.FieldSite}, {s99, 0, model.FieldSite}, {dc1, hub, model.Gateway}} {
		s.Sites = append(s.Sites, model.Site{ID: x.site, Kind: x.kind})
		if x.router == 0 {
			continue
		}
		s.Routers = append(s.Routers, model.Router{ID: x.router, Name: "r", Address: addresses[x.router], Site: x.site})
		for i, role := range []model.Role{model.RoleHosts, model.RoleWAN, model.RoleNotSet} {
			s.Interfaces = append(s.Interfaces, model.Interface{ID: x.router*10 + uint32(i), Router: x.router, Role: role, Indexes: []model.IndexPeriod{{Index: uint32(i + 1)}}})
		}
	}
	return s
}

// enricher takes the role from the interface, and the site from the third number of the source address.
type enricher struct{}

func (enricher) Use(*model.Settings) error { return nil }
func (enricher) Enrich(r *model.Record, f *model.Flow) {
	role, known := map[uint32]model.Role{0: model.RoleUnused, 1: model.RoleHosts, 2: model.RoleWAN}[r.InIf]
	if !known {
		role = model.RoleNotSet
	}
	*f = model.Flow{Record: *r, InRole: role, Mark: model.Kept, SrcFacts: model.Facts{Site: uint32(r.Src.As16()[14])}}
	if r.Leaving {
		f.Mark = model.Extra
	}
}

type rig struct {
	*testing.T
	clock *model.TestClock
	sink  *fake.Sink
	group *Group
	dir   string
	seq   map[uint32]uint32
	calls uint16 // of flows: no two of them give the same record
	up    int64  // ms for which the routers run already at the start
}

func newRig(t *testing.T) *rig {
	r := &rig{T: t, clock: new(model.TestClock), sink: new(fake.Sink), dir: t.TempDir(), seq: map[uint32]uint32{}, up: 100_000}
	r.clock.Set(time.UnixMilli(start))
	r.open()
	return r
}

func (r *rig) open() {
	r.group = New(Config{Directory: r.dir, Clock: r.clock, Log: slog.New(slog.DiscardHandler), Enricher: enricher{}, Flows: r.sink, Health: r.sink,
		Limits: Limits{TemplateWait: 90 * time.Second, Senders: 10}})
	r.group.Use(network())
	r.Cleanup(func() { _ = r.group.Close() })
}

// at moves the clock to so many seconds after the start, and does the work of the minutes that are over: flod looks every second.
func (r *rig) at(seconds float64) {
	r.group.Settle()
	to := time.UnixMilli(start + int64(seconds*1000))
	for next := r.clock.Now().Add(time.Minute); next.Before(to); next = next.Add(time.Minute) {
		r.clock.Set(next)
		r.group.Tick()
	}
	r.step(to)
}

// step sets the clock at once.
func (r *rig) step(to time.Time) {
	r.group.Settle()
	r.clock.Set(to)
	r.group.Tick()
}

// packet sends one packet from a router now.
func (r *rig) packet(router uint32, b []byte) { r.from(addresses[router], b) }

func (r *rig) from(a netip.Addr, b []byte) {
	r.group.Receive(capture.Datagram{At: r.clock.Now(), From: netip.AddrPortFrom(a, 5000), Data: b})
}

// head is that of the next packet of a router, with its clock right.
func (r *rig) head(router uint32) wire.Head {
	now := r.clock.Now().UnixMilli()
	return wire.Head{Uptime: uint32(now - start + r.up), Time: uint32(now / 1000), Sequence: r.seq[router]}
}

// flows makes n records from a site that came in by an interface, over the last 10 seconds.
func (r *rig) flows(n int, site uint32, in uint32, change ...func(*wire.Flow)) (body []byte) {
	now := r.clock.Now().UnixMilli() / 1000 * 1000
	f := wire.Flow{Src: netip.AddrFrom4([4]byte{10, 0, byte(site), 1}), Dst: netip.MustParseAddr("203.0.113.1"), NextHop: netip.MustParseAddr("192.0.2.99"), Protocol: 17,
		In: in, Out: 2, Bytes: 1000, Packets: 2, Start: now - 10_000, End: now - 1000}
	r.calls++
	f.DstPort = r.calls
	for _, c := range change {
		c(&f)
	}
	for i := range n {
		f.SrcPort = uint16(i)
		body = f.Record(body, start-r.up)
	}
	return body
}

var template = wire.Set(0, wire.Template(256, wire.FlowV9...))

// v9 sends the sets in one packet, and counts it.
func (r *rig) v9(router uint32, sets ...[]byte) {
	r.packet(router, wire.V9(r.head(router), sets...))
	r.seq[router]++
}

// normal sends the template and 10 flows.
func (r *rig) normal(router, site uint32) {
	r.v9(router, template, wire.Set(256, r.flows(10, site, 1)))
}

// everybody sends from all four routers.
func (r *rig) everybody() {
	for router, site := range map[uint32]uint32{r01: s01, r02: s02, r03: s03, hub: dc1} {
		r.normal(router, site)
	}
}

// row is what was said last of a router, for a minute after the start.
func (r *rig) row(router uint32, m int64) model.RouterMinute {
	r.Helper()
	var last *model.RouterMinute
	for _, h := range r.sink.Health() {
		for i, x := range h.Routers {
			if x.Router == router && x.Time == start/1000+m*60 {
				last = &h.Routers[i]
			}
		}
	}
	if last == nil {
		r.Fatalf("router %d has no row for minute %d", router, m)
	}
	return *last
}

// share is what was said last of a site. ok is false when it has no row.
func (r *rig) share(site uint32, d model.Direction, m int64) (last model.CoverageMinute, ok bool) {
	for _, h := range r.sink.Health() {
		for _, x := range h.Coverage {
			if x.Site == site && x.Direction == d && x.Time == start/1000+m*60 {
				last, ok = x, true
			}
		}
	}
	return last, ok
}

func (r *rig) wantShare(site uint32, d model.Direction, m int64, expected, reporting uint16, share float32) {
	r.Helper()
	if c, ok := r.share(site, d, m); !ok || c.Expected != expected || c.Reporting != reporting || c.Share != share {
		r.Errorf("site %d %s in minute %d: %+v (there: %v), want %d of %d and %v", site, d, m, c, ok, reporting, expected, share)
	}
}

// events gives the kinds of all events of a router, in order.
func (r *rig) events(router uint32) (out []model.EventKind) {
	for _, h := range r.sink.Health() {
		for _, e := range h.Events {
			if e.Router == router {
				out = append(out, e.Kind)
			}
		}
	}
	return out
}
