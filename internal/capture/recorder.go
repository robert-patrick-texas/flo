package capture

import (
	"bufio"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Recorder writes what arrives to a file, while somebody asked for it. The reader of the socket never waits for the
// disk: what does not fit in the queue is left out and counted.
type Recorder struct {
	directory string

	busy atomic.Pointer[recording]
	mu   sync.Mutex // for Start, Stop and last
	last *recording
}

// Request asks for a capture.
type Request struct {
	File    string     // a new file in the folder of captures
	From    netip.Addr // only this sender. Not valid: everybody
	Bytes   int64      // it stops before the file is larger
	Seconds int64      // and after this time. 0: MaxTime
}

// MaxTime is the longest capture.
const MaxTime = 24 * time.Hour

// Status is a capture that runs, or the last one.
type Status struct {
	File           string
	Bytes, Packets int64
	Missed         int64 // left out because the disk was too slow
	Started        time.Time
	Running        bool
	Err            error
}

type recording struct {
	Request
	path          string
	started, ends time.Time
	queue         chan []byte
	done          chan struct{}
	stop          sync.Once
	quit          chan struct{}

	queued, bytes, packets, missed atomic.Int64
	err                            error // read it after done
}

// NewRecorder makes one for a folder. The folder is made when the first capture begins.
func NewRecorder(directory string) *Recorder { return &Recorder{directory: directory} }

var plainName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// Start begins a capture. Only one runs at a time, and it never writes over a file.
func (r *Recorder) Start(q Request) error {
	q.From = model.PlainAddress(q.From)
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.busy.Load() != nil:
		return errors.New("a capture runs already: stop it first")
	case !plainName.MatchString(q.File):
		return errors.New("the name of a capture has only letters, digits, dots and dashes, such as s01-r01.pcap")
	case q.Bytes < headSize+packetHead || q.Seconds < 0 || time.Duration(q.Seconds) > MaxTime/time.Second:
		return fmt.Errorf("a capture needs a size, and lasts %s at most", MaxTime)
	}
	if err := os.MkdirAll(r.directory, 0o750); err != nil {
		return err
	}
	path := filepath.Join(r.directory, q.File)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("the capture needs a new file: %w", err)
	}
	limit := MaxTime
	if q.Seconds > 0 {
		limit = time.Duration(q.Seconds) * time.Second
	}
	now := time.Now()
	c := &recording{Request: q, path: path, started: now, ends: now.Add(limit), queue: make(chan []byte, 8192), done: make(chan struct{}), quit: make(chan struct{})}
	c.queued.Store(headSize)
	r.last = c
	r.busy.Store(c)
	go func() {
		c.err = c.write(f)
		r.busy.CompareAndSwap(c, nil)
		close(c.done)
	}()
	return nil
}

// See gives the capture one packet. It costs nothing while none runs.
func (r *Recorder) See(d Datagram) {
	c := r.busy.Load()
	if c == nil || (c.From.IsValid() && model.PlainAddress(d.From.Addr()) != c.From) {
		return
	}
	size := int64(packetHead + 48 + len(d.Data))
	if c.queued.Add(size) > c.Bytes {
		c.end()
		return
	}
	select {
	case c.queue <- Append(make([]byte, 0, size), d):
	default:
		c.missed.Add(1)
	}
}

func (c *recording) end() { c.stop.Do(func() { close(c.quit) }) }

func (c *recording) write(f *os.File) error {
	out := bufio.NewWriterSize(f, 1<<20)
	err := WriteHead(out)
	c.bytes.Store(headSize)
	timer := time.NewTimer(time.Until(c.ends))
	defer timer.Stop()
	put := func(b []byte) {
		if err == nil {
			_, err = out.Write(b)
			c.bytes.Add(int64(len(b)))
			c.packets.Add(1)
		}
	}
	for running := true; running && err == nil; {
		select {
		case b := <-c.queue:
			put(b)
		case <-timer.C:
			running = false
		case <-c.quit:
			running = false
		}
	}
	for { // what was in the queue at the end
		select {
		case b := <-c.queue:
			put(b)
			continue
		default:
		}
		if err == nil { // else Flush says the same once more
			err = out.Flush()
		}
		return errors.Join(err, f.Sync(), f.Close())
	}
}

// Stop ends the capture that runs, and waits until its file is whole. Without one it does nothing.
func (r *Recorder) Stop() error {
	r.mu.Lock()
	c := r.last
	r.mu.Unlock()
	if c == nil {
		return nil
	}
	c.end()
	<-c.done
	return c.err
}

// Close ends the capture that runs, at the end of flod. How an earlier one ended is no error then: Status has said it.
func (r *Recorder) Close() error {
	if r.busy.Load() == nil {
		return nil
	}
	return r.Stop()
}

// Status tells of the capture that runs, or the last one. nil: there was none.
func (r *Recorder) Status() *Status {
	r.mu.Lock()
	c := r.last
	r.mu.Unlock()
	if c == nil {
		return nil
	}
	s := &Status{File: c.path, Bytes: c.bytes.Load(), Packets: c.packets.Load(), Missed: c.missed.Load(), Started: c.started}
	select {
	case <-c.done:
		s.Err = c.err
	default:
		s.Running = true
	}
	return s
}
