package spool

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Database is one flow database that the spool feeds. Package chstore. Only one goroutine calls it at a time, but for
// Prepare.
type Database interface {
	Name() string
	// Highest gives the highest batch number of a collector in any table, if it is from or higher, else 0.
	Highest(ctx context.Context, collector uint16, from uint64) (uint64, error)
	// Begin connects, and returns when no insert of this collector runs any more. Only then can Has and send ask what is
	// there: an insert whose answer was lost may still be at work.
	Begin(ctx context.Context, collector uint16) error
	// Has says whether the database has flows of this batch or of a later one.
	Has(ctx context.Context, collector uint16, batch uint64) (bool, error)
	// Whose says which flows it has under the number of a batch: mine, that arrived in this time (ms), or others, from another
	// spool folder. When it may have removed them by their age, they count as mine.
	Whose(ctx context.Context, collector uint16, batch uint64, from, to int64) (mine, others bool, err error)
	// Prepare does the work that needs no database, and gives the function that stores the batch. With ask, that
	// function asks each table first, and sends only what is missing.
	Prepare(*Batch) (send func(ctx context.Context, ask bool) error)
	// Tidy removes data that is older than the options say, and gives the state of the disk, also beside an error.
	Tidy(ctx context.Context) (Disk, error)
}

// Disk is the disk of a flow database, and what Tidy removed from it before its time.
type Disk struct {
	Used, All uint64
	Notes     []string // in words: each day of flow records that went early, or why data stays that should go
}

const (
	firstWait   = time.Second
	longestWait = 5 * time.Second
	sendLimit   = 2 * time.Minute // for one try
	tidyEvery   = time.Minute
	tidyLimit   = 20 * time.Second // of sendLimit: a clean-up that hangs leaves time for the flows
)

// feed is the delivery to one database.
type feed struct {
	db Database

	// With the lock of the spool:
	stored uint64 // the cursor: the database has every batch up to this one
	had    uint64 // the highest batch that it was ever given whole: a replay goes over those up to it again
	sent   uint64 // the highest batch that the database may have, whole or in part: up to it, each table is asked first
	sure   bool   // no try has failed since the last batch that was stored
	busy   bool   // a batch is on its way, or the database is being asked
	turn   int    // goes up when a replay moves the cursor
	fault  string // of the last try
	untidy string // why the last clean-up is not complete

	// Of the goroutine of the feed alone:
	loads  map[uint64]*load
	losses []loss
	tidy   time.Time
	work   sync.WaitGroup
}

// load is a batch that is read and prepared while the one before it is on its way.
type load struct {
	done    chan struct{}
	send    func(context.Context, bool) error
	err     error
	damage  error
	losses  []loss // of this batch, and of those before it
	flows   int
	arrival float64 // sum of the times when the flows arrived, in ms
}

// digits differ between two tries that fail for the same reason, such as the local port of the connection.
var digits = regexp.MustCompile(`\d+`)

// feed stores one batch after the other. A batch that fails is tried again until it is stored: nothing overtakes it.
func (s *Spool) feed(ctx context.Context, f *feed) {
	wait, said := firstWait, ""
	for s.wait(ctx, f) {
		d, err := s.deliver(ctx, f)
		s.end(f, d, err)
		if err == nil {
			wait, said = firstWait, ""
			continue
		}
		if ctx.Err() != nil {
			return
		}
		if text := digits.ReplaceAllString(err.Error(), ""); text != said { // once, and not every few seconds of an outage
			said = text
			s.o.Log.Warn("flows wait in the spool", "database", f.db.Name(), "error", err)
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return
		}
		wait = min(2*wait, longestWait)
	}
}

// wait returns when there is a batch to store and no hold stops the delivery. It is false when flod ends.
func (s *Spool) wait(ctx context.Context, f *feed) bool {
	return ctx.Err() == nil && nil == s.until(ctx, func() bool {
		if _, waits := s.after(f.stored); !waits || !s.hold.allows(f) {
			return false
		}
		f.busy = true
		return true
	})
}

// after gives the first batch above a number.
func (s *Spool) after(number uint64) (entry, bool) {
	i := sort.Search(len(s.sealed), func(i int) bool { return s.sealed[i].number > number })
	if i == len(s.sealed) {
		return entry{}, false
	}
	return s.sealed[i], true
}

// delivery is what end needs to know of a batch.
type delivery struct {
	entry
	*load
	turn int
	took time.Duration
}

func (s *Spool) deliver(ctx context.Context, f *feed) (d delivery, err error) {
	ctx, cancel := context.WithTimeout(ctx, sendLimit)
	defer cancel()
	s.mu.Lock()
	sure := f.sure
	s.mu.Unlock()
	if !sure {
		if err := s.lookBack(ctx, f); err != nil {
			return d, err
		}
		if err := s.comeBack(ctx, f); err != nil {
			return d, err
		}
	}
	if time.Since(f.tidy) >= tidyEvery {
		f.tidy = time.Now()
		s.tidy(ctx, f)
	}
	s.mu.Lock()
	var waits bool
	d.entry, waits = s.after(f.stored)
	following, more := s.after(d.number)
	d.turn = f.turn
	ask := d.number <= f.sent
	s.mu.Unlock()
	if !waits {
		return d, nil // a clean-up took it: every database has it
	}
	now := s.prepare(f, d.entry, func() ([]loss, error) { return f.losses, nil })
	d.load = now
	keep := map[uint64]*load{d.number: now}
	if more {
		keep[following.number] = s.prepare(f, following, func() ([]loss, error) { <-now.done; return now.losses, now.err })
	}
	f.loads = keep
	select {
	case <-d.done:
	case <-ctx.Done():
		return d, ctx.Err()
	}
	if d.load.err != nil {
		f.loads = nil // read them again at the next try
		return d, d.load.err
	}
	s.mu.Lock()
	f.sent = max(f.sent, d.number)
	s.mu.Unlock()
	start := time.Now()
	err = d.send(ctx, ask)
	d.took = time.Since(start)
	return d, err
}

// lookBack asks after a start or an error. When the database lost batches that it had, such as after the loss of its
// disk, the cursor goes back to the last one that it still has, as far as the spool holds them.
func (s *Spool) lookBack(ctx context.Context, f *feed) error {
	s.mu.Lock()
	first, waits := s.after(f.stored)
	s.mu.Unlock()
	// A batch keeps the number of the collector that wrote it: node.collector may have changed since. An insert that
	// still runs is one of the first batch that waits.
	if old := first.collector(s.o.Directory, s.o.Collector); waits && old != s.o.Collector {
		if err := f.db.Begin(ctx, old); err != nil {
			return err
		}
	}
	if err := f.db.Begin(ctx, s.o.Collector); err != nil {
		return err
	}
	s.mu.Lock()
	var stored []entry // batches with flows: the others leave no number in the database
	for _, e := range s.sealed {
		if e.records > 0 && e.number <= f.stored {
			stored = append(stored, e)
		}
	}
	s.mu.Unlock()
	if len(stored) == 0 {
		return nil
	}
	has := func(e entry) (bool, error) {
		return f.db.Has(ctx, e.collector(s.o.Directory, s.o.Collector), e.number)
	}
	if has, err := has(stored[len(stored)-1]); has || err != nil {
		return err
	}
	var failed error
	missing := sort.Search(len(stored), func(i int) bool {
		has, err := has(stored[i])
		failed = errors.Join(failed, err)
		return !has
	})
	if failed != nil {
		return failed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f.stored = stored[missing].number - 1
	f.had = f.stored
	s.note(fmt.Sprintf("The flow database %s lost %d batches that it had. The spool sends them again, and the corrections of these flows begin again too: look at flo jobs.", f.db.Name(), len(stored)-missing))
	s.keepAgain(stored[missing].first)
	return nil
}

// prepare reads a batch and makes its rows, once. before waits for the batch before it, and gives what was lost until then.
func (s *Spool) prepare(f *feed, e entry, before func() ([]loss, error)) *load {
	if l := f.loads[e.number]; l != nil {
		return l
	}
	l := &load{done: make(chan struct{})}
	f.work.Go(func() {
		defer close(l.done)
		b, err := e.read(s.o.Directory, s.flush)
		d := damaged{}
		if errors.As(err, &d) {
			l.damage, err = d, nil // what can be read is stored
		}
		if err == nil {
			l.losses, err = before()
		}
		if err != nil {
			l.err = err
			return
		}
		if l.damage != nil {
			l.losses = addLoss(l.losses, s.lossOf(d, b.Flows))
		}
		for _, x := range l.losses {
			x.lower(b.Health)
		}
		b.Number = e.number
		l.flows = len(b.Flows)
		for i := range b.Flows {
			l.arrival += float64(b.Flows[i].Received)
		}
		l.send = f.db.Prepare(b)
	})
	return l
}

// end writes down how a try ended.
func (s *Spool) end(f *feed, d delivery, err error) {
	s.mu.Lock()
	f.busy = false
	f.fault = ""
	f.sure = err == nil
	if err != nil {
		f.fault = err.Error()
	} else if f.turn == d.turn { // else a replay moved the cursor while the batch was on its way
		f.stored = max(f.stored, d.number)
	}
	if err == nil && d.load != nil {
		if d.number > f.had { // else a replay: its flows were searchable before
			s.measure.add(d.load, d.took, s.o.Clock.Now())
			f.had = d.number
		}
		if d.damage != nil {
			s.blame("flows are lost", d.damage)
		}
	}
	cursor := f.stored
	s.tell()
	if err != nil || d.load == nil {
		s.mu.Unlock()
		return
	}
	s.clean() // first: on a full disk this makes the place for the cursor
	s.mu.Unlock()
	if f.losses = d.losses; d.damage != nil {
		s.keepLosses(f)
	}
	err = model.WriteFile(cursorPath(s.o.Directory, f.db.Name()), []byte(strconv.FormatUint(cursor, 10)+"\n"), 0o600)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		// Without it flod asks the database at its next start, and sends nothing twice.
		s.blame("the spool cannot write down what is stored", err)
	}
}

func (s *Spool) tidy(ctx context.Context, f *feed) {
	ctx, cancel := context.WithTimeout(ctx, tidyLimit)
	defer cancel()
	disk, err := f.db.Tidy(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	before := f.untidy
	f.untidy = ""
	if err != nil {
		f.untidy = fmt.Sprintf("the clean-up of the flow database %s is not complete: %v", f.db.Name(), err)
		if f.untidy != before {
			s.o.Log.Warn(f.untidy)
		}
	}
	if disk.All > 0 {
		s.measure.disk = disk
	}
	for _, text := range disk.Notes {
		s.note(text)
	}
}

func cursorPath(dir, database string) string { return filepath.Join(dir, "cursor-"+database) }

func readCursor(dir, database string) (uint64, error) {
	b, err := os.ReadFile(cursorPath(dir, database))
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return 0, nil // a power loss emptied it: the database says what it has
	}
	return n, nil
}
