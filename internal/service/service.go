// Package service is what flod, flo-api and flo-worker do alike: flags, options, log, signals, and
// telling systemd that they are ready.
package service

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"

	"github.com/robert-patrick-texas/flo"
	"github.com/robert-patrick-texas/flo/internal/config"
)

// Env is what a service gets. A test makes its own.
type Env struct {
	Config func() *config.Config // the options in force. Call it each time: systemctl reload changes them
	Log    *slog.Logger
	// Reload gets a signal after new options are in force. Options that need a restart keep their old value.
	Reload <-chan struct{}
	Ready  func() // tells systemd that the service does its work (Type=notify). Outside systemd it does nothing
}

func notify(state string) {
	conn, err := net.Dial("unixgram", os.Getenv("NOTIFY_SOCKET"))
	if err != nil {
		return // not started by systemd
	}
	defer conn.Close()
	_, _ = conn.Write([]byte(state)) // systemd waits, and says so in its journal
}

// Main runs a service until it is told to stop, and ends the program. run returns nil after a clean stop.
func Main(name string, run func(context.Context, *Env) error) {
	version := flag.Bool("version", false, "print the version")
	dir := flag.String("config", config.Directory, "folder of config.toml")
	flag.Parse()
	if *version {
		fmt.Println(flo.VersionLine(name))
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := start(ctx, *dir, run)
	stop()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		os.Exit(1)
	}
}

func start(ctx context.Context, dir string, run func(context.Context, *Env) error) error {
	c, err := config.Load(dir)
	if err != nil {
		return err
	}
	level := new(slog.LevelVar)
	var inForce atomic.Pointer[config.Config]
	reload := make(chan struct{}, 1)
	env := &Env{Config: inForce.Load, Log: slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})), Reload: reload, Ready: func() { notify("READY=1") }}
	use := func(c *config.Config) {
		inForce.Store(c)
		_ = level.UnmarshalText([]byte(c.Text("log.level"))) // the catalogue allows only words that slog knows
	}
	use(c)
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	go func() {
		for range hup {
			next, err := config.Load(dir)
			if err != nil {
				env.Log.Error("the options have a mistake, so the old ones stay", "error", err)
				continue
			}
			if waiting := next.Keep(env.Config()); len(waiting) > 0 {
				env.Log.Warn("these options come into force with the next restart", "options", waiting)
			}
			use(next)
			select {
			case reload <- struct{}{}:
			default: // one is waiting already
			}
		}
	}()
	defer func() { signal.Stop(hup); close(hup) }()
	err = run(ctx, env)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}
