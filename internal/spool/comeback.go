package spool

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"time"
)

// comeBack looks for batches that waited while flod used another folder, such as when the disk of the spool was not
// there at a start. The database has later batches now, and no table takes a batch after a later one. So those that it
// never got take new numbers. Nothing is sent twice: a copy of a folder can have batches that were stored since.
func (s *Spool) comeBack(ctx context.Context, f *feed) error {
	s.mu.Lock()
	had := uint64(0)
	for _, f := range s.feeds {
		had = max(had, f.had)
	}
	var waits []entry // batches with flows: the others leave no number in the database
	for _, e := range s.sealed {
		if e.records > 0 && e.number > had {
			waits = append(waits, e)
		}
	}
	s.mu.Unlock()
	passed := func(i int) (bool, error) { // the database has this batch or a later one
		if i == len(waits) {
			return false, nil
		}
		return f.db.Has(ctx, waits[i].collector(s.o.Directory, s.o.Collector), waits[i].number)
	}
	if yes, err := passed(0); !yes || err != nil {
		return err
	}
	var failed error
	first := sort.Search(len(waits), func(i int) bool { // batches went in order: the first ones may be stored
		mine, _, err := s.whose(ctx, f, waits[i])
		failed = errors.Join(failed, err)
		return !mine
	})
	if failed != nil {
		return failed
	}
	if yes, err := passed(first); !yes || err != nil {
		return err
	}
	_, others, err := s.whose(ctx, f, waits[first])
	if err != nil {
		return err
	}
	if !others { // it may have been on its way when flod ended, and be in some of the tables
		e := waits[first]
		s.mu.Lock()
		s.note(fmt.Sprintf("flod used another spool folder for a while. %d flows that waited in this one since %s can be missing: a part of them may be stored, so flo does not send them again.",
			e.records, e.first.UTC().Format(time.RFC3339)))
		s.mu.Unlock()
		first++
		if yes, err := passed(first); !yes || err != nil {
			return err
		}
	}
	return s.renumber(waits[first].number)
}

func (s *Spool) whose(ctx context.Context, f *feed, e entry) (mine, others bool, err error) {
	b, err := e.read(s.o.Directory, s.flush)
	if err != nil && !errors.As(err, new(damaged)) {
		return false, false, err
	}
	if len(b.Flows) == 0 {
		return true, false, nil // nothing that a new number could save
	}
	from, to := b.Flows[0].Received, b.Flows[0].Received
	for i := range b.Flows {
		from, to = min(from, b.Flows[i].Received), max(to, b.Flows[i].Received)
	}
	return f.db.Whose(ctx, b.Collector, e.number, from, to)
}

// renumber gives the batches from a number on the next free numbers, in the same order. The last one goes first: when
// flod ends in between, the order of the numbers is still that of the batches.
func (s *Spool) renumber(from uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.filling != nil {
		if s.seal(); s.filling != nil {
			return errors.New("the spool cannot finish a batch")
		}
	}
	i := sort.Search(len(s.sealed), func(i int) bool { return s.sealed[i].number >= from })
	next := s.next
	s.next += uint64(len(s.sealed) - i)
	for n, e := range slices.Backward(s.sealed[i:]) {
		old := e.name()
		e.number = next + uint64(n)
		if err := os.Rename(filepath.Join(s.o.Directory, old), filepath.Join(s.o.Directory, e.name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("a batch in the spool cannot take a new number: %w", err)
		}
		s.sealed[i+n] = e
	}
	s.o.Log.Info("flod used another spool folder for a while: the flows that waited in this one are stored now", "batches", len(s.sealed)-i)
	return nil
}
