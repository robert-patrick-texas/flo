package update

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// The units of flo. The socket keeps what arrives while flod restarts, so an update never restarts it.
const (
	socket    = "flo-listen.socket"
	collector = "flod.service"
)

// settling are the services that use the settings database. They stop for an update: so nobody changes a setting between
// the backup and the new version, and no old program meets a new table.
var settling = []string{"flo-api.service", "flo-worker.service"}

var units = append([]string{socket, collector}, settling...)

// unit is what systemd says of one.
type unit struct {
	up  bool
	run string // each start has an ID of its own
}

func (u *Updater) systemctl(ctx context.Context, args ...string) (string, error) {
	return u.Run(ctx, Command{Args: append([]string{"systemctl"}, args...), Limit: 6 * time.Minute}) // a start of flod may take 5
}

func (u *Updater) units(ctx context.Context) (map[string]unit, error) {
	said, err := u.systemctl(ctx, append([]string{"show", "--property=Id,ActiveState,InvocationID"}, units...)...)
	if err != nil {
		return nil, fmt.Errorf("systemd does not say which services run: %w", err)
	}
	found := map[string]unit{}
	for block := range strings.SplitSeq(strings.TrimSpace(said), "\n\n") {
		values := map[string]string{}
		for line := range strings.Lines(block) {
			key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
			values[key] = value
		}
		state := values["ActiveState"]
		found[values["Id"]] = unit{state == "active" || state == "reloading", values["InvocationID"]}
	}
	return found, nil
}

func up(found map[string]unit) []string {
	return slices.DeleteFunc(slices.Clone(units), func(name string) bool { return !found[name].up })
}

// startAgain starts each unit of a list that does not run, and restarts a service that is still the run of before. The
// package restarts what it finds running, so mostly there is little to do.
func (u *Updater) startAgain(ctx context.Context, running []string, before map[string]unit) error {
	now, err := u.units(ctx)
	if err != nil {
		return err
	}
	if slices.Contains(running, socket) && !now[socket].up {
		// systemd cannot open the socket again while flod has it.
		if _, err := u.systemctl(ctx, "stop", collector); err != nil {
			return err
		}
		if _, err := u.systemctl(ctx, "start", socket); err != nil {
			return err
		}
		now[collector] = unit{}
	}
	var failed []error
	for _, name := range running {
		do := ""
		switch {
		case name == socket:
		case !now[name].up:
			do = "start"
		case now[name].run == before[name].run:
			do = "restart"
		}
		if do == "" {
			continue
		}
		if _, err := u.systemctl(ctx, do, name); err != nil {
			failed = append(failed, fmt.Errorf("%s does not start: journalctl -u %[1]s says why: %w", name, err))
		}
	}
	return errors.Join(failed...)
}

// steady waits for update.settle and then says whether each unit has run all that time.
func (u *Updater) steady(ctx context.Context, running []string) error {
	first, err := u.units(ctx)
	if err != nil {
		return err
	}
	select {
	case <-time.After(u.Config.Duration("update.settle")):
	case <-ctx.Done():
		return ctx.Err()
	}
	last, err := u.units(ctx)
	if err != nil {
		return err
	}
	for _, name := range running {
		if !last[name].up {
			return fmt.Errorf("%s does not run: journalctl -u %[1]s says why", name)
		}
		if name != socket && last[name].run != first[name].run {
			return fmt.Errorf("%s ended and began again within %s: journalctl -u %[1]s says why", name, u.Config.Duration("update.settle"))
		}
	}
	return nil
}
