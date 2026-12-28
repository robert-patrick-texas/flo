package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/format"
)

// install asks, and then changes the server.
func (u *Updater) install(ctx context.Context, q Request, r release, files Files, all []release, state State) (Outcome, error) {
	question := fmt.Sprintf("Install flo %s in place of %s? The web pages are away for about a minute. Flows are received all the time.", r.Version, u.Current)
	back, noBack := u.kept(ctx, u.Current, all)
	if noBack != nil {
		noBack = fmt.Errorf("there is no package of %s for the way back: %w", u.Current, noBack)
		if q.Unattended || q.Yes {
			return u.outcome(Refused, r, noBack.Error()+"\nFirst give flo that package: "+bring(u.Current.String())), nil
		}
		question = "If the update fails, flo cannot go back by itself: " + noBack.Error() + "\nTo have a way back, say no, and first give flo that package: " + bring(u.Current.String()) + "\n" + question
	}
	if r.Version.Compare(u.Current) < 0 {
		warning := fmt.Sprintf("flo %s is older than %s, and may not know its settings. Then flo-api does not start, or flod accepts no router and flows are lost.", r.Version, u.Current)
		u.remark(warning + " Look at flo check health.")
		question = warning + "\n" + question
	}
	if ok, err := u.Confirm(question); err != nil || !ok {
		return u.outcome(Cancelled, r, "nothing was changed"), err
	}
	ctx = context.WithoutCancel(ctx) // half an update is worse than a late end
	state, before, err := u.look(ctx, State{Failed: state.Failed, From: u.Current.String(), To: r.Version.String(), Message: "the update did not end"})
	if err != nil {
		return u.outcome(Refused, r, err.Error()), nil
	}
	if err := u.hold(ctx, &state, beforeUpdate, r.Version); err != nil {
		return Outcome{}, fmt.Errorf("nothing was changed: %w", err)
	}
	u.Say(fmt.Sprintf("Installing %s.", r.Version))
	failure := u.replace(ctx, r.Version, files, state, before)
	if failure == nil {
		return u.done(ctx, r, state, noBack)
	}
	if noBack != nil {
		return u.stays(ctx, r, state, failure, noBack)
	}
	out, state := u.failed(r, state, failure)
	u.Say(fmt.Sprintf("Going back to %s.", u.Current))
	lost, err := u.goBack(ctx, state, back)
	return u.wentBack(out, state, lost, u.Current, err)
}

// look writes down how the server is before a change: which units run, which of them have a fault, and the health.
func (u *Updater) look(ctx context.Context, state State) (State, map[string]unit, error) {
	before, err := u.units(ctx)
	if err != nil {
		return state, nil, err
	}
	state.Running = wanted(before)
	faults, err := u.faults(ctx, state.Running)
	for _, name := range state.Running {
		if faults[name] != nil {
			state.Faulty = append(state.Faulty, name)
		}
	}
	state.Health = u.health(ctx)
	return state, before, err
}

// hold stops what uses the settings database and makes the backup. What to start again is written down before the stop, so
// that also a kill in the middle leaves a way out.
func (u *Updater) hold(ctx context.Context, state *State, kind string, to Version) error {
	state.Unfinished = true
	if err := u.save(*state); err != nil {
		return err
	}
	_, err := u.systemctl(ctx, append([]string{"stop"}, settling...)...)
	var folder string
	if err == nil {
		folder, err = u.backup(ctx, kind, to)
	}
	if err == nil {
		if kind == beforeUpdate {
			state.Backup = folder
		} else {
			state.Newer = folder
		}
		err = u.save(*state)
	}
	if err == nil {
		return nil
	}
	down := u.startAgain(ctx, *state, nil)
	state.Result, state.Message, state.Unfinished = Failed, fmt.Sprintf("nothing was changed: %v", err), down != nil
	return errors.Join(err, down, u.save(*state))
}

// replace installs a package, brings the databases and the services to its version, and looks at the health.
func (u *Updater) replace(ctx context.Context, v Version, files Files, state State, before map[string]unit) error {
	if err := u.apt(ctx, files.Package); err != nil {
		return err
	}
	said, err := u.Run(ctx, Command{Args: []string{u.Program, "--version"}, Limit: time.Minute})
	if err != nil {
		return err
	}
	if words := strings.Fields(said); len(words) < 2 || words[1] != v.String() {
		return fmt.Errorf("the package of %s holds another version: %s", v, strings.TrimSpace(said))
	}
	if _, err := u.Run(ctx, Command{Args: []string{u.Program, "config", "validate", "--config", u.ConfigFolder}, Limit: time.Minute}); err != nil {
		return fmt.Errorf("version %s refuses the settings: %w", v, err)
	}
	if err := u.asWorker(ctx, "upgrade-database", databaseLimit); err != nil {
		return err
	}
	if err := u.startAgain(ctx, state, before); err != nil {
		return err
	}
	if err := u.steady(ctx, state); err != nil {
		return err
	}
	return u.healthy(ctx, state.Health)
}

// keepEdits is for a file of the package that an admin has edited: the edit stays. Without it dpkg asks, nobody answers,
// and the package stays half installed.
var keepEdits = []string{"--force-confdef", "--force-confold"}

func (u *Updater) apt(ctx context.Context, file string) error {
	// It waits when the nightly updates have apt. --reinstall is for a way back that stopped after this step.
	args := []string{"apt-get", "install", "--yes", "--reinstall", "--allow-downgrades", "-o", fmt.Sprintf("DPkg::Lock::Timeout=%.0f", u.lockWait.Seconds()), "-o", "Dpkg::Use-Pty=0"}
	for _, option := range keepEdits {
		args = append(args, "-o", "Dpkg::Options::="+option)
	}
	_, err := u.Run(ctx, Command{Args: append(args, file), Limit: 30 * time.Minute})
	return err
}

// endWork ends what dpkg has begun: after a loss of power apt refuses all work until then. apt waits for another program that
// installs, and dpkg gives up at once: so flo asks it again. A dpkg that was killed can also keep its lock while a slow disk
// writes. When the work does not end, the reason is said here, because apt then says only that there is work.
func (u *Updater) endWork(ctx context.Context) {
	for end, told := time.Now().Add(u.lockWait), false; ; time.Sleep(200 * time.Millisecond) {
		_, err := u.Run(ctx, Command{Args: append(append([]string{"dpkg"}, keepEdits...), "--configure", "-a"), Limit: 30 * time.Minute})
		if err == nil {
			return
		}
		if !strings.Contains(err.Error(), "lock was locked by") || time.Now().After(end) {
			u.Say(fmt.Sprintf("dpkg does not end the work that it has begun: %v", err))
			return
		}
		if !told {
			u.Say(fmt.Sprintf("Another program installs something now. Waiting for it, %s at most.", format.Plural(int(u.lockWait.Minutes()), "minute")))
			told = true
		}
	}
}

// asWorker runs a hidden command of the installed flo as flo-worker, which may change both databases.
func (u *Updater) asWorker(ctx context.Context, command string, limit time.Duration) error {
	_, err := u.Run(ctx, Command{Args: []string{"runuser", "-u", "flo-worker", "--", u.Program, "self-update", command, "--config", u.ConfigFolder}, Limit: limit})
	return err
}

// remark keeps something that the person must know, although it did not stop the work. It stands in the result.
func (u *Updater) remark(text string) { u.remarks = with(u.remarks, text) }

// failed writes down that the new version does not work.
func (u *Updater) failed(r release, state State, why error) (Outcome, State) {
	u.Say(fmt.Sprintf("The update failed: %v", why))
	u.remarks = nil // they are of the version that goes
	state.Failed = with(state.Failed, r.Version.String())
	return u.outcome(Failed, r, fmt.Sprintf("the update to %s failed: %v", r.Version, why)), state
}

// stays ends an update that failed and has no way back.
func (u *Updater) stays(ctx context.Context, r release, state State, why, noBack error) (Outcome, error) {
	out, state := u.failed(r, state, why)
	down := u.startAgain(ctx, state, nil)
	out.Message += fmt.Sprintf("\nWhat is installed now stays, because %v\nCorrect the fault, and then install it again: flo self-update --version %s, or with --file\nOr go back. First give flo the package: %s\nThen: sudo flo self-update --rollback", noBack, r.Version, bring(state.From))
	state.Result, state.Message, state.Unfinished = out.Status, out.Message, false
	return out, errors.Join(down, u.save(state))
}

func (u *Updater) done(ctx context.Context, r release, state State, noBack error) (Outcome, error) {
	from, err := ParseVersion(state.From) // after a stop the installed version can be the new one already
	if err != nil {
		return Outcome{}, err
	}
	state.Failed = without(state.Failed, r.Version)
	first := ""
	if noBack != nil {
		first = bring(state.From) + ", and then "
	}
	message := []string{fmt.Sprintf("flo %s runs. Before it was %s. To go back: %ssudo flo self-update --rollback", r.Version, from, first)}
	if r.Version.Compare(from) < 0 {
		state.Failed = with(state.Failed, from.String())
		message = append(message, notAgain(from))
	}
	out := u.outcome(Updated, r, strings.Join(append(message, u.remarks...), "\n"))
	out.From = state.From
	state.Result, state.Message, state.Unfinished = out.Status, out.Message, false
	if err := u.save(state); err != nil {
		return out, err
	}
	out.NewOptions = u.newOptions(ctx, from)
	return out, errors.Join(u.prunePackages(r.Version, from), u.pruneBackups())
}

// notAgain says what the timer makes of a version that a person has left.
func notAgain(v Version) string {
	return fmt.Sprintf("The daily timer does not install %s again. It takes the next release: update.hold_version stops that.", v)
}

// newOptions asks the new version which options came since the old one. Without an answer the update is done all the same.
func (u *Updater) newOptions(ctx context.Context, since Version) []string {
	list := []string{}
	said, err := u.Run(ctx, Command{Args: []string{u.Program, "config", "new-options", "--since", since.String(), "--output", "jsonl"}, Limit: time.Minute})
	if err != nil {
		return list
	}
	for line := range strings.Lines(said) {
		var o struct{ Option, Default, Meaning string }
		if json.Unmarshal([]byte(line), &o) == nil {
			list = append(list, fmt.Sprintf("%s = %s  %s", o.Option, o.Default, o.Meaning))
		}
	}
	return list
}
