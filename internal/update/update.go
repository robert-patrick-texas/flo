// Package update installs a newer release of flo and goes back when that fails: flo self-update. It follows vakr. Three
// things differ, because flows that nobody reads are gone, and because a number in a flow record is never given out twice:
//
//   - flod runs until the package restarts it, and systemd holds its socket all the time.
//   - flo-api and flo-worker stop from the backup until the new release is in place. So no change is lost between.
//   - A way back moves the numbers of the older settings database up to those of the newer one.
//
// Nothing changes before the signature and the checksum are verified. From the backup on, the update runs to its end:
// Ctrl-C does not stop it, and after a loss of power flo self-update --rollback ends it. Without a package of the version
// before, that command ends the update forward.
package update

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/robert-patrick-texas/flo/internal/config"
)

// Folder is where an update keeps packages, backups and its state. Only root can write there.
const Folder = "/var/lib/flo/update"

// Updater has what an update needs of the server. New fills it in, and a test takes other places.
type Updater struct {
	Config       *config.Config
	ConfigFolder string
	Folder       string
	Program      string // the command flo of the installed package
	Signers      string // the keys that may sign a release
	Current      Version
	Run          Run
	Now          func() time.Time
	Say          func(string)               // a line for each step
	Confirm      func(string) (bool, error) // asks before anything changes

	github   *github
	database database
	remarks  []string      // what the result says beside how it ended
	lockWait time.Duration // for another program that installs, such as the nightly updates
}

// New makes the updater of this server. current is the version of the program that runs.
func New(c *config.Config, configFolder, current string, http *http.Client) (*Updater, error) {
	v, err := ParseVersion(current)
	if err != nil {
		return nil, err
	}
	return &Updater{
		Config: c, ConfigFolder: configFolder, Folder: Folder, Program: "/opt/flo/bin/flo", Signers: "/opt/flo/share/release-signers",
		Current: v, Run: Exec, Now: time.Now, Say: func(string) {}, Confirm: func(string) (bool, error) { return false, nil },
		github: &github{api: GitHub, repository: c.Text("update.repository"), http: http, zone: c.Zone()}, lockWait: 10 * time.Minute,
	}, nil
}

// The words of Outcome.Status.
const (
	Updated    = "updated"
	Available  = "available"
	UpToDate   = "up-to-date"
	Skipped    = "skipped" // a rule keeps the timer from it
	RolledBack = "rolled-back"
	Cancelled  = "cancelled"
	Refused    = "refused" // nothing was changed
	Failed     = "failed"
)

// Outcome is how it ended.
type Outcome struct {
	Status     string   `json:"status"`
	Message    string   `json:"message"`
	From       string   `json:"from"`
	To         string   `json:"to"`
	Notes      string   `json:"notes"`       // the begin of the release notes
	NewOptions []string `json:"new_options"` // what the release added to config.toml
	Lost       []string `json:"lost"`        // changes of the settings that a way back has undone
}

// OK says whether the command did what it was asked, or had nothing to do.
func (o Outcome) OK() bool { return o.Status != Refused && o.Status != Failed && o.Status != Cancelled }

// Check says whether there is a newer release. It changes nothing.
func (u *Updater) Check(ctx context.Context, q Request) (Outcome, error) {
	all, err := u.github.recent(ctx)
	if err != nil {
		return Outcome{}, err
	}
	r, out, err := u.choose(ctx, q, all, nil)
	if err != nil || out.Status != "" {
		return out, err
	}
	return u.outcome(Available, r, fmt.Sprintf("%s is available, and %s is installed. To install it: sudo flo self-update", r.Version, u.Current)), nil
}

// Update installs the newest release that the options allow, or the one that a person named.
func (u *Updater) Update(ctx context.Context, q Request) (Outcome, error) {
	state, unlock, err := u.begin()
	if err != nil {
		return Outcome{}, err
	}
	defer unlock()
	if state.Unfinished {
		return u.outcome(Refused, release{Version: u.Current}, unfinished), nil
	}
	all, err := u.github.recent(ctx)
	if q.Unattended && state.Unreached.IsZero() == (err != nil) { // nobody sees that the timer fails: flo check health says it
		state.Unreached = time.Time{}
		if err != nil {
			state.Unreached = u.Now().UTC()
		}
		err = errors.Join(err, u.save(state))
	}
	if err != nil {
		return Outcome{}, err
	}
	r, out, err := u.choose(ctx, q, all, state.Failed)
	if err != nil || out.Status != "" {
		return out, err
	}
	if why := u.rather(state, r.Version); why != "" {
		return u.outcome(Refused, r, why), nil
	}
	if err := u.ready(ctx); err != nil {
		return u.outcome(Refused, r, err.Error()), nil
	}
	files, err := u.download(ctx, r)
	if err != nil {
		return u.refuse(state, r, err)
	}
	return u.install(ctx, q, r, files, all, state)
}

// InstallFiles installs a release from files that a person has brought, without the Internet.
func (u *Updater) InstallFiles(ctx context.Context, q Request, given Files) (Outcome, error) {
	state, unlock, err := u.begin()
	if err != nil {
		return Outcome{}, err
	}
	defer unlock()
	v, err := versionOf(given.Package)
	if err != nil {
		return Outcome{}, err
	}
	r := release{Version: v}
	if state.Unfinished { // the way back can be waiting for this package
		message := unfinished + "\nThe package is on the disk now, for the case that this needs it."
		if _, err := u.copyIn(ctx, v, given); err != nil {
			message = unfinished + "\nThe package cannot be used: " + err.Error()
		}
		return u.outcome(Refused, r, message), nil
	}
	if status, why := q.skip(v, u.Current, true, state.Failed, nil); status != "" {
		return u.outcome(status, r, why), nil
	}
	if err := u.ready(ctx); err != nil {
		return u.outcome(Refused, r, err.Error()), nil
	}
	files, err := u.copyIn(ctx, v, given)
	if err != nil {
		return u.refuse(state, r, err)
	}
	if why := u.rather(state, v); why != "" { // the package is on the disk now, for that way back
		return u.outcome(Refused, r, why), nil
	}
	return u.install(ctx, q, r, files, nil, state)
}

func (u *Updater) outcome(status string, r release, message string) Outcome {
	return Outcome{Status: status, Message: message, From: u.Current.String(), To: r.Version.String(), Notes: excerpt(r.Notes), Lost: []string{}, NewOptions: []string{}}
}

// choose finds the release to install. An Outcome with a status says why there is none.
func (u *Updater) choose(ctx context.Context, q Request, all []release, failed []string) (release, Outcome, error) {
	r, ok := newest(all, q.Channel, q.Hold)
	if q.Version != nil {
		var err error
		if r, err = u.github.tagged(ctx, *q.Version); err != nil {
			return r, Outcome{}, err
		}
	} else if !ok {
		return r, u.outcome(UpToDate, release{Version: u.Current}, "there is no release in the channel "+q.Channel+" that the options allow"+q.waiting(r, all)), nil
	}
	if status, why := q.skip(r.Version, u.Current, q.Version != nil, failed, all); status != "" {
		return r, u.outcome(status, r, why+q.waiting(r, all)), nil
	}
	return r, Outcome{}, nil
}

// refuse keeps a record of a release that is not trusted: the health check must show it.
func (u *Updater) refuse(state State, r release, why error) (Outcome, error) {
	if _, no := why.(notTrusted); !no {
		return Outcome{}, why
	}
	out := u.outcome(Refused, r, why.Error()+"\nNothing was changed.")
	state.Result, state.From, state.To, state.Message = out.Status, out.From, out.To, out.Message
	return out, u.save(state)
}

// begin takes the lock and reads the record of the last update.
func (u *Updater) begin() (State, func(), error) {
	unlock, err := u.lock()
	if err != nil {
		return State{}, nil, err
	}
	state, err := ReadState(u.Folder)
	if err != nil {
		unlock()
		return state, nil, fmt.Errorf("%w. Look at the file, and delete it when it is damaged: %s/%s", err, u.Folder, stateFile)
	}
	return state, unlock, nil
}

const unfinished = "the last update did not end. First run: sudo flo self-update --rollback"

// rather says why --rollback is the way to an older version: there is a backup of its own settings. Or that there is no way.
func (u *Updater) rather(last State, to Version) string {
	if why := u.noWayBack(last, to); why != "" {
		return why
	}
	if _, a, err := u.lastUpdateTo(u.Current); err != nil || to.Compare(u.Current) >= 0 || a.From != to.String() {
		return ""
	}
	return fmt.Sprintf("%s may not know the settings of %s. There is a backup of its own. To go back with that: sudo flo self-update --rollback", to, u.Current)
}

// ready says why no update can begin.
func (u *Updater) ready(ctx context.Context) error {
	if _, err := config.Load(u.ConfigFolder); err != nil {
		return fmt.Errorf("a service would not start again with these settings. Correct them first, with flo config edit:\n%w", err)
	}
	broken, err := u.Run(ctx, Command{Args: []string{"dpkg", "--audit"}, Limit: time.Minute})
	if err != nil || broken != "" {
		return fmt.Errorf("apt cannot install anything now: a package is half installed. First run: sudo dpkg --configure -a\n%s", broken)
	}
	u.database, err = openDatabase(u.Config.Text("postgres.connection"), u.Run)
	return err
}
