package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/demo"
	"github.com/robert-patrick-texas/flo/internal/setup"
)

func init() { register(groupServer, newDemo) }

func newDemo(a *App) *cobra.Command {
	var yes bool
	c := &cobra.Command{
		Use:   "demo",
		Short: "Show a made-up network with ten days of traffic",
		Long: "Fills two databases of their own with a made-up network, and shows it on every page. Each page says that it is the demo, and new\n" +
			"traffic comes each minute. Your own network stays as it is, and its flows are stored all the time.\n\n" +
			"The first time takes some minutes and 3 GB of disk, of which 1 GB stays in use.",
		Example: "  sudo flo demo\n  sudo flo demo off", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if err := a.root("flo demo"); err != nil {
				return err
			}
			if err := a.canAsk(yes, ""); err != nil {
				return err
			}
			if err := a.agree(c.Context(), yes, "Everybody who uses flo then sees the made-up network, until you run flo demo off. Go on?"); err != nil {
				return err
			}
			return a.demo(c.Context())
		},
	}
	yesFlag(c, &yes)
	c.AddCommand(demoOff(a), demoRemove(a), demoFill(a))
	return c
}

// showDemo switches the pages. shown is true for the demo.
func (a *App) showDemo(ctx context.Context, shown bool) error {
	return send(ctx, a, http.MethodPut, "/demo", apitypes.DemoSwitch{Enabled: shown})
}

// demo shows the made-up network, and makes it first when it is not there or another version of flo made it.
func (a *App) demo(ctx context.Context) error {
	err := a.showDemo(ctx, true)
	p, refused := errors.AsType[apitypes.Problem](err)
	if err != nil && !(refused && p.Status == http.StatusUnprocessableEntity) {
		return err
	}
	if err != nil {
		if err := a.showDemo(ctx, false); err != nil { // nobody looks at what is only half there
			return err
		}
		if err := a.fillDemo(ctx, a.host()); err != nil {
			return err
		}
		if err := a.showDemo(ctx, true); err != nil {
			return err
		}
	}
	if err := a.Say("Every page shows the demo network now. To show your own again: sudo flo demo off"); err != nil {
		return err
	}
	place, err := a.demoPlace()
	if err != nil {
		return err
	}
	return demo.Room(ctx, place) // without space it stands still
}

// fillDemo makes the settings database, as its owner may not, and lets the user flo-worker do the rest.
func (a *App) fillDemo(ctx context.Context, h *setup.Host) error {
	unlock, err := a.holdDemo()
	if err != nil {
		return err
	}
	defer unlock()
	if !signal.Ignored(syscall.SIGHUP) { // the terminal goes away. nohup ignores that
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(ctx, syscall.SIGHUP)
		defer stop()
	}
	for _, sql := range []string{dropDemo, setup.NewDatabase(demo.Database)} {
		if _, err := h.SQL(ctx, "postgres", sql); err != nil {
			return fmt.Errorf("the settings database of the demo cannot be made: %w", err)
		}
	}
	if a.asWorker(ctx, h, "demo", "fill") == nil {
		return nil
	}
	// It clears the disk itself, but not when a signal ended it at once.
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer stop()
	return errors.Join(ExitError{ExitFailed, errors.New("the demo network is not there: the lines above say why")}, a.clearDemo(ctx, h))
}

// holdDemo comes before each command that drops something: one at a time may make or remove the demo, and none when demoPlace refuses.
// The lock is on the folder of the options, and goes with the program.
func (a *App) holdDemo() (unlock func(), err error) {
	if _, err := a.demoPlace(); err != nil {
		return nil, err
	}
	f, err := os.Open(a.ConfigDir)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close() // it was never used
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.New("another flo demo makes or removes the demo network at this moment: wait until it is done")
		}
		return nil, err
	}
	return func() { _ = f.Close() }, nil // closing gives the lock back
}

// demoPlace says where the demo lives. It refuses options that name the demo and the real network alike.
func (a *App) demoPlace() (demo.Place, error) {
	options, err := a.Config()
	if err != nil {
		return demo.Place{}, err
	}
	return demo.PlaceOf(options, false)
}

const dropDemo = "DROP DATABASE IF EXISTS " + demo.Database + " WITH (FORCE)"

// asWorker runs this program as the user flo-worker, who may write to both databases. What it says goes to the person at once.
func (a *App) asWorker(ctx context.Context, h *setup.Host, args ...string) error {
	program, err := os.Executable()
	if err != nil {
		return err
	}
	c := exec.CommandContext(ctx, "runuser", append([]string{"-u", "flo-worker", "--", program, "--config", a.ConfigDir}, args...)...)
	c.Env, c.Dir = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/", "LC_ALL=C.UTF-8"}, "/"
	c.Stdout, c.Stderr = a.Err, a.Err
	c.Cancel = func() error { return c.Process.Signal(syscall.SIGTERM) } // runuser passes it on. A killed one would leave the program behind
	return h.Do(ctx, c)
}

func demoOff(a *App) *cobra.Command {
	return &cobra.Command{Use: "off", Short: "Show your own network again", Long: "Shows your own network again. The demo stays on the disk, so flo demo shows it at once.", Example: "  sudo flo demo off", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if err := a.showDemo(c.Context(), false); err != nil {
				return err
			}
			return a.Say("Every page shows your own network again.")
		}}
}

func demoRemove(a *App) *cobra.Command {
	return &cobra.Command{Use: "remove", Short: "Remove the demo network from the disk", Long: "Shows your own network again, and removes both databases of the demo.", Example: "  sudo flo demo remove", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if err := a.root("flo demo remove"); err != nil {
				return err
			}
			if err := a.showDemo(c.Context(), false); err != nil {
				return err
			}
			if err := a.dropDemo(c.Context(), a.host()); err != nil {
				return err
			}
			return a.Say("The demo network is gone.")
		}}
}

func (a *App) dropDemo(ctx context.Context, h *setup.Host) error {
	unlock, err := a.holdDemo()
	if err != nil {
		return err
	}
	defer unlock()
	return a.clearDemo(ctx, h)
}

func (a *App) clearDemo(ctx context.Context, h *setup.Host) error {
	if err := a.asWorker(ctx, h, "demo", "fill", "--clear"); err != nil {
		return ExitError{ExitFailed, errors.New("a part of the demo network is still on the disk: the lines above say why. To remove it: sudo flo demo remove")}
	}
	_, err := h.SQL(ctx, "postgres", dropDemo)
	return err
}

// demoFill does the part that needs the databases. flo starts it as the user flo-worker.
func demoFill(a *App) *cobra.Command {
	var clearOnly bool
	c := &cobra.Command{Use: "fill", Hidden: true, Short: "For flo itself: fill the databases of the demo", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			p, err := a.demoPlace()
			if err != nil {
				return err
			}
			if clearOnly {
				return demo.Clear(c.Context(), p)
			}
			return demo.Fill(c.Context(), p, demo.Usual(func(line string) { fmt.Fprintln(a.Err, "  "+line) }))
		}}
	c.Flags().BoolVar(&clearOnly, "clear", false, "only remove what is there")
	return c
}
