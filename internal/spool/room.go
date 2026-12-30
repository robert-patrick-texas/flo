package spool

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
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

// room makes place for n more bytes: stored batches go, the oldest first. Flows that wait never go.
func (s *Spool) room(n, limit int64) bool {
	for s.size+n > limit && s.dropStored() {
	}
	return s.size+n <= limit
}

// keepFree is the part of the disk that stored batches leave to others, one in so many: flod saves its state there, and a small
// server has both databases on it.
const keepFree = 20

// lacking says how many bytes a disk needs until that part of it is free.
func lacking(directory string) int64 {
	var d syscall.Statfs_t
	if err := syscall.Statfs(directory, &d); err != nil {
		return 0
	}
	return (int64(d.Blocks/keepFree) - int64(d.Bavail)) * d.Bsize
}

// clean removes stored batches that are too old, take too much space, or leave too little on the disk.
func (s *Spool) clean() {
	limit, need := s.o.Limits().Bytes/keepShare, s.lacking(s.o.Directory)
	old := s.o.Clock.Now().Add(-keepFor)
	all, stored := s.everywhere(), int64(0)
	for _, e := range s.sealed {
		if e.number <= all {
			stored += e.bytes
		}
	}
	for stored > limit || (stored > 0 && (need > 0 || s.sealed[0].first.Before(old))) {
		stored -= s.sealed[0].bytes
		need -= s.sealed[0].bytes
		s.dropStored()
	}
}

// dropStored removes the oldest batch, if every database has it. A file that cannot be removed is found again at the
// next start.
func (s *Spool) dropStored() bool {
	if len(s.sealed) == 0 || s.sealed[0].number > s.everywhere() {
		return false
	}
	e := s.sealed[0]
	s.sealed = s.sealed[1:]
	s.size -= e.bytes
	if err := os.Remove(filepath.Join(s.o.Directory, e.name())); err != nil {
		s.o.Log.Error("a stored batch cannot be removed from the spool", "error", err)
	}
	return true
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
			s.Flush()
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
	if idle {
		s.seal()
	}
}

// Flush brings the batch that is filled to the disk, and those that were sealed since the last call.
func (s *Spool) Flush() {
	s.flushing.Lock()
	defer s.flushing.Unlock()
	s.mu.Lock()
	sealed := s.unsynced
	s.unsynced = nil
	var open file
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
	if s.filling != nil && s.filling.frames > 0 {
		s.seal()
	}
	s.closed = true
	s.tell()
	s.mu.Unlock()
	s.Flush()
	return s.lock.Close()
}

// Size writes a size with the units of the options: 1 GB is 1024 MB.
func Size(bytes uint64) string {
	size, unit := float64(bytes), "bytes"
	for _, larger := range []string{"KB", "MB", "GB", "TB"} {
		if size < 1024 {
			break
		}
		size, unit = size/1024, larger
	}
	if unit == "bytes" {
		return fmt.Sprintf("%.0f bytes", size)
	}
	return fmt.Sprintf("%.1f %s", size, unit)
}
