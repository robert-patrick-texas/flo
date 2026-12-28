// Package spool keeps flows and measures on disk until the flow database has them. README.md beside this file says what
// it promises, and what each fault costs. The rules are those of docs/design/data-model.md, "Written once".
//
// What it promises:
//   - When Put returns nil, the flows survive the end of flod, also by a kill. A loss of power can take those of the
//     last second: the file is flushed to disk once a second, and always before its flows go to a database.
//   - Each batch reaches each database whole and once, in order, however often either side stops in between.
//   - A full spool refuses new flows and says so. It never drops flows that it has taken.
//
// A batch is one file (file.go). A sealed one never changes, so that sending it again sends the same rows. Each database
// has a feed of its own (feed.go) with a cursor: the number of the last batch that it has. Stored batches stay for a
// while, for a replay and for a database that lost its newest data (control.go).
package spool

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	// maxPut is the most flows that one Put takes: a frame has a size of 32 bits.
	maxPut = 100_000
	// Stored batches stay this long, and take this part of the space at most.
	keepFor   = 24 * time.Hour
	keepShare = 4
	// healthShare is the part of the space that only measures may use: they say how many flows a full spool refused.
	healthShare = 20
	// askFor is how long flod waits at its start for the highest batch number of each database.
	askFor = 5 * time.Second
)

// Limits come from the options spool.*. They can change while flod runs.
type Limits struct {
	Bytes   int64         // of all files
	Records int           // of one batch
	Wait    time.Duration // a batch goes after this time, also when it is not full
}

// LimitsFrom reads the options.
func LimitsFrom(c *config.Config) Limits {
	return Limits{Bytes: c.Size("spool.max_size"), Records: c.Int("spool.batch_records"), Wait: c.Duration("spool.batch_time")}
}

// Options say where the spool is and whom it feeds.
type Options struct {
	Directory string
	Collector uint16 // node.collector
	Databases []Database
	Settings  model.SettingsSource // which range numbers are lists of providers
	Limits    func() Limits        // those in force now
	Clock     model.Clock
	Log       *slog.Logger
}

// Spool is a model.FlowSink and a model.HealthSink. Many goroutines may use it at once.
type Spool struct {
	o     Options
	lock  *os.File
	feeds []*feed
	flush func(*os.File) error // of a batch, before it goes to a database

	lacking func(directory string) int64

	flushing sync.Mutex // for Flush, before mu: one call must not close the file of another

	mu       sync.Mutex
	changed  chan struct{} // closed, and made new, when a waiting goroutine should look again
	filling  *filling      // nil: the next Put begins a batch
	next     uint64        // number of the next batch
	sealed   []entry       // by number: those that wait, and stored ones that stay for a while
	size     int64         // of all batches, with the one that is filled
	unsynced []file        // sealed and not flushed yet
	settings *model.Settings
	lists    []uint32 // the range numbers of all lists of providers since the start
	hold     *hold
	refused  error // why the last Put was refused. nil: it was not
	closed   bool
	faults   []fault
	measure  measure
	again    *control.Again
}

// file is what the spool needs of an *os.File.
type file interface {
	io.WriterAt
	Truncate(size int64) error
	Sync() error
	Close() error
}

type filling struct {
	entry
	file   file
	frames int
	lists  int       // how many of Spool.lists are in it
	since  time.Time // by the real clock, for Limits.Wait
}

// Open takes over the folder. It seals what the last flod left, and settles the number of the next batch. It needs no
// database, but waits for one for a few seconds.
func Open(ctx context.Context, o Options) (*Spool, error) {
	if err := os.MkdirAll(o.Directory, 0o700); err != nil {
		return nil, fmt.Errorf("the spool folder cannot be made: %w", err)
	}
	lock, err := os.OpenFile(filepath.Join(o.Directory, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("the spool cannot be used: %w", err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, errors.Join(fmt.Errorf("another flod uses the spool %s: stop it first", o.Directory), lock.Close())
	}
	s := &Spool{o: o, lock: lock, flush: (*os.File).Sync, lacking: lacking, changed: make(chan struct{}), next: 1}
	if err := s.read(); err != nil {
		return nil, errors.Join(fmt.Errorf("the spool %s cannot be read: %w", o.Directory, err), lock.Close())
	}
	s.number(ctx)
	return s, nil
}

// read finds the batches and the cursors on disk. A file that cannot be read is a fault, and stops no start: without flod
// the flows of all routers would be lost.
func (s *Spool) read() error {
	files, err := os.ReadDir(s.o.Directory)
	if err != nil {
		return err
	}
	for _, f := range files {
		switch name := f.Name(); {
		case strings.HasPrefix(name, "."):
			if f.Type().IsRegular() { // a cursor that was half written. It does no harm where it cannot be removed
				_ = os.Remove(filepath.Join(s.o.Directory, name))
			}
		case strings.HasSuffix(name, ".open"):
			e, ok, err := recoverOpen(s.o.Directory, name)
			if err != nil {
				s.blame("flows wait in the file "+name+" of the spool until flod starts again", err)
			} else if ok {
				s.sealed = append(s.sealed, e)
			}
			s.next = max(s.next, e.number+1)
		default:
			e, ok := parseName(name)
			info, ierr := f.Info()
			if ok && ierr == nil {
				e.bytes = info.Size()
				s.sealed = append(s.sealed, e)
			}
		}
	}
	slices.SortFunc(s.sealed, func(a, b entry) int { return cmp.Compare(a.number, b.number) })
	for _, e := range s.sealed {
		s.size += e.bytes
	}
	if n := len(s.sealed); n > 0 {
		s.next = max(s.next, s.sealed[n-1].number+1)
	}
	s.again = readAgain(s.o.Directory)
	for _, db := range s.o.Databases {
		f := &feed{db: db, loads: map[uint64]*load{}}
		if f.stored, err = readCursor(s.o.Directory, db.Name()); err != nil {
			s.blame("the spool cannot read what is stored, so it asks the flow database", err)
		}
		f.had = f.stored
		f.losses = readLosses(s.o.Directory, db.Name())
		s.next = max(s.next, f.stored+1)
		s.feeds = append(s.feeds, f)
	}
	return nil
}

// number makes sure that no batch gets a number that a database has seen. The database would take the batch for one
// that it has, and its flows would be lost without an error. A database that does not answer may know higher numbers
// than an old or new spool: then the time in ms is higher than any number given before.
func (s *Spool) number(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, askFor)
	defer cancel()
	for _, f := range s.feeds {
		highest, err := f.db.Highest(ctx, s.o.Collector, s.next)
		if err != nil {
			s.o.Log.Warn("the flow database does not say which batches it has, so the numbers go on from the time", "database", f.db.Name(), "error", err)
			highest = uint64(time.Now().UnixMilli())
		}
		s.next = max(s.next, highest+1)
	}
	for _, f := range s.feeds {
		f.sent = s.next - 1 // the last flod may have sent any of them
		if _, waits := s.after(f.stored); !waits {
			f.stored, f.had = f.sent, f.sent
		}
	}
}

// Put writes flows to the spool. See model.FlowSink.
func (s *Spool) Put(_ context.Context, flows []model.Flow) error {
	switch {
	case len(flows) == 0:
		return nil
	case len(flows) > maxPut:
		return fmt.Errorf("the spool takes %d flows at once, and not %d", maxPut, len(flows))
	}
	return s.add(kindFlows, len(flows), encodeFlows(flows))
}

// PutHealth writes the measures of a minute to the spool. See model.HealthSink.
func (s *Spool) PutHealth(_ context.Context, h model.Health) error {
	payload, err := json.Marshal(h)
	if err != nil {
		return err
	}
	return s.add(kindHealth, 0, payload)
}

func (s *Spool) add(kind, records int, payload []byte) error {
	b := frame(kind, records, payload)
	limits := s.o.Limits()
	if kind == kindFlows {
		limits.Bytes -= limits.Bytes / healthShare
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("the spool is closed: flod is stopping")
	}
	if s.filling != nil && s.filling.records > 0 && s.filling.records+records > limits.Records {
		s.seal()
	}
	if kind == kindFlows {
		b = append(s.newLists(), b...)
	}
	err := s.write(b, limits.Bytes)
	if err != nil || kind == kindFlows {
		s.refused = err
	}
	if err != nil {
		return err
	}
	if kind == kindFlows {
		s.filling.lists = len(s.lists)
	}
	s.filling.records += records
	if s.filling.records >= limits.Records {
		s.seal()
	}
	return nil
}

// newLists gives a frame with the lists of providers that the batch does not name yet. They go into the file, and are not
// looked up when the batch is stored: a batch that is sent after a change of the settings must have the same rows as
// before. A list that is gone from the settings stays here: its number is never used again, so a flow that has it means
// that list.
func (s *Spool) newLists() []byte {
	if now := s.o.Settings.Current(); now != nil && now != s.settings { // nil: then no flow can name a list
		s.settings = now
		for _, p := range now.Providers {
			if !slices.Contains(s.lists, p.Number) {
				s.lists = append(s.lists, p.Number)
			}
		}
	}
	has := 0
	if s.filling != nil {
		has = s.filling.lists
	}
	if has == len(s.lists) {
		return nil
	}
	payload, _ := json.Marshal(s.lists[has:]) // numbers
	return frame(kindLists, 0, payload)
}

// noSpace says that the disk is full before the spool is. For the caller of Put it is the same.
type noSpace struct{}

func (noSpace) Error() string {
	return "the disk of the spool has no space left: remove other files from it, or give it more space"
}
func (noSpace) Is(target error) bool { return target == model.ErrSpoolFull }

// write adds frames to the batch that is filled, whole or not at all. When the disk is full before the spool is,
// stored batches make place.
func (s *Spool) write(b []byte, limit int64) error {
	if !s.room(int64(len(b)+headSize), limit) {
		return model.ErrSpoolFull
	}
	for {
		switch err := s.append(b); {
		case err == nil:
			return nil
		case !errors.Is(err, syscall.ENOSPC) && !errors.Is(err, syscall.EDQUOT):
			return fmt.Errorf("the spool cannot be written: %w", err)
		case !s.dropStored():
			return noSpace{}
		}
	}
}

func (s *Spool) append(b []byte) error {
	if s.filling == nil {
		if err := s.begin(); err != nil {
			return err
		}
	}
	f := s.filling
	if _, err := f.file.WriteAt(b, f.bytes); err != nil {
		return errors.Join(err, f.file.Truncate(f.bytes))
	}
	f.bytes += int64(len(b))
	s.size += int64(len(b))
	f.frames++
	return nil
}

func (s *Spool) begin() error {
	now := s.o.Clock.Now()
	e := entry{number: s.next, first: now, bytes: headSize}
	path := filepath.Join(s.o.Directory, openName(e.number))
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	h := head{Format: format, Needs: needs, Collector: s.o.Collector, Number: e.number, First: now.UnixMilli()}
	copy(h.Magic[:], magic)
	if _, err := file.Write(h.bytes()); err != nil {
		return errors.Join(err, file.Close(), os.Remove(path))
	}
	s.next++
	s.size += headSize
	s.filling = &filling{entry: e, file: file, since: time.Now()}
	return nil
}

// seal ends the batch that is filled. From now on nothing in it changes, and the feeds may have it. When the disk
// refuses, the batch goes on to fill, and the next call tries again: no flow is lost.
func (s *Spool) seal() {
	f := s.filling
	if err := os.Rename(filepath.Join(s.o.Directory, openName(f.number)), filepath.Join(s.o.Directory, f.name())); err != nil {
		s.blame("the spool cannot finish a batch", err)
		return
	}
	s.sealed = append(s.sealed, f.entry)
	s.unsynced = append(s.unsynced, f.file)
	s.filling = nil
	s.tell()
}

// tell wakes every goroutine that waits in until.
func (s *Spool) tell() {
	close(s.changed)
	s.changed = make(chan struct{})
}

// until waits until ok is true. It calls ok with the lock.
func (s *Spool) until(ctx context.Context, ok func() bool) error {
	for {
		s.mu.Lock()
		done, changed := ok(), s.changed
		s.mu.Unlock()
		if done {
			return nil
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
