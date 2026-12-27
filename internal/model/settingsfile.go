package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// MaxSettingsFile is more than 500 routers and 100,000 ranges need.
const MaxSettingsFile = 256 << 20

// SettingsFile is the name of the published file in the folder of the option settings.directory, and of the copy that flod keeps.
const SettingsFile = "settings.json"

// oldestSettingsFormat is the format of the release before, or this one when they are the same. After an update flod
// starts on the file that the old release published. A new field must then have a good meaning when it is missing.
const oldestSettingsFormat = 1

// ReadSettings reads a published settings file, of this release or of the one before.
func ReadSettings(path string) (*Settings, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("the settings file cannot be read: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxSettingsFile+1))
	if err != nil {
		return nil, fmt.Errorf("the settings file cannot be read: %w", err)
	}
	if len(data) > MaxSettingsFile {
		return nil, fmt.Errorf("%s is larger than %d MB: publish the settings again", path, MaxSettingsFile>>20)
	}
	s := new(Settings)
	if err := json.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("%s is not a settings file: %w", path, err)
	}
	if s.Format < oldestSettingsFormat || s.Format > SettingsFormat {
		return nil, fmt.Errorf("%s has format %d and this program reads format %d to %d: publish the settings again", path, s.Format, oldestSettingsFormat, SettingsFormat)
	}
	if s.ASFile != "" {
		s.ASFile = filepath.Join(filepath.Dir(path), filepath.Base(s.ASFile))
	}
	return s, nil
}

// WriteSettings puts a settings file in place in one step, so that a reader never sees half of it.
func WriteSettings(path string, s *Settings) error {
	s.Format = SettingsFormat
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return WriteFile(path, data, 0o640)
}

// WriteFile writes a file beside its place, flushes it to disk, and then renames it. A path has one writer at a time.
func WriteFile(path string, data []byte, mode os.FileMode) error {
	beside, err := WriteBeside(path, data, mode)
	if err != nil {
		return err
	}
	if err := os.Rename(beside, path); err != nil {
		return errors.Join(err, os.Remove(beside))
	}
	return nil
}

// WriteBeside is the part of WriteFile that may lack space or a right. The file beside a path always has the same name, so the next call
// takes away what a kill left.
func WriteBeside(path string, data []byte, mode os.FileMode) (beside string, err error) {
	beside = filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".new")
	if err := os.Remove(beside); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	f, err := os.OpenFile(beside, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	_, werr := f.Write(data)
	if err := errors.Join(werr, f.Chmod(mode), f.Sync(), f.Close()); err != nil {
		return "", errors.Join(err, os.Remove(beside))
	}
	return beside, nil
}
