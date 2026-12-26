package spool

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// everywhere is the number up to which every database has all batches.
func (s *Spool) everywhere() uint64 {
	low := s.next
	for _, f := range s.feeds {
		low = min(low, f.stored)
	}
	return low
}

// used is the space of all files, and stored the part of it that every database has.
func (s *Spool) used() (used, stored int64) {
	if s.filling != nil {
		used = s.filling.bytes
	}
	all := s.everywhere()
	for _, e := range s.sealed {
		used += e.bytes
		if e.number <= all {
			stored += e.bytes
		}
	}
	return used, stored
}

// room makes place for n more bytes: stored batches go, the oldest first. Flows that wait never go.
func (s *Spool) room(n, limit int64) bool {
	used, stored := s.used()
	for used+n > limit && stored > 0 {
		size := s.dropFirst()
		used, stored = used-size, stored-size
	}
	return used+n <= limit
}

// clean removes stored batches that are too old or take too much space.
func (s *Spool) clean() {
	limit := s.o.Limits().Bytes / keepShare
	old := s.o.Clock.Now().Add(-keepFor)
	for _, stored := s.used(); stored > 0 && (stored > limit || s.sealed[0].first.Before(old)); {
		stored -= s.dropFirst()
	}
}

// dropFirst removes the oldest file, and gives its size. A file that cannot be removed is found again at the next start.
func (s *Spool) dropFirst() int64 {
	e := s.sealed[0]
	s.sealed = s.sealed[1:]
	if err := os.Remove(filepath.Join(s.o.Directory, e.name())); err != nil {
		s.o.Log.Error("a stored batch cannot be removed from the spool", "error", err)
	}
	return e.bytes
}

// Run feeds the databases until ctx ends. Then it closes the spool: call it before flod ends, and after the last Put.
func (s *Spool) Run(ctx context.Context) error {
	for _, f := range s.feeds {
		f.work.Go(func() { s.feed(ctx, f) })
	}
	s.tick(ctx)
	for _, f := range s.feeds {
		f.work.Wait()
	}
	return s.close()
}

const (
	tickEvery = 200 * time.Millisecond
	syncEvery = time.Second
)

// tick seals a batch whose time is over, and flushes files to disk.
func (s *Spool) tick(ctx context.Context) {
	ticker := time.NewTicker(tickEvery)
	defer ticker.Stop()
	for last := time.Now(); ; {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		s.sealInTime()
		if time.Since(last) >= syncEvery {
			s.sync()
			last = time.Now()
		}
	}
}

// sealInTime seals only when a database has nothing left to do. While all of them are behind, the batch goes on to
// fill: after a long outage a few large batches are stored much faster than many small ones.
func (s *Spool) sealInTime() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.filling == nil || s.filling.frames == 0 || time.Since(s.filling.since) < s.o.Limits().Wait {
		return
	}
	idle := len(s.feeds) == 0
	for _, f := range s.feeds {
		idle = idle || len(s.sealed) == 0 || f.stored >= s.sealed[len(s.sealed)-1].number
	}
	if !idle {
		return
	}
	if err := s.seal(); err != nil {
		s.blame("the spool cannot finish a batch", err)
	}
}

// sync flushes the batch that is filled, and those that were sealed since the last call.
func (s *Spool) sync() {
	s.mu.Lock()
	sealed := s.unsynced
	s.unsynced = nil
	var open *os.File
	if s.filling != nil {
		open = s.filling.file
	}
	s.mu.Unlock()
	if open == nil && len(sealed) == 0 {
		return
	}
	var err error
	if open != nil {
		err = open.Sync()
	}
	for _, f := range sealed {
		err = errors.Join(err, f.Sync(), f.Close())
	}
	if err = errors.Join(err, syncDir(s.o.Directory)); err != nil {
		s.mu.Lock()
		s.blame("the disk of the spool does not take what is written: look at dmesg", err)
		s.mu.Unlock()
	}
}

// close seals what is left, for the next start.
func (s *Spool) close() error {
	s.mu.Lock()
	var err error
	if s.filling != nil && s.filling.frames > 0 {
		err = s.seal()
	}
	s.closed = true
	s.tell()
	s.mu.Unlock()
	s.sync()
	return errors.Join(err, s.lock.Close())
}
