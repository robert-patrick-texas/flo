package setup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/config"
)

var partName = regexp.MustCompile(`^conf\.d/[A-Za-z0-9][A-Za-z0-9._-]*\.toml$`)

// ConfigFile gives the path of a settings file by its name in the folder: config.toml or conf.d/NAME.toml.
func ConfigFile(dir, name string) (string, error) {
	if name != "config.toml" && !partName.MatchString(name) {
		return "", fmt.Errorf("flo reads config.toml and conf.d/NAME.toml in %s, and not %q", dir, name)
	}
	return filepath.Join(dir, name), nil
}

// Try gives the options as they would be with another text in one file. The error names each mistake as it would stand.
func Try(dir, name, text string) (*config.Config, error) {
	beside, err := os.MkdirTemp("", "flo-config-") // only its owner opens it
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(beside)
	if err := os.Mkdir(filepath.Join(beside, "conf.d"), 0o700); err != nil {
		return nil, err
	}
	parts, err := filepath.Glob(filepath.Join(dir, "conf.d", "*.toml"))
	if err != nil {
		return nil, err
	}
	for _, path := range append(parts, filepath.Join(dir, "config.toml")) {
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil {
			err = os.WriteFile(filepath.Join(beside, strings.TrimPrefix(path, dir)), data, 0o600)
		}
		if err != nil {
			return nil, err
		}
	}
	if err := os.WriteFile(filepath.Join(beside, name), []byte(text), 0o600); err != nil {
		return nil, err
	}
	c, err := config.Load(beside)
	if err != nil {
		return nil, errors.New(strings.ReplaceAll(err.Error(), beside, dir))
	}
	return c, nil
}

// Save puts a settings file in place when all of them are right together. before is what the editor began with: when
// somebody else saved the file meanwhile, theirs stays. The old file stays beside the new one, with the ending .old.
func (h *Host) Save(dir, name, before, text string) error {
	path, err := ConfigFile(dir, name)
	if err != nil {
		return err
	}
	if _, err := Try(dir, name, text); err != nil {
		return err
	}
	now, err := h.Read(path)
	if err != nil {
		return err
	}
	if now != before {
		return fmt.Errorf("somebody else changed %s while you edited it. Theirs stays: make your change again", path)
	}
	if now != "" {
		if _, err := h.write(file{path + ".old", now, "root:flo", 0o640}); err != nil {
			return err
		}
	}
	_, err = h.write(file{path, text, "root:flo", 0o640})
	return err
}

// Rename is an option that a release gave another name in the same table.
type Rename struct{ Old, New string }

// Renames are all that there were. A new meaning of an option takes a new name too, so a file always says what it means.
var Renames []Rename

// Upgrade gives the options in the files the names of this release, and says what it did. Nothing is saved unless this
// release takes the result.
func (h *Host) Upgrade(dir string, renames []Rename) (did []string, err error) {
	parts, err := filepath.Glob(filepath.Join(h.Root, dir, "conf.d", "*.toml"))
	if err != nil {
		return nil, err
	}
	for _, path := range append(parts, filepath.Join(h.Root, dir, "config.toml")) {
		name := strings.TrimPrefix(path, filepath.Join(h.Root, dir)+"/")
		old, err := h.Read(filepath.Join(dir, name))
		if err != nil {
			return did, err
		}
		text, said := rename(old, renames)
		if len(said) == 0 {
			continue
		}
		if err := h.Save(filepath.Join(h.Root, dir), name, old, text); err != nil {
			return did, fmt.Errorf("%s cannot be upgraded, and stays as it was: %w", path, err)
		}
		for _, s := range said {
			did = append(did, name+": "+s)
		}
	}
	return did, nil
}

var (
	tableLine = regexp.MustCompile(`^\s*\[([A-Za-z0-9_.]+)\]`)
	keyLine   = regexp.MustCompile(`^(\s*)([A-Za-z0-9_]+)(\s*=.*)$`)
)

// rename works by lines, so comments and the order stay as the person wrote them.
func rename(text string, renames []Rename) (string, []string) {
	var said []string
	lines := strings.Split(text, "\n")
	table := ""
	for i, line := range lines {
		if m := tableLine.FindStringSubmatch(line); m != nil {
			table = m[1]
			continue
		}
		m := keyLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		for _, r := range renames {
			if r.Old == table+"."+m[2] {
				lines[i] = m[1] + r.New[strings.LastIndex(r.New, ".")+1:] + m[3]
				said = append(said, fmt.Sprintf("%s is now %s", r.Old, r.New))
			}
		}
	}
	return strings.Join(lines, "\n"), said
}
