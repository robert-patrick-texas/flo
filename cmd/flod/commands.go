package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo"
	"github.com/robert-patrick-texas/flo/internal/capture"
	"github.com/robert-patrick-texas/flo/internal/control"
)

var _ control.Collector = (*collector)(nil)

// Status tells how flod is now.
func (f *collector) Status(context.Context) (*control.Status, error) {
	c := f.env.Config()
	s := &control.Status{Version: flo.Version(), Collector: uint16(c.Int("node.collector")), Started: f.started, Settings: f.settings.Current().Version,
		Clock: c.Text("collector.clock"), Listen: f.sockets.Addresses(), Spool: f.storage.Status(), Faults: f.faults()}
	if last := f.last.Load(); last != nil {
		s.Last = *last
	}
	s.Capture = captured(f.recorder.Status())
	return s, nil
}

// captured is the capture that runs, or the last one when its file is not whole.
func captured(r *capture.Status) *control.CaptureStatus {
	if r == nil || !r.Running && captureFault(r) == "" {
		return nil
	}
	return &control.CaptureStatus{File: r.File, Bytes: r.Bytes, Packets: r.Packets, Started: r.Started.UTC(), Running: r.Running, Fault: captureFault(r)}
}

// faults are what a person should look at, worst first.
func (f *collector) faults() []string {
	out := []string{}
	select {
	case <-f.reading:
		out = append(out, "flod was drained and does not listen: systemctl restart flod starts it again")
	default:
	}
	out = append(append(append(out, f.storage.Faults()...), f.routers.Faults()...), f.settings.faults()...)
	out = append(out, f.enricher.Faults()...)
	if f.settings.Current().Version == 0 {
		out = append(out, "no settings are published yet, so no router is accepted")
	}
	if last := f.last.Load(); last != nil && last.KernelDrops > 0 {
		out = append(out, fmt.Sprintf("the kernel dropped %d packets in the last minute: flod did not read them in time", last.KernelDrops))
	}
	if asked, got := f.sockets.Buffer(); got < 2*asked {
		out = append(out, fmt.Sprintf("the kernel granted a receive buffer of %d MB and not %d MB: run sysctl -w net.core.rmem_max=%d, and restart flo-listen.socket and flod", got/2>>20, asked>>20, asked))
	}
	if want := f.env.Config().List("collector.listen"); !samePorts(want, f.sockets.Addresses()) {
		out = append(out, fmt.Sprintf("flod listens on %v, and collector.listen names %v: change flo-listen.socket too", f.sockets.Addresses(), want))
	}
	if r := f.recorder.Status(); r != nil && captureFault(r) != "" {
		out = append(out, captureFault(r))
	}
	return slices.Clip(out)
}

// samePorts compares where flod should listen with where it does. It looks at the ports only: one address has several forms.
// Port 0 is any port.
func samePorts(want, have []string) bool {
	ports := func(list []string) (out []string) {
		for _, a := range list {
			_, port, _ := net.SplitHostPort(a)
			out = append(out, port)
		}
		slices.Sort(out)
		return out
	}
	w := ports(want)
	return len(want) == len(have) && (slices.Contains(w, "0") || slices.Equal(w, ports(have)))
}

// captureFault says why the file of a capture is not whole, or "".
func captureFault(r *capture.Status) string {
	switch {
	case r.Err != nil:
		return fmt.Sprintf("the capture %s is not whole: %v", r.File, r.Err)
	case r.Missed > 0:
		return fmt.Sprintf("the capture %s lacks %d packets: the disk was too slow", r.File, r.Missed)
	}
	return ""
}

func (f *collector) Hold(ctx context.Context, limit time.Duration) (*control.Hold, error) {
	return f.storage.Hold(ctx, limit)
}

func (f *collector) Held(ctx context.Context, id string) (*control.Hold, error) {
	return f.storage.Held(ctx, id)
}

func (f *collector) Release(ctx context.Context, id string) error { return f.storage.Release(ctx, id) }

func (f *collector) Replay(ctx context.Context, from time.Time) error {
	return f.storage.Replay(ctx, from)
}

// Drain stops listening, and waits until everything that came before is in the database: what the kernel still holds too.
func (f *collector) Drain(ctx context.Context, limit time.Duration) (err error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	f.env.Log.Info("a drain begins: flod receives no flows until it starts again")
	defer func() {
		if err != nil {
			err = fmt.Errorf("%w. flod receives no flows now: systemctl restart flod starts it again", err)
			f.env.Log.Error("the drain is not complete", "error", err)
			return
		}
		f.env.Log.Info("the drain is complete, and flod receives no flows: systemctl restart flod starts it again")
	}()
	f.draining.Store(true)
	f.stopRead()
	select {
	case <-f.reading:
	case <-ctx.Done():
		return errors.New("flod did not stop listening in time")
	}
	notSaved := f.routers.Close()
	err = f.storage.Drain(ctx)
	if notSaved != nil { // on a full disk: what was stored now has made place
		notSaved = f.routers.Close()
	}
	return errors.Join(err, notSaved)
}

// Capture begins a capture, or stops the one that runs.
func (f *collector) Capture(_ context.Context, r control.CaptureRequest) error {
	if r == (control.CaptureRequest{}) {
		return f.recorder.Stop()
	}
	most := f.env.Config().Size("capture.max_size")
	if r.Bytes == 0 {
		r.Bytes = most
	}
	if r.Bytes > most {
		return fmt.Errorf("a capture has %d bytes at most (capture.max_size)", most)
	}
	q := capture.Request{File: r.File, Bytes: r.Bytes, Seconds: r.Seconds}
	if r.Router != "" {
		var ok bool
		if q.From, ok = f.routers.Router(r.Router); !ok {
			var err error
			if q.From, err = netip.ParseAddr(r.Router); err != nil {
				return fmt.Errorf("there is no router %q: give its name, or the address that it sends from", r.Router)
			}
		}
	}
	return f.recorder.Start(q)
}
