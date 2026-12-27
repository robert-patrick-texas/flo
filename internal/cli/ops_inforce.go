package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/setup"
)

// change is what the services must do for the options that were saved.
type change struct {
	sockets bool     // they open again, for other addresses or another buffer
	restart []string // the options that need a restart. Empty: a reload is enough
}

func (c change) action() string {
	if c.sockets || len(c.restart) > 0 {
		return "restart"
	}
	return "reload"
}

func (c change) question() string {
	switch {
	case c.sockets:
		return "Saved. Restart the services now? Flows that arrive in the next second or two are lost: they go to other addresses, or to a new buffer."
	case len(c.restart) > 0:
		return "Saved. A restart is needed for " + strings.Join(c.restart, ", ") + ". Restart the services now? No flow is lost."
	}
	return "Saved. Tell the services now? Nothing stops."
}

// later says how to put it in force after a no.
func (c change) later() string {
	text := "Saved, and not in force yet. To put it in force: "
	if c.sockets || slices.Contains(c.restart, "time.zone") { // only flo opens them, and gives the nightly updates their time
		text += "sudo flo setup --yes, and then "
	}
	return text + "sudo systemctl " + c.action() + " flod flo-api flo-worker"
}

// putInForce tells the services, when the person says yes. old is nil when it could not be read.
func (a *App) putInForce(c *cobra.Command, old *config.Config) error {
	ctx, h := c.Context(), a.host()
	now, err := a.Config()
	if err != nil {
		return err
	}
	a.warn(now)
	if ready, err := h.Ready(); err != nil || !ready {
		return errors.Join(err, a.Say("Saved. sudo flo setup puts it in force: it has not run on this server yet."))
	}
	if err := h.Folders(ctx, now); err != nil {
		return fmt.Errorf("saved, and not in force: %w", err)
	}
	var do change
	if do.restart, err = a.restartFor(ctx, h, old); err != nil {
		return err
	}
	if do.sockets, err = h.SocketsDiffer(now); err != nil {
		return err
	}
	if err := h.SetWaiting(do.restart); err != nil { // until the services have them, whatever the answer is
		return err
	}
	if !a.confirm(ctx, do.question()) {
		return a.Say(do.later())
	}
	if err := tell(ctx, h, now, do); err != nil {
		return err
	}
	return a.Say("Saved, and in force.")
}

// restartFor gives the options that need a restart: of this change, and of an earlier one that a service still does not have.
func (a *App) restartFor(ctx context.Context, h *setup.Host, old *config.Config) ([]string, error) {
	options := []string{"all options, because the settings before had a mistake"}
	if old != nil {
		now, err := a.Config() // Keep changes it
		if err != nil {
			return nil, err
		}
		options = now.Keep(old)
	}
	earlier, err := h.Waiting(ctx)
	for _, o := range earlier {
		if !slices.Contains(options, o) {
			options = append(options, o)
		}
	}
	return options, err
}

func tell(ctx context.Context, h *setup.Host, now *config.Config, do change) error {
	units := slices.Clone(setup.Services)
	if do.sockets {
		if _, err := h.OpenSockets(ctx, now); err != nil {
			return fmt.Errorf("saved, and not in force: %w", err)
		}
		units = slices.DeleteFunc(units, func(u string) bool { return u == "flod.service" }) // it has started with them
	}
	for _, unit := range units {
		if !h.Active(ctx, unit) && (do.action() == "reload" || !h.Runs(ctx, unit)) {
			continue // it reads the options when it starts
		}
		if _, err := h.Run(ctx, "systemctl", do.action(), unit); err != nil {
			return fmt.Errorf("saved, but %s does not take it: journalctl -u %s says why: %w", unit, strings.TrimSuffix(unit, ".service"), err)
		}
	}
	if err := h.Nights(ctx, now); err != nil {
		return fmt.Errorf("saved, but the nightly updates keep their old time. sudo flo setup gives them the new one: %w", err)
	}
	return h.SetWaiting(nil)
}
