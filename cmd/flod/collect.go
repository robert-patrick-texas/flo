package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/robert-patrick-texas/flo"
	"github.com/robert-patrick-texas/flo/internal/capture"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/exporter"
	"github.com/robert-patrick-texas/flo/internal/listen"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/service"
)

const (
	tickEvery = time.Second
	workEvery = 2 // ticks between two saves, and two looks for new settings
)

// collector is flod at work. It implements control.Collector.
type collector struct {
	parts
	env       *service.Env
	clock     model.Clock
	settings  *published
	sockets   *listen.Sockets
	routers   *exporter.Group
	recorder  *capture.Recorder
	host      host
	started   time.Time
	directory string
	stopRead  context.CancelFunc
	draining  atomic.Bool
	reading   chan struct{} // closed when nobody reads the sockets any more
	last      atomic.Pointer[model.CollectorMinute]
}

func limits(c *config.Config) exporter.Limits {
	return exporter.Limits{TemplateWait: c.Duration("collector.template_wait"), Senders: c.Int("collector.waiting_senders")}
}

// collect runs flod until ctx ends. The kernel keeps what arrives after that, when systemd holds the sockets.
func collect(ctx context.Context, env *service.Env, socket string, build makeParts) error {
	c := env.Config()
	f := &collector{env: env, clock: model.SystemClock{}, started: time.Now().UTC(), directory: c.Text("collector.directory"), reading: make(chan struct{}),
		recorder: capture.NewRecorder(c.Text("capture.directory"))}
	if c.Text("collector.clock") == "traffic" {
		if len(c.List("collector.listen")) != 1 {
			return errors.New(`collector.clock = "traffic" needs exactly one address in collector.listen: packets must come in the order in which they were sent`)
		}
		f.clock = new(model.TrafficClock)
	}
	if err := os.MkdirAll(f.directory, 0o750); err != nil {
		env.Log.Error("flod collects, but cannot keep its state for the next start", "error", err)
	}
	// The sockets first: from here on the kernel keeps what comes, however long the rest takes.
	var err error
	if f.sockets, err = listen.Open(c.List("collector.listen"), int(c.Size("collector.receive_buffer"))); err != nil {
		return err
	}
	defer f.sockets.Close()
	f.sockets.Load(f.directory)
	f.settings = openPublished(c.Text("settings.directory"), f.directory, env.Log)
	if f.parts, err = build(ctx, env, f.clock, f.settings); err != nil {
		return err
	}
	f.routers = exporter.New(exporter.Config{Directory: f.directory, Clock: f.clock, Log: env.Log, Enricher: f.enricher, Flows: f.storage, Health: f.storage,
		Collector: f.measure, Flush: f.storage.Flush, Limits: limits(c)})
	f.routers.Use(f.settings.Current())
	return f.run(ctx, socket)
}

func (f *collector) run(ctx context.Context, socket string) error {
	// The storage outlives the readers: it takes the last flows after them.
	storing, stopStoring := context.WithCancel(context.WithoutCancel(ctx))
	defer stopStoring()
	stored := make(chan struct{})
	var notStored error

	reading, stopRead := context.WithCancel(ctx)
	defer stopRead()
	f.stopRead = stopRead
	stopServing := f.serve(ctx, socket)
	defer stopServing()
	working, stopWorking := context.WithCancel(ctx)
	defer stopWorking()
	worked := make(chan struct{})
	go func() { defer close(worked); f.work(working) }()

	go func() {
		defer close(stored)
		if notStored = f.storage.Run(storing); storing.Err() == nil {
			stopRead() // it broke: flod ends, the kernel keeps what comes, and systemd starts flod again
		}
	}()
	f.env.Ready()
	f.env.Log.Info("flod collects", "listen", f.sockets.Addresses(), "settings", f.settings.Current().Version)
	receive := func(d capture.Datagram) {
		f.recorder.See(d)
		f.routers.Receive(d)
	}
	err := f.sockets.Read(reading, receive)
	if err == nil && f.draining.Load() {
		err = f.sockets.Empty(time.Now(), receive)
	}
	close(f.reading)
	if err == nil { // after a drain flod waits for its end
		select {
		case <-ctx.Done():
		case <-stored:
			err = errors.New("the spool stopped by itself")
		}
	}
	stopWorking()
	<-worked
	err = errors.Join(err, f.routers.Close(), f.sockets.Save(f.directory), f.recorder.Close())
	stopStoring()
	<-stored
	return errors.Join(err, notStored)
}

// work does what comes back again: the measures of each minute, the state on disk, new settings and new options.
func (f *collector) work(ctx context.Context) {
	tick := time.NewTicker(tickEvery)
	defer tick.Stop()
	for n := 1; ; n++ {
		select {
		case <-ctx.Done():
			return
		case <-f.env.Reload:
			f.routers.SetLimits(limits(f.env.Config()))
			continue
		case <-tick.C:
		}
		if _, traffic := f.clock.(*model.TrafficClock); !traffic {
			f.routers.Tick()
		}
		if n%workEvery == 0 {
			f.settings.look(f.use)
			_ = f.routers.Save() // it reports its own faults
			if err := f.sockets.Save(f.directory); err != nil {
				f.env.Log.Error("the counters of the sockets cannot be saved", "error", err)
			}
		}
	}
}

// use puts new settings in force: first where facts come from, and then for the routers.
func (f *collector) use(s *model.Settings) error {
	if err := f.enricher.Use(s); err != nil {
		return err
	}
	f.routers.Use(s)
	return nil
}

// measure adds to a minute what is not about routers.
func (f *collector) measure(m *model.CollectorMinute) {
	m.Name, m.Version = f.env.Config().Text("node.name"), flo.Version()
	if m.Name == "" {
		m.Name, _ = os.Hostname()
	}
	m.KernelDrops = f.sockets.Drops()
	m.BufferAsked, m.BufferGot = f.sockets.Buffer()
	f.host.measure(m)
	f.storage.Measure(m)
	last := *m
	f.last.Store(&last)
}

// serve answers the commands on this server. Without its socket flod collects all the same.
func (f *collector) serve(ctx context.Context, socket string) (stop func()) {
	ln, err := listenUnix(socket, f.env.Log)
	if err != nil {
		f.env.Log.Error("the commands on this server cannot reach flod", "error", err)
		return func() {}
	}
	server := &http.Server{Handler: control.Handler(f), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := server.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			f.env.Log.Error("the commands on this server cannot reach flod", "error", err)
		}
	}()
	return func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		if server.Shutdown(ctx) != nil {
			_ = server.Close()
		}
	}
}

// listenUnix opens the socket for root and for the group of its folder. What a flod left that was killed goes first.
func listenUnix(path string, log *slog.Logger) (net.Listener, error) {
	if conn, err := net.Dial("unix", path); err == nil {
		_ = conn.Close()
		return nil, fmt.Errorf("another flod answers on %s", path)
	}
	folder := filepath.Dir(path)
	if err := os.MkdirAll(folder, 0o750); err != nil {
		return nil, err
	}
	if old, err := os.Lstat(path); err == nil {
		if old.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("%s is there and is no socket: name another path with -control", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(folder); err == nil {
		if s, ok := info.Sys().(*syscall.Stat_t); ok {
			if err := os.Chown(path, -1, int(s.Gid)); err != nil {
				log.Warn("the group of the folder cannot use the socket for commands: flod must be in that group", "socket", path, "error", err)
			}
		}
	}
	return ln, os.Chmod(path, 0o660)
}
