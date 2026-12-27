package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// install asks, and then changes the server.
func (u *Updater) install(ctx context.Context, q Request, r release, files Files, all []release, state State) (Outcome, error) {
	question := fmt.Sprintf("Install flo %s in place of %s? The web pages are away for about a minute. Flows are received all the time.", r.Version, u.Current)
	back, noBack := u.kept(ctx, u.Current, all)
	if noBack != nil {
		noBack = fmt.Errorf("there is no package of %s for the way back: %w", u.Current, noBack)
		if q.Unattended {
			return u.outcome(Refused, r, noBack.Error()), nil
		}
		question = "If the update fails, flo cannot go back by itself: " + noBack.Error() + "\n" + question
	}
	if ok, err := u.Confirm(question); err != nil || !ok {
		return u.outcome(Cancelled, r, "nothing was changed"), err
	}
	ctx = context.WithoutCancel(ctx) // half an update is worse than a late end
	sick := u.critical(ctx)
	before, err := u.units(ctx)
	if err != nil {
		return u.outcome(Refused, r, err.Error()), nil
	}
	state = State{Failed: state.Failed, From: u.Current.String(), To: r.Version.String(), Running: up(before), Message: "the update did not end", Unfinished: noBack == nil}
	if err := u.hold(ctx, &state, beforeUpdate, r.Version); err != nil {
		return Outcome{}, fmt.Errorf("nothing was changed: %w", err)
	}
	u.Say(fmt.Sprintf("Installing %s.", r.Version))
	failure := u.replace(ctx, r.Version, files, state.Running, before)
	if failure == nil && !sick && u.critical(ctx) {
		failure = errors.New("the new version runs and is not healthy: flo check health says why")
	}
	if failure == nil {
		return u.done(ctx, r, state)
	}
	u.Say(fmt.Sprintf("The update failed: %v", failure))
	state.Failed = with(state.Failed, r.Version)
	out := u.outcome(Failed, r, fmt.Sprintf("the update to %s failed: %v", r.Version, failure))
	if noBack != nil {
		out.Message += fmt.Sprintf("\nWhat is installed now stays, because %v", noBack)
		state.Result, state.Message = out.Status, out.Message
		return out, errors.Join(u.startAgain(ctx, state.Running, nil), u.save(state))
	}
	u.Say(fmt.Sprintf("Going back to %s.", u.Current))
	lost, err := u.goBack(ctx, state, back)
	return u.wentBack(out, state, lost, u.Current, err)
}

// hold stops what uses the settings database, makes the backup, and writes down what began.
func (u *Updater) hold(ctx context.Context, state *State, kind string, to Version) error {
	_, err := u.systemctl(ctx, append([]string{"stop"}, settling...)...)
	var folder string
	if err == nil {
		folder, err = u.backup(ctx, kind, to)
	}
	if err == nil {
		if state.Backup == "" {
			state.Backup = folder
		}
		err = u.save(*state)
	}
	if err != nil {
		return errors.Join(err, u.startAgain(ctx, state.Running, nil))
	}
	return nil
}

// replace installs a package and brings the databases and the services to its version.
func (u *Updater) replace(ctx context.Context, v Version, files Files, running []string, before map[string]unit) error {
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
	if err := u.startAgain(ctx, running, before); err != nil {
		return err
	}
	return u.steady(ctx, running)
}

func (u *Updater) apt(ctx context.Context, file string) error {
	// It waits when the nightly updates have apt. --reinstall is for a way back that stopped after this step.
	_, err := u.Run(ctx, Command{Args: []string{"apt-get", "install", "--yes", "--reinstall", "--allow-downgrades", "-o", "DPkg::Lock::Timeout=600", "-o", "Dpkg::Use-Pty=0", file}, Limit: 30 * time.Minute})
	return err
}

// asWorker runs a hidden command of the installed flo as flo-worker, which may change both databases.
func (u *Updater) asWorker(ctx context.Context, command string, limit time.Duration) error {
	_, err := u.Run(ctx, Command{Args: []string{"runuser", "-u", "flo-worker", "--", u.Program, "self-update", command, "--config", u.ConfigFolder}, Limit: limit})
	return err
}

// critical asks the installed version for its health. Only the code of "critical" counts: a warning is no reason to go back.
func (u *Updater) critical(ctx context.Context) bool {
	_, err := u.Run(ctx, Command{Args: []string{u.Program, "check", "health", "--config", u.ConfigFolder}, Limit: 5 * time.Minute})
	return exitCode(err) == 2
}

func (u *Updater) done(ctx context.Context, r release, state State) (Outcome, error) {
	out := u.outcome(Updated, r, fmt.Sprintf("flo %s runs. Before it was %s. To go back: sudo flo self-update --rollback", r.Version, u.Current))
	state.Result, state.Message, state.Unfinished, state.Failed = out.Status, out.Message, false, without(state.Failed, r.Version)
	if err := u.save(state); err != nil {
		return out, err
	}
	out.NewOptions = u.newOptions(ctx)
	return out, errors.Join(u.prunePackages(r.Version), u.pruneBackups())
}

// newOptions asks the new version which options came since the old one. Without an answer the update is done all the same.
func (u *Updater) newOptions(ctx context.Context) []string {
	list := []string{}
	said, err := u.Run(ctx, Command{Args: []string{u.Program, "config", "new-options", "--since", u.Current.String(), "--output", "jsonl"}, Limit: time.Minute})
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

// Rollback goes back to the version before the last update, with its settings. It also ends an update that did not end.
func (u *Updater) Rollback(ctx context.Context) (Outcome, error) {
	state, unlock, err := u.begin()
	if err != nil {
		return Outcome{}, err
	}
	defer unlock()
	if u.database, err = openDatabase(u.Config.Text("postgres.connection"), u.Run); err != nil {
		return Outcome{}, err
	}
	began := state.Unfinished
	if !began {
		state = State{Failed: state.Failed}
		if state.Backup, _, err = u.lastUpdateTo(u.Current); err != nil {
			return Outcome{}, err
		}
	}
	a, err := readAbout(state.Backup)
	if err != nil {
		return Outcome{}, fmt.Errorf("the backup cannot be read: %w", err)
	}
	to, err := ParseVersion(a.From)
	if err != nil {
		return Outcome{}, err
	}
	back, err := u.kept(ctx, to, nil)
	if err != nil {
		return Outcome{}, fmt.Errorf("there is no package of %s to go back to: %w", to, err)
	}
	r := release{Version: to}
	if ok, err := u.Confirm(u.askBack(ctx, a, to, began)); err != nil || !ok {
		return u.outcome(Cancelled, r, "nothing was changed"), err
	}
	ctx = context.WithoutCancel(ctx)
	if !began {
		before, err := u.units(ctx)
		if err != nil {
			return u.outcome(Refused, r, err.Error()), nil
		}
		state.From, state.To, state.Running, state.Message = u.Current.String(), to.String(), up(before), "the way back did not end"
		state.Unfinished = true
		if err := u.hold(ctx, &state, beforeRollback, to); err != nil {
			return Outcome{}, fmt.Errorf("nothing was changed: %w", err)
		}
	}
	lost, err := u.goBack(ctx, state, back)
	return u.wentBack(u.outcome(RolledBack, r, ""), state, lost, to, err)
}

func (u *Updater) askBack(ctx context.Context, a about, to Version, began bool) string {
	question := fmt.Sprintf("Go back from flo %s to %s, with the settings of %s?", u.Current, to, a.At.In(u.Config.Zone()).Format("2006-01-02 15:04 MST"))
	if began {
		question = "The last update did not end. " + question
	}
	lost, err := u.database.changes(ctx, a.At)
	switch {
	case err != nil:
		return fmt.Sprintf("flo cannot say which changes since then go: %v\n%s", err, question)
	case len(lost) == 0:
		return "Nobody has changed the settings since then.\n" + question
	}
	return fmt.Sprintf("These changes of the settings since then go:\n  %s\n%s", strings.Join(lost, "\n  "), question)
}

// goBack puts the settings of the backup and the package back. Each step runs also when one before it failed: the old
// collector must receive flows in any case. It gives the changes that are gone.
func (u *Updater) goBack(ctx context.Context, state State, back Files) (lost []string, err error) {
	a, err := readAbout(state.Backup)
	if err != nil {
		return nil, err
	}
	before, err := u.units(ctx)
	if err != nil {
		return nil, err
	}
	var failed []error
	step := func(err error) bool {
		if err != nil {
			u.Say(err.Error())
			failed = append(failed, err)
		}
		return err == nil
	}
	_, err = u.systemctl(ctx, append([]string{"stop"}, settling...)...)
	step(err)
	// After a loss of power apt refuses all work until dpkg has ended its own. That can run the script of the newer package, so
	// it goes before the older settings come back. When it fails, apt says why.
	_, _ = u.Run(ctx, Command{Args: []string{"dpkg", "--configure", "-a"}, Limit: 30 * time.Minute})
	if lost, err = u.database.changes(ctx, a.At); err != nil {
		u.Say(fmt.Sprintf("Which changes of the settings are gone cannot be told: %v", err))
	}
	// The collector first: the old flod starts with the package, on the old settings, and needs no database.
	step(putBack(state.Backup, a))
	step(u.apt(ctx, back.Package))
	running := state.Running
	if step(u.database.restore(ctx, filepath.Join(state.Backup, dumpFile))) {
		step(u.asWorker(ctx, "upgrade-database", databaseLimit)) // when the package did not go back
		// The numbers are right already. This also takes in what stored flows and the published settings know.
		if err := u.asWorker(ctx, "raise-numbers", 2*time.Minute); err != nil {
			u.Say(fmt.Sprintf("The flow database was not asked for its numbers. The newer settings database had them all, so nothing is wrong: %v", err))
		}
	} else { // the older flo-api does not know the newer database
		running = slices.DeleteFunc(slices.Clone(running), func(name string) bool { return slices.Contains(settling, name) })
	}
	step(u.startAgain(ctx, running, before))
	step(u.steady(ctx, running))
	if len(lost) > 0 {
		step(model.WriteFile(filepath.Join(state.Backup, lostFile), []byte(strings.Join(lost, "\n")+"\n"), 0o600))
	}
	return lost, errors.Join(failed...)
}

// wentBack writes down how a way back ended.
func (u *Updater) wentBack(out Outcome, state State, lost []string, to Version, err error) (Outcome, error) {
	message := fmt.Sprintf("flo %s runs again, with the settings from before the update.", to)
	if len(lost) > 0 {
		message += fmt.Sprintf("\nWhat people changed since then is gone. The list: %s", filepath.Join(state.Backup, lostFile))
		out.Lost = lost
	}
	if err != nil {
		out.Status = Failed
		message = fmt.Sprintf("flo could not go back to %s: %v\nCorrect that, and then run: flo self-update --rollback", to, err)
	}
	if out.Message != "" {
		out.Message += "\n"
	}
	out.Message += message
	state.Result, state.Message, state.Unfinished = out.Status, out.Message, err != nil
	if err := u.save(state); err != nil {
		return out, err
	}
	if state.Unfinished {
		return out, nil
	}
	return out, u.pruneBackups()
}

// Root says whether the command runs as root: it changes the server.
func Root() bool { return os.Geteuid() == 0 }
