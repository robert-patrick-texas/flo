package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	backups     = "backups"
	keepBackups = 5 // of each kind

	beforeUpdate   = "pre-update"
	beforeRollback = "pre-rollback" // for a person who misses something after going back. No command takes it again

	aboutFile = "about.json" // written last: a folder without it is not whole
	dumpFile  = "postgres.dump"
	lostFile  = "lost.txt" // what changed after the backup. A way back writes it before it changes anything
)

// about says what a backup holds.
type about struct {
	Kind    string            `json:"kind"`
	At      time.Time         `json:"at"`
	From    string            `json:"from"` // the version that wrote what is in it
	To      string            `json:"to"`
	Folders map[string]string `json:"folders"` // where each folder belongs
}

// collectorFiles are what flod keeps of the settings. The templates and the counters in that folder are newer than any
// backup, and stay.
var collectorFiles = []string{model.SettingsFile, "as-data.csv"}

func onlyIn(folder string) []string {
	if folder == "collector" {
		return collectorFiles
	}
	return nil
}

// backup saves the settings in /etc/flo, the settings database, and the settings file with the copy of the collector. No
// flows: they are too many, and each release only adds to their tables.
func (u *Updater) backup(ctx context.Context, kind string, to Version) (folder string, err error) {
	now := u.Now().In(u.Config.Zone())
	a := about{Kind: kind, At: now.UTC(), From: u.Current.String(), To: to.String(), Folders: map[string]string{
		"config": u.ConfigFolder, "published": u.Config.Text("settings.directory"), "collector": u.Config.Text("collector.directory")}}
	folder = filepath.Join(u.Folder, backups, kind+"-"+now.Format("20060102T150405.000-0700"))
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			err = errors.Join(fmt.Errorf("the backup cannot be made: %w", err), os.RemoveAll(folder))
		}
	}()
	for name, from := range a.Folders {
		if err := os.Mkdir(filepath.Join(folder, name), 0o700); err != nil {
			return "", err
		}
		if err := mirror(from, filepath.Join(folder, name), onlyIn(name)); err != nil {
			return "", err
		}
	}
	if err := u.database.dump(ctx, filepath.Join(folder, dumpFile)); err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return "", err
	}
	if err := model.WriteFile(filepath.Join(folder, aboutFile), data, 0o600); err != nil {
		return "", err
	}
	u.Say("Saved the settings and the settings database in " + folder + ".")
	return folder, nil
}

func readAbout(folder string) (about, error) {
	var a about
	data, err := os.ReadFile(filepath.Join(folder, aboutFile))
	if err == nil {
		err = json.Unmarshal(data, &a)
	}
	return a, err
}

// putBack gives each folder of a backup its old content.
func putBack(folder string, a about) error {
	for name, to := range a.Folders {
		if err := mirror(filepath.Join(folder, name), to, onlyIn(name)); err != nil {
			return fmt.Errorf("the files in %s cannot be put back: %w", to, err)
		}
	}
	return nil
}

// lastUpdateTo finds the newest backup that was made before an update to a version.
func (u *Updater) lastUpdateTo(v Version) (folder string, a about, err error) {
	all, err := u.listBackups(beforeUpdate)
	if err != nil {
		return "", a, err
	}
	for _, folder := range slices.Backward(all) {
		a, err := readAbout(folder)
		if err != nil {
			return "", a, fmt.Errorf("the backup %s cannot be read: %w", folder, err)
		}
		if a.To == v.String() && a.From != a.To {
			return folder, a, nil
		}
	}
	return "", a, fmt.Errorf("there is no backup from before the update to %s, so flo cannot go back. flo self-update --version installs an older release, but that may not know the current settings", v)
}

// listBackups gives the whole backups of a kind, the oldest first.
func (u *Updater) listBackups(kind string) ([]string, error) {
	found, err := filepath.Glob(filepath.Join(u.Folder, backups, kind+"-*", aboutFile))
	if err != nil {
		return nil, err
	}
	at := map[string]time.Time{}
	for i, file := range found {
		found[i] = filepath.Dir(file)
		info, err := os.Stat(file)
		if err != nil {
			return nil, err
		}
		at[found[i]] = info.ModTime() // a name has local time, and an hour of the autumn comes twice
	}
	slices.SortFunc(found, func(a, b string) int { return at[a].Compare(at[b]) })
	return found, nil
}

func (u *Updater) pruneBackups() error {
	for _, kind := range []string{beforeUpdate, beforeRollback} {
		all, err := u.listBackups(kind)
		if err != nil {
			return err
		}
		for _, folder := range all[:max(0, len(all)-keepBackups)] {
			if err := os.RemoveAll(filepath.Join(u.Folder, backups, filepath.Base(folder))); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}
