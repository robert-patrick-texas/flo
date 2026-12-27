// Package backup saves what people made: the settings database, the files of /etc/flo with the keys, and the published
// settings. It puts them back on this server or on a new one. Flow records are not in it: they are too large, and the
// guide says how to copy them.
//
// A backup is one tar file with gzip. The first file in it, manifest.json, names all others with their checksums.
package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/setup"
)

// Directory is where backups go when nobody says another place. Only root opens it: a backup holds passwords and keys.
const Directory = "/var/backups/flo"

const (
	format       = 1
	manifestName = "manifest.json"
	dumpName     = "settings.dump" // as pg_dump --format=custom writes it
	configPart   = "config/"
	sharedPart   = "published/"
	keptPart     = "collector/"
	ending       = ".tar.gz"

	maxFiles = 1000
	maxFile  = 64 << 30 // for the database. All others are held to model.MaxSettingsFile
)

// Manifest says what a backup holds.
type Manifest struct {
	Format   int               `json:"format"`
	Version  string            `json:"version"` // of flo
	At       time.Time         `json:"at"`
	Server   string            `json:"server"`
	Settings uint32            `json:"settings"` // the version that was published
	Postgres string            `json:"postgres"` // the server that the dump comes from
	Files    map[string]string `json:"files"`    // name: SHA-256
}

// one is a file on its way into a backup.
type one struct{ name, path string }

// Create writes a backup into a folder, and gives its path. kind begins the name of the file.
func Create(ctx context.Context, h *setup.Host, dir string, c *config.Config, into, kind string) (path string, err error) {
	if err := os.MkdirAll(into, 0o700); err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(into, ".making-")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(work)) }()
	dump := filepath.Join(work, dumpName)
	if err := dumpDatabase(ctx, h, dump); err != nil {
		return "", fmt.Errorf("the settings database cannot be saved: %w", err)
	}
	files := []one{{dumpName, dump}}
	for _, part := range []struct{ prefix, dir string }{{configPart, dir}, {sharedPart, c.Text("settings.directory")}, {keptPart, c.Text("collector.directory")}} {
		found, err := filesOf(part.prefix, part.dir)
		if err != nil {
			return "", err
		}
		files = append(files, found...)
	}
	m := Manifest{Format: format, Version: flo.Version(), At: time.Now().UTC().Truncate(time.Second), Files: map[string]string{}}
	m.Server, _ = os.Hostname()
	if m.Postgres, err = h.SQL(ctx, setup.Database, "SHOW server_version"); err != nil {
		return "", err
	}
	if s, err := model.ReadSettings(filepath.Join(c.Text("settings.directory"), model.SettingsFile)); err == nil {
		m.Settings = s.Version
	}
	for _, f := range files {
		if m.Files[f.name], err = sum(f.path); err != nil {
			return "", err
		}
	}
	path = filepath.Join(into, kind+"-"+m.At.Format("20060102T150405Z")+ending)
	return path, pack(path, filepath.Join(work, "backup"), &m, files)
}

// dumpDatabase lets PostgreSQL write the dump to a file that only root opens. All of it is one moment of the database.
func dumpDatabase(ctx context.Context, h *setup.Host, path string) error {
	port, err := h.Port(ctx)
	if err != nil {
		return err
	}
	return h.ToFile(ctx, path, "runuser", "-u", "postgres", "--", "pg_dump", "--format=custom", "-p", port, "-d", setup.Database)
}

// filesOf lists the files of a folder and of the folders in it. What the collector keeps for itself, such as templates, stays
// out: another server has other ones.
func filesOf(prefix, dir string) (out []one, err error) {
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !d.Type().IsRegular() {
			return err
		}
		name := strings.TrimPrefix(path, dir+"/")
		if strings.HasPrefix(filepath.Base(name), ".") || prefix == keptPart && !slices.Contains(keptFiles, name) {
			return nil
		}
		if len(out) == maxFiles {
			return fmt.Errorf("%s has more than %d files: something else is in it", dir, maxFiles)
		}
		out = append(out, one{prefix + name, path})
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	return out, err
}

// keptFiles are the last good settings of the collector.
var keptFiles = []string{model.SettingsFile, "as-data.csv"}

func sum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	hash := sha256.New()
	_, err = io.Copy(hash, f)
	return hex.EncodeToString(hash.Sum(nil)), err
}

// pack writes the file beside its place first, so that a backup with its name is always whole.
func pack(path, beside string, m *Manifest, files []one) error {
	out, err := os.OpenFile(beside, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	zip := gzip.NewWriter(out)
	w := tar.NewWriter(zip)
	head, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := w.WriteHeader(&tar.Header{Name: manifestName, Mode: 0o600, Size: int64(len(head)), ModTime: m.At}); err != nil {
		return err
	}
	if _, err := w.Write(head); err != nil {
		return err
	}
	for _, f := range files {
		if err := add(w, f, m.At); err != nil {
			return fmt.Errorf("%s cannot be saved: %w", f.path, err)
		}
	}
	if err := errors.Join(w.Close(), zip.Close(), out.Sync(), out.Close()); err != nil {
		return err
	}
	return os.Rename(beside, path)
}

func add(w *tar.Writer, f one, at time.Time) error {
	in, err := os.Open(f.path)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if err := w.WriteHeader(&tar.Header{Name: f.name, Mode: 0o600, Size: info.Size(), ModTime: at}); err != nil {
		return err
	}
	_, err = io.Copy(w, in) // a file that grew or shrank meanwhile is an error of tar
	return err
}

// Prune removes the oldest backups of a kind, and keeps some.
func Prune(into, kind string, keep int) (removed []string, err error) {
	found, err := filepath.Glob(filepath.Join(into, kind+"-????????T??????Z"+ending))
	if err != nil {
		return nil, err
	}
	slices.Sort(found) // the time is in the name
	for _, path := range found[:max(0, len(found)-keep)] {
		if err := os.Remove(path); err != nil {
			return removed, err
		}
		removed = append(removed, path)
	}
	return removed, nil
}
