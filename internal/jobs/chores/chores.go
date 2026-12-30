// Package chores has the small steady work of flo-worker: it names hosts by reverse DNS, looks for earlier contact with a range that is
// watched now, and gives every interface that flows name a row, so that a person can give it a role.
package chores

import (
	"context"
	"net/netip"
	"sync/atomic"
	"time"

	"github.com/ClickHouse/ch-go/chpool"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/imports"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// Options say what the chores work with.
type Options struct {
	DB      *pgxpool.Pool
	Flows   func(context.Context) (*chpool.Pool, error)
	Store   *settings.Store
	Imports *imports.Imports
	Clock   model.Clock
	Zone    func() *time.Location // of the times in a result. nil: UTC
	ByName  func() bool           // worker.reverse_dns
	Servers func() []string       // worker.dns_servers. Empty: the first one of this server
	Kept    func() time.Duration  // worker.names_kept: then flo asks again
	lookup  func(context.Context, netip.Addr) ([]string, error)
}

// Chores is one set of them.
type Chores struct {
	o Options
	// told has what was taken in already. flo may write a name in another way than the router, and would else take it for news each minute.
	told map[string]taken
	// failed has the hosts whose name server failed, and when. Only the job of the names uses it, and one of those runs at a time.
	failed map[netip.Addr]time.Time
	turn   atomic.Uint32 // of the name servers: with one question for each host, one that is gone must not get all of them
}

// taken is what a router said of an index, and the interface that got it. When the index leaves that interface, the same words are news.
type taken struct {
	said string
	to   uint32
}

// New makes the chores.
func New(o Options) *Chores {
	c := &Chores{o: o, told: map[string]taken{}, failed: map[netip.Addr]time.Time{}}
	if c.o.Zone == nil {
		c.o.Zone = func() *time.Location { return time.UTC }
	}
	if c.o.lookup == nil {
		c.o.lookup = c.ask
	}
	return c
}

// Kinds gives the jobs.
func (c *Chores) Kinds() map[string]model.JobFunc {
	return map[string]model.JobFunc{namesJob: c.names, settings.SearchBackward: c.backward}
}

// Repeats says when a job comes back by itself.
func (c *Chores) Repeats() []jobs.Repeat {
	return []jobs.Repeat{{Kind: namesJob, Every: func() time.Duration {
		if !c.o.ByName() {
			return 0
		}
		return namesEvery
	}}}
}

// Ticks gives the work that leaves no row.
func (c *Chores) Ticks() []jobs.Tick {
	return []jobs.Tick{{Name: "interfaces that flows name", Every: time.Minute, Do: c.Interfaces}}
}
