package fake

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/servers"
)

// Settings is a SettingsSource that always gives the same settings.
type Settings struct{ S *model.Settings }

func (s Settings) Current() *model.Settings { return s.S }

// Sink keeps in memory what a FlowSink, a HealthSink and a CounterSink are given. Limit is the number of
// flows that it holds before it says that the spool is full. 0: no limit.
type Sink struct {
	Limit int

	mu       sync.Mutex
	flows    []model.Flow
	health   []model.Health
	counters []model.InterfaceCounters
}

func (s *Sink) Put(_ context.Context, flows []model.Flow) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Limit > 0 && len(s.flows)+len(flows) > s.Limit {
		return model.ErrSpoolFull
	}
	s.flows = append(s.flows, flows...)
	return nil
}

func (s *Sink) PutHealth(_ context.Context, h model.Health) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.health = append(s.health, h)
	return nil
}

func (s *Sink) PutCounters(_ context.Context, c []model.InterfaceCounters) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.counters = append(s.counters, c...)
	return nil
}

// Flows, Health and Counters give copies of what came.
func (s *Sink) Flows() []model.Flow {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]model.Flow(nil), s.flows...)
}
func (s *Sink) Health() []model.Health {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]model.Health(nil), s.health...)
}
func (s *Sink) Counters() []model.InterfaceCounters {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]model.InterfaceCounters(nil), s.counters...)
}

// Directory answers from its maps.
type Directory struct {
	Hosts map[netip.Addr]string
	Given map[netip.Addr]bool // of Hosts: the names that somebody gave
	AS    map[uint32]string
	Rows  []model.SourceRange

	Table   servers.Table // the enterprise servers. The zero value: none
	Changes uint64        // the number that Servers gives beside them
	Named   []servers.Server
}

func (d Directory) HostNames(context.Context, []netip.Addr) (map[netip.Addr]string, error) {
	return d.Hosts, nil
}

func (d Directory) NameGiven(_ context.Context, a netip.Addr) (bool, error) { return d.Given[a], nil }

func (d Directory) FindHosts(_ context.Context, begin string) ([]netip.Addr, error) {
	var out []netip.Addr
	for a, name := range d.Hosts {
		if strings.HasPrefix(name, begin) {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, netip.Addr.Compare)
	return out, nil
}

func (d Directory) ASNames(context.Context, []uint32) (map[uint32]string, error) { return d.AS, nil }

func (d Directory) Covering(_ context.Context, a netip.Addr) ([]model.SourceRange, error) {
	return slices.DeleteFunc(slices.Clone(d.Rows), func(r model.SourceRange) bool { return !r.Prefix.Contains(a) }), nil
}

func (d Directory) Servers(context.Context) (*servers.Table, uint64, error) {
	return &d.Table, d.Changes, nil
}

func (d Directory) ServerNames(context.Context) ([]servers.Server, error) { return d.Named, nil }

// Importer gives a fixed Import.
type Importer struct {
	Import *model.Import
	Err    error
}

func (i Importer) ReadSource(context.Context) (*model.Import, error) { return i.Import, i.Err }

// Collector remembers what it was asked. Err is its answer to everything but Status.
type Collector struct {
	S   control.Status
	Err error

	mu    sync.Mutex
	calls []string
}

func (c *Collector) call(name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, name)
	return c.Err
}

// Calls gives the names of the calls in order.
func (c *Collector) Calls() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.calls...)
}

func (c *Collector) Status(context.Context) (*control.Status, error) { s := c.S; return &s, nil }
func (c *Collector) Hold(_ context.Context, limit time.Duration) (*control.Hold, error) {
	return &control.Hold{ID: "h1", Ends: time.Now().Add(limit)}, c.call("hold")
}
func (c *Collector) Held(_ context.Context, id string) (*control.Hold, error) {
	return &control.Hold{ID: id, Ends: time.Now().Add(time.Minute)}, c.call("held")
}
func (c *Collector) Release(context.Context, string) error      { return c.call("release") }
func (c *Collector) Drain(context.Context, time.Duration) error { return c.call("drain") }
func (c *Collector) Replay(context.Context, time.Time) error    { return c.call("replay") }
func (c *Collector) Capture(context.Context, control.CaptureRequest) error {
	return c.call("capture")
}
