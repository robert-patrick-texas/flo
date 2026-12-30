package spool

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"
)

// near is how many batches after the last one of a table flo reads, to see whether the table should have rows of them. A table that gets
// rows at all gets them from nearly every batch.
const near = 5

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
	var stored []entry                                  // batches with flows: the others leave no number in the database
	all := len(s.sealed) > 0 && s.sealed[0].number == 1 // nothing is older than what the spool holds
	for _, e := range s.sealed {
		if e.records > 0 && e.number <= f.stored {
			stored = append(stored, e)
		}
	}
	s.mu.Unlock()
	missing, err := s.missing(ctx, f, stored)
	if err != nil || missing == len(stored) {
		return err
	}
	begin := s.firstAgain(stored[:missing])
	many := fmt.Sprintf("%d batches", len(stored)-missing)
	if missing == len(stored)-1 {
		many = "1 batch"
	}
	text := fmt.Sprintf("The flow database %s lost %s that it had. The spool sends them again, and the corrections of these flows begin again too: look at the page Admin, Jobs.", f.db.Name(), many)
	if missing == 0 && !all {
		has, err := f.db.Has(ctx, stored[0].collector(s.o.Directory, s.o.Collector), begin.number-1)
		if err != nil {
			return err
		}
		if !has {
			text += fmt.Sprintf(" It does not hold older ones: what arrived before %s is missing, unless a backup has it.", begin.first.UTC().Format(time.RFC3339))
			// The measures of the last minutes before it are in the batches that the spool still has.
			f.losses = addLoss(f.losses, loss{Batch: begin.number, To: begin.first.UnixMilli() / minute})
			s.keepLosses(f)
		}
	}
	f.loads = nil // they know nothing of a new loss
	s.mu.Lock()
	defer s.mu.Unlock()
	f.stored, f.had = begin.number-1, begin.number-1
	s.note(text)
	s.keepAgain(begin.first)
	return nil
}

// firstAgain gives the batch that the delivery begins with after a loss. there are the batches with flows that the database still has. A
// batch with measures of the routers alone leaves no number, so nobody can say whether it is there: those right after the last one of
// there go again too. A row that comes twice replaces itself.
func (s *Spool) firstAgain(there []entry) entry {
	number := uint64(0)
	if len(there) > 0 {
		number = there[len(there)-1].number
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	first, _ := s.after(number)
	return first
}

// missing gives the place of the first batch that the database lost, or the length of the list.
func (s *Spool) missing(ctx context.Context, f *feed, stored []entry) (int, error) {
	if len(stored) == 0 {
		return 0, nil
	}
	collector := func(e entry) uint16 { return e.collector(s.o.Directory, s.o.Collector) }
	var failed error
	flows := len(stored)
	if has, err := f.db.Has(ctx, collector(stored[flows-1]), stored[flows-1].number); err != nil {
		return 0, err
	} else if !has {
		flows = sort.Search(flows, func(i int) bool {
			has, err := f.db.Has(ctx, collector(stored[i]), stored[i].number)
			failed = errors.Join(failed, err)
			return !has
		})
	}
	if failed != nil {
		return 0, failed
	}
	// The days of these batches can have gone early, the newest ones too: a person can remove all records but those of today. Batches come in
	// the order of time, and so do the days that go.
	flows += sort.Search(len(stored)-flows, func(i int) bool {
		b, err := stored[flows+i].read(s.o.Directory, s.flush)
		if err != nil && !errors.As(err, new(damaged)) {
			failed = errors.Join(failed, err)
			return true
		}
		b.Number = stored[flows+i].number
		gone, err := f.db.Gone(ctx, b)
		failed = errors.Join(failed, err)
		return !gone
	})
	if stored = stored[:flows]; failed != nil || flows == 0 {
		return flows, failed
	}
	// A summary can lack batches that the table of flow records has. When a later batch is stored, nobody would send them again.
	ends, err := f.db.Ends(ctx, collector(stored[flows-1]), stored[0].number)
	if err != nil {
		return 0, err
	}
	var look []int
	for _, end := range append(ends, stored[max(0, flows-near)].number-1) { // the last ones in any case: at midnight a table can lack a part of one
		i := sort.Search(flows, func(i int) bool { return stored[i].number > end })
		for ; i < flows && stored[i].number <= end+near; i++ {
			look = append(look, i)
		}
	}
	slices.Sort(look)
	for _, i := range slices.Compact(look) {
		b, err := stored[i].read(s.o.Directory, s.flush)
		if err != nil && !errors.As(err, new(damaged)) {
			return 0, err
		}
		b.Number = stored[i].number
		if lacks, err := f.db.Lacks(ctx, b); lacks || err != nil {
			return i, err
		}
	}
	return flows, nil
}
