//go:build load

package load

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go/chpool"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/tests/rig"
)

// sample is the state of a run at one moment.
type sample struct {
	at      time.Time
	records uint64 // that wait in the spool
	bytes   uint64 // of the spool on disk
}

// found is the newest flow that a question found.
type found struct {
	at  time.Time // of the question
	age float64   // seconds since it arrived
}

// used is what one program takes.
type used struct {
	pid     int
	marks   []mark
	highest uint64 // memory
}

// mark is the processor time that a program had used at one moment.
type mark struct {
	at      time.Time
	seconds float64
}

// mean gives the processors in use from the first look to the last, and busiest those of the busiest minute.
func (u *used) mean() float64 {
	if len(u.marks) < 2 {
		return 0
	}
	return between(u.marks[0], u.marks[len(u.marks)-1])
}

func (u *used) busiest() (most float64) {
	from := 0
	for _, m := range u.marks {
		for m.at.Sub(u.marks[from].at) > time.Minute {
			from++
		}
		if m.at.Sub(u.marks[from].at) > 50*time.Second {
			most = max(most, between(u.marks[from], m))
		}
	}
	return most
}

func between(a, b mark) float64 { return (b.seconds - a.seconds) / b.at.Sub(a.at).Seconds() }

// watch looks at flod, the flow database and the sender once a second.
type watch struct {
	began   time.Time
	mu      sync.Mutex // for samples: a test waits for one
	samples []sample
	program map[string]*used // by the name in the report
	drops   uint64           // packets that the kernel dropped at the port of flod
	fresh   []found
	faults  map[string]bool // what flod said of itself

	port string
	stop context.CancelFunc
	done sync.WaitGroup
}

// watches begins to look. end stops it.
func watches(t *testing.T, flod *rig.Program, sender int, flows *chpool.Pool) *watch {
	t.Helper()
	_, port, _ := strings.Cut(flod.Address, ":")
	n, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	w := &watch{began: time.Now(), port: fmt.Sprintf(":%04X", n), faults: map[string]bool{},
		program: map[string]*used{"flod": {pid: flod.Process.Pid}, "ClickHouse": {pid: server(t)}, "flogen": {pid: sender}}}
	for _, p := range w.program {
		p.look()
	}
	ctx, stop := context.WithCancel(t.Context())
	w.stop = stop
	w.done.Go(func() {
		for tick := time.NewTicker(time.Second); ; {
			select {
			case <-ctx.Done():
				tick.Stop()
				return
			case <-tick.C:
				w.look(ctx, flod)
			}
		}
	})
	w.done.Go(func() {
		for ctx.Err() == nil {
			w.ask(ctx, flows)
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Second):
			}
		}
	})
	return w
}

func (w *watch) end() {
	w.stop()
	w.done.Wait()
}

func (w *watch) look(ctx context.Context, flod *rig.Program) {
	for _, p := range w.program {
		p.look()
	}
	w.drops = max(w.drops, dropped(w.port))
	s, err := flod.Control.Status(ctx)
	if err != nil {
		return // it is busy, or the run is over
	}
	w.mu.Lock()
	w.samples = append(w.samples, sample{at: time.Now(), records: s.Spool.Records, bytes: s.Spool.Bytes})
	w.mu.Unlock()
	for _, f := range s.Faults {
		w.faults[f] = true
	}
}

// ask finds the newest flow as a page would, and says how long ago it arrived.
func (w *watch) ask(ctx context.Context, flows *chpool.Pool) {
	at := time.Now()
	newest, err := chdb.Number(ctx, flows, fmt.Sprintf("SELECT toUInt64(greatest(0, toUnixTimestamp64Milli(max(received)))) AS n FROM flow WHERE time > toDateTime(%d, 'UTC')", at.Unix()-300))
	if err == nil && newest > 0 {
		w.fresh = append(w.fresh, found{at, at.Sub(time.UnixMilli(int64(newest))).Seconds()})
	}
}

// ages are those of the questions before a moment. After the last flow, the newest one only grows older.
func (w *watch) ages(before time.Time) (out []float64) {
	for _, f := range w.fresh {
		if f.at.Before(before) {
			out = append(out, f.age)
		}
	}
	return out
}

// empty waits until nothing is in the spool, and says how many seconds after a moment that was.
func (w *watch) empty(t *testing.T, from time.Time) float64 {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Minute); ; time.Sleep(200 * time.Millisecond) {
		w.mu.Lock()
		last := sample{records: 1}
		if n := len(w.samples); n > 0 {
			last = w.samples[n-1]
		}
		w.mu.Unlock()
		if last.at.After(from) && last.records == 0 {
			return last.at.Sub(from).Seconds()
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d records wait in the spool 30 minutes after the last packet", last.records)
		}
	}
}

// highest is the sample with the most records in the spool.
func (w *watch) highest() sample {
	if len(w.samples) == 0 {
		return sample{}
	}
	return slices.MaxFunc(w.samples, func(a, b sample) int { return int(int64(a.records) - int64(b.records)) })
}

// below says how long after a moment the spool first held fewer records than a limit. nil: never while the test looked.
func (w *watch) below(from time.Time, limit uint64) any {
	for _, s := range w.samples {
		if s.at.After(from) && s.records < limit {
			return s.at.Sub(from).Seconds()
		}
	}
	return nil
}

// tick is the unit of processor time in /proc.
const tick = 100

func (u *used) look() {
	stat := text(fmt.Sprintf("/proc/%d/stat", u.pid))
	fields := strings.Fields(stat[strings.LastIndex(stat, ")")+1:]) // the name before it can hold spaces
	if len(fields) < 13 {
		return // it has ended
	}
	user, _ := strconv.ParseFloat(fields[11], 64)
	system, _ := strconv.ParseFloat(fields[12], 64)
	u.marks = append(u.marks, mark{time.Now(), (user + system) / tick})
	u.highest = max(u.highest, kilobytes(first(fmt.Sprintf("/proc/%d/status", u.pid), "VmRSS")))
}

// dropped reads how many packets found the buffer of a UDP port full.
func dropped(port string) (n uint64) {
	for line := range strings.Lines(text("/proc/net/udp")) {
		if f := strings.Fields(line); len(f) > 12 && strings.HasSuffix(f[1], port) {
			d, _ := strconv.ParseUint(f[len(f)-1], 10, 64)
			n += d
		}
	}
	return n
}

// server gives the process of the ClickHouse of this run. make load names its container.
func server(t *testing.T) int {
	t.Helper()
	container := os.Getenv("FLO_TEST_CONTAINER")
	if container == "" {
		t.Fatal("FLO_TEST_CONTAINER names no container of ClickHouse to measure: run make load")
	}
	out, err := exec.CommandContext(t.Context(), "docker", "inspect", "-f", "{{.State.Pid}}", container).Output()
	if err != nil {
		t.Fatalf("docker does not know the container %s: %v", container, err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatal(err)
	}
	return pid
}

// share gives a value that so many percent of the values do not go over. nil: there are none.
func share(values []float64, percent int) any {
	if len(values) == 0 {
		return nil
	}
	v := slices.Sorted(slices.Values(values))
	return v[(len(v)*percent+99)/100-1]
}
