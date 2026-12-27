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
	state string
	run   string // each start has an ID of its own
}

// up says whether it runs now.
func (u unit) up() bool { return u.state == "active" || u.state == "reloading" }

// wanted says whether systemd keeps it running. A service that ends again and again is "activating" most of the time: it
// waits for its next start.
func (u unit) wanted() bool { return u.up() || u.state == "activating" }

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
		found[values["Id"]] = unit{values["ActiveState"], values["InvocationID"]}
	}
	return found, nil
}

func wanted(found map[string]unit) []string {
	return slices.DeleteFunc(slices.Clone(units), func(name string) bool { return !found[name].wanted() })
}

// excuse passes the fault of a unit on, or only remarks it when the unit had one before the change too.
func (u *Updater) excuse(state State, name string, fault error) error {
	if fault == nil || !slices.Contains(state.Faulty, name) {
		return fault
	}
	u.remark(fmt.Sprintf("It was so before too: %v", fault))
	return nil
}

// startAgain starts each unit of state.Running that does not run, and restarts a service that is still the run of before.
// The package restarts what it finds running, so mostly there is little to do.
func (u *Updater) startAgain(ctx context.Context, state State, before map[string]unit) error {
	now, err := u.units(ctx)
	if err != nil {
		return err
	}
	if slices.Contains(state.Running, socket) && !now[socket].up() {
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
	for _, name := range state.Running {
		do := ""
		switch {
		case name == socket:
		case !now[name].up():
			do = "start"
		case now[name].run == before[name].run:
			do = "restart"
		}
		if do == "" {
			continue
		}
		if _, err := u.systemctl(ctx, do, name); err != nil {
			failed = append(failed, u.excuse(state, name, fmt.Errorf("%s does not start: journalctl -u %[1]s says why: %w", name, err)))
		}
	}
	return errors.Join(failed...)
}

// steady says whether each unit of state.Running runs, and goes on running.
func (u *Updater) steady(ctx context.Context, state State) error {
	faults, err := u.faults(ctx, state.Running)
	if err != nil {
		return err
	}
	var failed []error
	for _, name := range state.Running {
		failed = append(failed, u.excuse(state, name, faults[name]))
	}
	return errors.Join(failed...)
}

// faults waits for update.settle and gives what is wrong with each unit that did not run all that time.
func (u *Updater) faults(ctx context.Context, running []string) (map[string]error, error) {
	first, err := u.units(ctx)
	if err != nil {
		return nil, err
	}
	settle := u.Config.Duration("update.settle")
	u.Say(fmt.Sprintf("Looking at the services for %s.", settle))
	select {
	case <-time.After(settle):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	last, err := u.units(ctx)
	if err != nil {
		return nil, err
	}
	found := map[string]error{}
	for _, name := range running {
		if !last[name].up() {
			found[name] = fmt.Errorf("%s does not run: journalctl -u %[1]s says why", name)
		} else if name != socket && last[name].run != first[name].run {
			found[name] = fmt.Errorf("%s ended and began again within %s: journalctl -u %[1]s says why", name, settle)
		}
	}
	return found, nil
}

// The codes of flo check health. Every other end of it gives no answer.
const (
	healthGood = iota
	healthWarning
	healthCritical
	healthUnknown
)

// healthText is for a person, and empty when there is nothing to say.
var healthText = map[int]string{
	healthWarning:  "The health has a warning: flo check health says why.",
	healthCritical: "The health is critical: flo check health says why.",
	healthUnknown:  "The health is not known: flo check health gives no answer.",
}

// health asks the installed version.
func (u *Updater) health(ctx context.Context) int {
	_, err := u.Run(ctx, Command{Args: []string{u.Program, "check", "health", "--config", u.ConfigFolder}, Limit: 5 * time.Minute})
	if code := exitCode(err); code >= healthGood && code <= healthCritical {
		return code
	}
	return healthUnknown
}

// healthy compares the health with that from before. A warning is no reason to go back, and neither is what was so before.
func (u *Updater) healthy(ctx context.Context, before int) error {
	now := u.health(ctx)
	if now >= healthCritical && now != before {
		return errors.New("the new version runs, but: " + healthText[now])
	}
	u.remarkHealth(now, before)
	return nil
}

func (u *Updater) remarkHealth(now, before int) {
	if now == healthGood {
		return
	}
	says := healthText[now]
	if now == before {
		says += " It was so before too."
	}
	u.remark(says)
}
