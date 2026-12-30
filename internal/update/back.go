package update

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// newForm is the first version that keeps its data in the form of now. No older one knows that form, so nobody goes back to one by hand. An update
// that fails goes back all the same: nobody has worked with the new form then.
var newForm = Version{minor: 3}

// noWayBack says why nobody goes back to a version, or nothing. last is the record of the last update: the way is open after one that did not end,
// and after one that failed and stayed, because there was no package to go back to.
func (u *Updater) noWayBack(last State, to Version) string {
	if u.Current.Compare(newForm) < 0 || to.Compare(newForm) >= 0 || last.Unfinished || slices.Contains(last.Failed, u.Current.String()) {
		return ""
	}
	return fmt.Sprintf("There is no way back from flo %s to %s: versions before %s do not know how flo keeps its data now. Nothing was changed.\n"+
		"Stay with %[1]s. When something is wrong with it, the next release can mend that.\n"+
		"To run %[2]s all the same, install it on a new server, and restore a backup there that flo backup made before the update. It has the settings, and no flows.", u.Current, to, newForm)
}

// Rollback goes back to the version before the last update, with its settings. It also ends an update that did not end.
func (u *Updater) Rollback(ctx context.Context) (Outcome, error) {
	state, unlock, err := u.begin()
	if err != nil {
		return Outcome{}, err
	}
	defer unlock()
	last, began := state, state.Unfinished
	if began && state.Backup == "" {
		return u.neverBegan(context.WithoutCancel(ctx), state)
	}
	if !began {
		state = State{Failed: state.Failed, ByHand: true, Message: "the way back did not end"}
		if state.Backup, _, err = u.lastUpdateTo(u.Current); err != nil {
			return Outcome{}, err
		}
	}
	a, to, err := u.open(state.Backup)
	if err != nil {
		return Outcome{}, err
	}
	if why := u.noWayBack(last, to); why != "" {
		return u.outcome(Refused, release{Version: to}, why), nil
	}
	back, err := u.kept(ctx, to, nil)
	if err != nil {
		err = fmt.Errorf("there is no package of %s to go back to: %w", to, err)
		if began && !state.ByHand {
			return u.goOn(ctx, state, err)
		}
		return Outcome{}, fmt.Errorf("%w\nWithout a network, first bring that package: flo self-update --file", err)
	}
	r := release{Version: to}
	if ok, err := u.Confirm(u.askBack(ctx, state, a, to, began)); err != nil || !ok {
		return u.outcome(Cancelled, r, "nothing was changed"), err
	}
	ctx = context.WithoutCancel(ctx)
	if !began {
		state.From, state.To, state.Failed = u.Current.String(), to.String(), with(state.Failed, a.To)
		if state, _, err = u.look(ctx, state); err != nil {
			return u.outcome(Refused, r, err.Error()), nil
		}
	}
	if state.ByHand && state.Newer == "" {
		if err := u.hold(ctx, &state, beforeRollback, to); err != nil {
			return Outcome{}, fmt.Errorf("nothing was changed: %w", err)
		}
	}
	lost, err := u.goBack(ctx, state, back)
	return u.wentBack(u.outcome(RolledBack, r, ""), state, lost, to, err)
}

// open reads a backup. The settings database is the one that its own settings name: a mistake in the settings of now, or
// an option that the installed version does not know, is no reason to stay.
func (u *Updater) open(backup string) (a about, from Version, err error) {
	if a, err = readAbout(backup); err != nil {
		return a, from, fmt.Errorf("the backup cannot be read: %w", err)
	}
	if from, err = ParseVersion(a.From); err != nil {
		return a, from, err
	}
	c, mistakes := config.Load(filepath.Join(backup, "config"))
	if c == nil {
		return a, from, fmt.Errorf("the settings in the backup cannot be read: %w", mistakes)
	}
	u.database, err = openDatabase(c.Text("postgres.connection"), u.Run)
	return a, from, err
}

// neverBegan ends an update that stopped before its backup was whole: nothing was installed, and the services wait.
func (u *Updater) neverBegan(ctx context.Context, state State) (Outcome, error) {
	down := u.startAgain(ctx, state, nil)
	message := fmt.Sprintf("The last update stopped before it changed anything. flo %s runs again.", u.Current)
	if down != nil {
		message = fmt.Sprintf("The last update stopped before it changed anything, and its services do not start again: %v", down)
	}
	out := u.outcome(RolledBack, release{Version: u.Current}, strings.Join(append([]string{message}, u.remarks...), "\n"))
	if down != nil {
		out.Status = Failed
	}
	state.Result, state.Message, state.Unfinished = out.Status, out.Message, down != nil
	return out, u.save(state)
}

// goOn ends an update that stopped half way and has no way back: it installs the new version again, to its end.
func (u *Updater) goOn(ctx context.Context, state State, noBack error) (Outcome, error) {
	v, err := ParseVersion(state.To)
	if err != nil {
		return Outcome{}, err
	}
	r := release{Version: v}
	files, err := u.kept(ctx, v, nil)
	if err != nil {
		return Outcome{}, fmt.Errorf("%w\nThe update to %s cannot be ended either: %w", noBack, v, err)
	}
	if ok, err := u.Confirm(fmt.Sprintf("The last update did not end, and flo cannot go back: %v\nEnd the update to %s in place of that?", noBack, v)); err != nil || !ok {
		return u.outcome(Cancelled, r, "nothing was changed"), err
	}
	ctx = context.WithoutCancel(ctx)
	before, err := u.units(ctx)
	if err != nil {
		return u.outcome(Refused, r, err.Error()), nil
	}
	_, failure := u.systemctl(ctx, append([]string{"stop"}, settling...)...)
	if failure == nil {
		u.endWork(ctx)
		failure = u.replace(ctx, v, files, state, before)
	}
	if failure != nil {
		return u.stays(ctx, r, state, failure, noBack)
	}
	return u.done(ctx, r, state, noBack)
}

func (u *Updater) askBack(ctx context.Context, state State, a about, to Version, began bool) string {
	question := fmt.Sprintf("Go back from flo %s to %s, with the settings of %s?", u.Current, to, a.At.In(u.Config.Zone()).Format("2006-01-02 15:04 MST"))
	if began {
		question = "The last update did not end. " + question
	}
	lost, err := u.lost(ctx, state.Backup, a)
	if len(lost) > 0 {
		question = fmt.Sprintf("These changes since then go:\n  %s\n%s", strings.Join(lost, "\n  "), question)
	} else if err == nil {
		question = "Nobody has changed the settings since then.\n" + question
	}
	if err != nil {
		question = fmt.Sprintf("flo cannot say all that goes: %v\n%s", err, question)
	}
	return question
}

// lost lists what a way back takes away: changes in the settings database, and files of the settings. A way back that
// stopped half way has written its list down, and the databases and files may not tell any more.
func (u *Updater) lost(ctx context.Context, backup string, a about) ([]string, error) {
	var list []string
	noted, err := os.ReadFile(filepath.Join(backup, lostFile))
	if err == nil {
		list = strings.Split(strings.TrimSpace(string(noted)), "\n")
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	changes, noChanges := u.database.changes(ctx, a.At)
	files, noFiles := differences(a.Folders["config"], filepath.Join(backup, "config"))
	for _, line := range append(changes, files...) {
		list = with(list, line)
	}
	return list, errors.Join(err, noChanges, noFiles)
}

// goBack puts the settings of the backup and the package back. Each step runs also when one before it failed: the old
// collector must receive flows in any case. It gives the changes that are gone.
func (u *Updater) goBack(ctx context.Context, state State, back Files) (lost []string, err error) {
	a, _, err := u.open(state.Backup)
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
	// This can run the script of the newer package, so it goes before the older settings come back.
	u.endWork(ctx)
	if lost, err = u.lost(ctx, state.Backup, a); err != nil {
		u.remark(fmt.Sprintf("Which changes of the settings are gone cannot all be told: %v", err))
	}
	if len(lost) > 0 { // before the first of them goes
		step(model.WriteFile(filepath.Join(state.Backup, lostFile), []byte(strings.Join(lost, "\n")+"\n"), 0o600))
	}
	// The collector first: the old flod starts with the package, on the old settings, and needs no database.
	step(putBack(state.Backup, a))
	step(u.apt(ctx, back.Package))
	if step(u.database.restore(ctx, filepath.Join(state.Backup, dumpFile))) {
		// The script of the package has published what the newer database said, and the old flod may not read that.
		step(putBack(state.Backup, about{Folders: map[string]string{"published": a.Folders["published"]}}))
		step(u.asWorker(ctx, "upgrade-database", databaseLimit)) // when the package did not go back
		// The numbers are right already. This also takes in what stored flows and the published settings know.
		if err := u.asWorker(ctx, "raise-numbers", 2*time.Minute); err != nil {
			u.Say(fmt.Sprintf("The flow database was not asked for its numbers. The newer settings database had them all, so nothing is wrong: %v", err))
		}
	} else { // the older flo-api does not know the newer database
		state.Running = slices.DeleteFunc(slices.Clone(state.Running), func(name string) bool { return slices.Contains(settling, name) })
	}
	step(u.startAgain(ctx, state, before))
	step(u.steady(ctx, state))
	u.remarkHealth(u.health(ctx), state.Health)
	return lost, errors.Join(failed...)
}

// wentBack writes down how a way back ended.
func (u *Updater) wentBack(out Outcome, state State, lost []string, to Version, err error) (Outcome, error) {
	message := []string{fmt.Sprintf("flo %s runs again, with the settings from before the update.", to)}
	if len(lost) > 0 {
		message = append(message, "What changed since then is gone. The list: "+filepath.Join(state.Backup, lostFile))
		out.Lost = lost
	}
	if err != nil {
		out.Status = Failed
		message = []string{fmt.Sprintf("flo could not go back to %s: %v\nCorrect that, and then run: flo self-update --rollback", to, err)}
	}
	if state.ByHand {
		if left, err := ParseVersion(state.From); err == nil {
			message = append(message, notAgain(left))
		}
		message = append(message, fmt.Sprintf("The newer settings are saved in %s. flo cannot take them again by itself. To look one up: the folder config there, and sudo pg_restore --file=- %[1]s/%s", state.Newer, dumpFile))
	}
	message = append(message, u.remarks...)
	if out.Message != "" {
		message = append([]string{out.Message}, message...)
	}
	out.Message = strings.Join(message, "\n")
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
