// Package query answers every question about flows. It turns one Query into SQL for ClickHouse: it chooses the summary or
// the records, says which end of a flow is near, and tells how complete the answer is. contract/query.md is its brief.
//
// Nothing that a person typed reaches the SQL as text. Values go as parameters (args), and every name in the SQL comes
// from this package.
package query

import (
	"cmp"
	"context"
	"sync/atomic"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Limits hold one question. They come from the options query.*.
type Limits struct {
	Timeout     time.Duration
	Memory      int64 // bytes of the database for one question
	ReadRecords int64
	AtOnce      int
	PerAccount  int
	Cores       int // 0: half of the server
	ExportRows  int64
	ExportSize  int64
	Pairs       bool // Host pairs are kept: retention.pair_days
}

// LimitsFrom reads the limits of a configuration.
func LimitsFrom(c *config.Config) Limits {
	return Limits{Timeout: c.Duration("query.timeout"), Memory: c.Size("query.memory"), ReadRecords: int64(c.Int("query.read_records")),
		AtOnce: c.Int("query.at_once"), PerAccount: c.Int("query.at_once_per_account"), Cores: c.Int("query.cores"),
		ExportRows: int64(c.Int("query.export_rows")), ExportSize: c.Size("query.export_size"), Pairs: c.Int("retention.pair_days") > 0}
}

// Options say what a Querier works with. Limits and Zone are asked for each question, so a reload is in force at once.
type Options struct {
	Pool      *chpool.Pool
	Settings  model.SettingsSource
	Directory model.Directory
	Clock     model.Clock
	Limits    func() Limits
	Zone      func() *time.Location
	Demo      func() bool // nil: the numbers are real
}

// Querier implements model.Querier.
type Querier struct {
	o       Options
	gate    gate
	memory  memory
	busy    atomic.Int64 // statements that the database works on
	index   atomic.Pointer[index]
	servers atomic.Pointer[roster]

	pairsFirst bool // each page reads Host pairs also where the records would do: a test holds the two against each other

	turn  chan struct{} // holds one: who asks what the tables keep
	kept  *kept
	fault error     // why nobody knows it
	read  time.Time // when flo asked
	sight *reading  // the look at the tables that kept belongs to
}

var _ model.Querier = (*Querier)(nil)

// New makes a Querier. It asks the database nothing yet.
func New(o Options) *Querier {
	if o.Clock == nil {
		o.Clock = model.SystemClock{}
	}
	if o.Zone == nil {
		o.Zone = func() *time.Location { return time.UTC }
	}
	if o.Demo == nil {
		o.Demo = func() bool { return false }
	}
	return &Querier{o: o, turn: make(chan struct{}, 1)}
}

// gated runs work that reads the flow database: it waits in line, and ctx ends after a time. 0: the one of query.timeout. Other
// packages come through Read.
func (q *Querier) gated(ctx context.Context, v model.Viewer, timeout time.Duration, work func(context.Context) error) error {
	l := q.o.Limits()
	wait, stop := context.WithTimeout(ctx, l.Timeout)
	defer stop()
	ctx = q.arrived(ctx)
	leave, err := q.gate.enter(wait, v.Key, l.AtOnce, l.PerAccount)
	if err != nil {
		return err
	}
	defer leave()
	run, end := context.WithTimeout(ctx, cmp.Or(timeout, l.Timeout))
	defer end()
	return problemOf(run, work(run))
}

// Within runs all questions of a page that has many of them, and ends them together after query.timeout. Each one still waits in line by itself.
func (q *Querier) Within(ctx context.Context, work func(context.Context) error) error {
	run, end := context.WithTimeout(ctx, q.o.Limits().Timeout)
	defer end()
	return problemOf(run, work(run))
}

// current gives the lookups of the settings in force. They are made once for each version.
func (q *Querier) current() *index {
	s := q.o.Settings.Current()
	if ix := q.index.Load(); ix != nil && ix.s == s {
		return ix
	}
	ix := newIndex(s)
	q.index.Store(ix)
	return ix
}
