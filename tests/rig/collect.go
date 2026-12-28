package rig

import (
	"log/slog"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/capture"
	"github.com/robert-patrick-texas/flo/internal/enrich"
	"github.com/robert-patrick-texas/flo/internal/exporter"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// Collect plays the packets of a run to the collector without its program, with some settings and by a clock of its own, and gives what flod
// would store.
func Collect(t *testing.T, r *flogen.Run, s *model.Settings, clock *model.TestClock) (batches []*spool.Batch, truth *model.Truth) {
	t.Helper()
	quiet, sink := slog.New(slog.DiscardHandler), new(fake.Sink)
	rules, err := enrich.New(s, quiet)
	testdb.Must(t, err)
	clock.Set(r.Scenario.From.Add(-150 * time.Second)) // the routers are registered in the middle of a minute
	group := exporter.New(exporter.Config{Clock: clock, Log: quiet, Enricher: rules, Flows: sink, Health: sink, Limits: exporter.Limits{TemplateWait: 90 * time.Second, Senders: 10}})
	group.Use(s)
	pass := func(to time.Time) {
		for clock.Now().Before(to) {
			group.Settle()
			clock.Add(time.Second)
			group.Tick()
		}
	}
	r.OnPacket = func(p flogen.Packet) error {
		pass(time.Unix(p.Seconds, 0))
		group.Receive(capture.Datagram{At: clock.Now(), From: netip.AddrPortFrom(p.Router.Address, 5000), Data: slices.Clone(p.Data)})
		group.Settle()
		return nil
	}
	truth, err = r.Play(t.Context())
	testdb.Must(t, err)
	pass(clock.Now().Add(15 * time.Minute))
	testdb.Must(t, group.Close()) // it gives away the flows that it still holds
	var lists []uint32
	for _, p := range s.Providers {
		lists = append(lists, p.Number)
	}
	for some := range slices.Chunk(sink.Flows(), 5000) {
		batches = append(batches, &spool.Batch{Number: uint64(len(batches) + 1), Collector: 1, Flows: some, Lists: lists})
	}
	batches[0].Health = sink.Health()
	return batches, truth
}
