// Package discover keeps what flo knows of the interfaces of its routers, by asking them over SNMP. It is a part of
// flo-worker, and asks only routers whose interfaces come from SNMP and that have a credential (P-06).
//
// Each router is asked once a day, spread over 30 minutes, and again when it restarted, when its flows name an interface that
// flo does not know, and when a person says so. Every question is a job of the kind discover, so the page of the jobs shows it.
// The counters of interfaces with a circuit are read every few minutes, without a job.
//
//	d := discover.New(discover.Options{...})
//	maps.Copy(kinds, d.Jobs()) // for the package jobs
//	go d.Run(ctx)              // the schedule and the counters
//
// flo-api asks for a job with Enqueue.
package discover

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/secret"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// Kind is the kind of the job. Its input is apitypes.Discover, and its result a Result.
const Kind = "discover"

// Options is what the service needs.
type Options struct {
	DB       *pgxpool.Pool
	Settings *settings.Store
	Opener   *secret.Opener // nil: flo-worker has no key, and every router says so
	Events   Events         // nil: flows start no question
	Counters model.CounterSink
	Config   func() *config.Config
	Log      *slog.Logger
	Port     func(netip.Addr) uint16 // nil: 161. A test has its routers on other ones
}

// Service is safe for several goroutines.
type Service struct {
	o Options

	mu   sync.Mutex
	news map[int64]time.Time // when the counters of a router showed that its interfaces may have other numbers

	// Only the reader of the counters uses these.
	readings map[port]reading
	strange  map[port]string // the name that a router gave an index, where flo has another one
	trouble  map[int64]string
}

// New makes the service. It asks nobody before Run.
func New(o Options) *Service {
	if o.Port == nil {
		o.Port = func(netip.Addr) uint16 { return 161 }
	}
	return &Service{o: o, news: map[int64]time.Time{}, readings: map[port]reading{}, strange: map[port]string{}, trouble: map[int64]string{}}
}

// Jobs gives the work that the package jobs runs.
func (s *Service) Jobs() map[string]model.JobFunc { return map[string]model.JobFunc{Kind: s.discover} }

// Run starts what is due, and reads the counters, until ctx ends.
func (s *Service) Run(ctx context.Context) {
	var all sync.WaitGroup
	all.Go(func() {
		s.every(ctx, "flo may miss a router that it should ask for its interfaces", func() time.Duration { return time.Minute }, s.tick)
	})
	all.Go(func() {
		s.every(ctx, "flo cannot store the counters of interfaces", s.step, s.poll)
	})
	all.Wait()
}

func (s *Service) step() time.Duration { return s.o.Config().Duration("snmp.counters_every") }

// every does the work at each full step of the clock. The work ends before the next one, and a trouble is said once.
func (s *Service) every(ctx context.Context, trouble string, step func() time.Duration, work func(context.Context, time.Time) error) {
	last := ""
	for {
		long := step()
		at := time.Now().Truncate(long).Add(long)
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(at)):
		}
		one, stop := context.WithTimeout(ctx, long)
		err := work(one, at)
		stop()
		switch {
		case ctx.Err() != nil:
			return
		case err != nil && err.Error() != last:
			last = err.Error()
			s.o.Log.Warn(trouble, "error", err)
		case err == nil && last != "":
			last = ""
			s.o.Log.Info("That works again", "it was", trouble)
		}
	}
}

// Enqueue adds a job that asks some routers, and gives its ID. The same routers twice are one job while it waits or runs.
func Enqueue(ctx context.Context, tx *settings.Tx, routers []int64) (int64, error) {
	routers = slices.Compact(slices.Sorted(slices.Values(routers)))
	return tx.Enqueue(ctx, Kind, apitypes.Discover{Routers: routers}, fmt.Sprintf("%x", sha256.Sum256(fmt.Append(nil, routers))))
}

// learned notes that a router may have other interface numbers since a moment.
func (s *Service) learned(router int64, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if at.After(s.news[router]) {
		s.news[router] = at
	}
}
