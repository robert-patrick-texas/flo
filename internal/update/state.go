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

// State is what the last update left, in the file state.json of the folder. flo check health and flo doctor can read it. For
// the health it is a warning at most, and never critical: an update asks the new version for its health before it is
// finished, and would go back each time.
type State struct {
	Result  string    `json:"result"` // a word of Outcome.Status, or "" before the first update
	At      time.Time `json:"at"`
	From    string    `json:"from"`
	To      string    `json:"to"`
	Message string    `json:"message"`
	Failed  []string  `json:"failed"` // versions that the timer does not try again
	// Backup is the folder that the way back takes. Unfinished means that an update or a way back began and did not end,
	// such as at a loss of power. flo self-update --rollback ends it.
	Backup     string   `json:"backup"`
	Unfinished bool     `json:"unfinished"`
	Running    []string `json:"running"` // units to start again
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
	return model.WriteFile(filepath.Join(u.Folder, stateFile), append(data, '\n'), 0o644)
}

func with(list []string, v Version) []string {
	if slices.Contains(list, v.String()) {
		return list
	}
	return append(slices.Clone(list), v.String())
}

func without(list []string, v Version) []string {
	return slices.DeleteFunc(slices.Clone(list), func(s string) bool { return s == v.String() })
}
