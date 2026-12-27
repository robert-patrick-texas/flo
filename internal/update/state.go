package update

import (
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

// State is what the last update left, in the file state.json of the folder. Only root can read it. For
// the health it is a warning at most, and never critical: an update asks the new version for its health before it is
// finished, and would go back each time.
type State struct {
	Result  string    `json:"result"` // a word of Outcome.Status, or "" before the first update
	At      time.Time `json:"at"`
	From    string    `json:"from"`
	To      string    `json:"to"`
	Message string    `json:"message"`
	Failed  []string  `json:"failed"` // versions that the timer does not install: they failed, or a person left them
	// Backup is the folder that the way back takes. Unfinished means that an update or a way back began and did not end,
	// such as at a loss of power. flo self-update --rollback ends it. Without a backup nothing was installed yet.
	Backup     string `json:"backup"`
	Unfinished bool   `json:"unfinished"`
	ByHand     bool   `json:"by_hand"` // a way back that a person asked for
	Newer      string `json:"newer"`   // the backup of what that way back replaced
	// How the server was before: units to start again, those of them that had a fault, and what flo check health gave.
	Running []string `json:"running"`
	Faulty  []string `json:"faulty"`
	Health  int      `json:"health"`
	// Unreached is when the timer began to get no answer from GitHub.
	Unreached time.Time `json:"unreached,omitzero"`
}

const stateFile = "state.json"

// ReadState reads the state of a folder. Without the file there was no update yet.
func ReadState(folder string) (State, error) {
	var s State
	data, err := os.ReadFile(filepath.Join(folder, stateFile))
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &s)
	}
	if err != nil {
		return s, fmt.Errorf("the record of the last update cannot be read: %w", err)
	}
	return s, nil
}

func (u *Updater) save(s State) error {
	s.At = u.Now().UTC()
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return model.WriteFile(filepath.Join(u.Folder, stateFile), append(data, '\n'), 0o600)
}

// with gives a list that has a line, once.
func with(list []string, line string) []string {
	if slices.Contains(list, line) {
		return list
	}
	return append(slices.Clone(list), line)
}

func without(list []string, v Version) []string {
	return slices.DeleteFunc(slices.Clone(list), func(s string) bool { return s == v.String() })
}
