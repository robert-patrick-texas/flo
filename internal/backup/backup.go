// Package backup saves what people made: the settings database, the files of /etc/flo with the keys, and the published
// settings. It puts them back on this server or on a new one. Flow records are not in it: they are too large, and the
// guide says how to copy them.
//
// A backup is one tar file with gzip. The first file in it, manifest.json, names all others with their checksums.
package backup

import (
	"archive/tar"
	"cmp"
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
	"regexp"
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
	ending       = ".tar.gz"

	maxFiles = 1000
	maxFile  = 64 << 30 // for the database. All others are held to model.MaxSettingsFile
)

// Kinds of backups: one that somebody asked for, and the state that flo restore saves before it changes anything. The kind
// begins the name of the file.
const (
	Asked         = "flo"
	BeforeRestore = "before-restore"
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

// one is a file on its way into a backup. A service writes the folder within, and root must follow no link out of it. It is ""
// where only root writes.
type one struct{ name, path, within string }

func (f one) open() (*os.File, error) {
	if f.within == "" {
		return os.Open(f.path)
	}
	return os.OpenInRoot(f.within, strings.TrimPrefix(f.path, f.within+"/"))
}

// Failed is there from the begin of flo backup until one has ended well, and says what went wrong. flo check health shows it.
const Failed = "/var/lib/flo/backup.failed"

// Save makes the backup that somebody asked for, and keeps so many of them.
func Save(ctx context.Context, h *setup.Host, dir string, c *config.Config, into string, keep int) (path string, err error) {
	note := filepath.Join(h.Root, Failed)
	if err := os.WriteFile(note, []byte("it did not end"), 0o600); err != nil {
		return "", err
	}
	if path, err = Create(ctx, h, dir, c, into, Asked); err == nil {
		if _, err = Prune(path, Asked, keep); err != nil {
			err = fmt.Errorf("%s was saved, but the older ones cannot be removed: %w", path, err)
		}
	}
	if err != nil {
		return "", errors.Join(err, os.WriteFile(note, []byte(err.Error()), 0o600))
	}
	return path, os.Remove(note)
}

// Create writes a backup into a folder, and gives its path. It makes only its own folder: one that somebody names and that is not there
// is most often on a share that is not mounted.
func Create(ctx context.Context, h *setup.Host, dir string, c *config.Config, into, kind string) (path string, err error) {
	if into == Directory {
		if err := os.MkdirAll(into, 0o700); err != nil {
			return "", err
		}
	} else if _, err := os.Stat(into); errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("there is no folder %s, so nothing was saved. Mount its share, or make the folder", into)
	}
	m := Manifest{Format: format, Version: flo.Version(), Server: server(), Files: map[string]string{}}
	path, work, at, err := reserve(into, kind+"-"+m.Server)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(work)) }()
	if err := tidy(into); err != nil {
		h.Out("NOTE: what an earlier run left cannot be removed, and it holds passwords and keys: " + err.Error())
	}
	m.At = at
	dump := filepath.Join(work, dumpName)
	if err := dumpDatabase(ctx, h, dump); err != nil {
		return "", fmt.Errorf("the settings database cannot be saved: %w", err)
	}
	if m.Postgres, err = h.SQL(ctx, setup.Database, "SHOW server_version"); err != nil {
		return "", err
	}
	files, err := list(h, dir, c)
	if err != nil {
		return "", err
	}
	// The services replace their files at any time. So flo copies each one first, and the checksum is that of the copy.
	for i, f := range files {
		files[i] = one{name: f.name, path: filepath.Join(work, fmt.Sprintf("file-%d", i))}
		if m.Files[f.name], err = copyFile(f, files[i].path); err != nil {
			return "", fmt.Errorf("%s cannot be saved: %w", f.path, err)
		}
		if f.name == setup.PublishedPart+"/"+model.SettingsFile {
			if s, err := model.ReadSettings(files[i].path); err == nil {
				m.Settings = s.Version
			}
		}
	}
	if m.Files[dumpName], err = sum(dump); err != nil {
		return "", err
	}
	return path, pack(path, filepath.Join(work, "backup"), &m, append([]one{{name: dumpName, path: dump}}, files...))
}

// tidy removes the folders with the dump and the keys that a killed backup or restore left. One of the last day can be at work
// still, and on a share each server removes only its own.
func tidy(into string) (err error) {
	for _, name := range []string{".making-" + Asked + "-" + server() + "-????????T??????Z", ".making-" + BeforeRestore + "-" + server() + "-????????T??????Z", unpacked + "*"} {
		found, globErr := filepath.Glob(filepath.Join(into, name))
		err = errors.Join(err, globErr)
		for _, path := range found {
			if info, statErr := os.Lstat(path); statErr == nil && time.Since(info.ModTime()) > 24*time.Hour {
				err = errors.Join(err, os.RemoveAll(path))
			}
		}
	}
	return err
}

var notInName = regexp.MustCompile(`[^A-Za-z0-9.-]`)

// server is the name of this server in the names of its backups: several servers may save to one share.
func server() string {
	name, _ := os.Hostname() // without one the name is a dash
	return notInName.ReplaceAllString(cmp.Or(name, "-"), "-")
}

// reserve finds a name that no other backup has, also not one that is being made, and makes the folder for the work.
func reserve(into, prefix string) (path, work string, at time.Time, err error) {
	at = time.Now().UTC().Truncate(time.Second)
	for range 60 {
		name := prefix + "-" + at.Format("20060102T150405Z")
		path, work = filepath.Join(into, name+ending), filepath.Join(into, ".making-"+name)
		err = os.Mkdir(work, 0o700)
		if err == nil {
			if _, err = os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
				return path, work, at, nil
			}
			err = errors.Join(err, os.Remove(work))
		}
		if err != nil && !errors.Is(err, fs.ErrExist) {
			return "", "", at, err
		}
		at = at.Add(time.Second)
	}
	return "", "", at, fmt.Errorf("%s has too many backups of this minute", into)
}

// list gives all files of a backup but the dump. What an option names outside the folder of the settings counts too.
func list(h *setup.Host, dir string, c *config.Config) (files []one, err error) {
	for _, part := range []struct{ name, dir string }{{setup.ConfigPart, dir}, {setup.PublishedPart, c.Text("settings.directory")}, {setup.KeptPart, c.Text("collector.directory")}} {
		found, err := filesOf(part.name, part.dir)
		if err != nil {
			return nil, err
		}
		files = append(files, found...)
	}
	for _, option := range append([]string{"network.proxy_password_file", "network.ca_file"}, setup.KeyOptions...) {
		path := c.Text(option)
		if rest, inside := strings.CutPrefix(path, dir+"/"); path == "" || inside && slices.ContainsFunc(files, func(f one) bool { return f.name == setup.ConfigPart+"/"+rest }) {
			continue
		}
		switch _, err := os.Stat(path); {
		case err != nil:
			h.Out(fmt.Sprintf("NOTE: %s (%s) is not in the backup, because it cannot be read: %v", path, option, err))
		case slices.Contains(setup.KeyOptions, option):
			files = append(files, one{name: setup.KeysPart + "/" + option, path: path})
		default:
			h.Out(fmt.Sprintf("NOTE: %s (%s) is not in the backup, because it is outside %s. Save it yourself", path, option, dir))
		}
	}
	return files, nil
}

// dumpDatabase lets PostgreSQL write the dump to a file that only root opens. All of it is one moment of the database.
func dumpDatabase(ctx context.Context, h *setup.Host, path string) error {
	port, err := h.Port(ctx)
	if err != nil {
		return err
	}
	return h.ToFile(ctx, path, "runuser", "-u", "postgres", "--", "pg_dump", "--format=custom", "-p", port, "-d", setup.Database)
}

// filesOf lists the files of a folder and of the folders in it. A link to a file counts as the file: tools that manage /etc
// make them. Out of the folder of a service none may lead. What cannot be saved is an error, because a backup without it would
// look whole.
func filesOf(part, dir string) (out []one, err error) {
	dir, err = filepath.EvalSymlinks(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name := strings.TrimPrefix(path, dir+"/")
		if strings.HasPrefix(filepath.Base(name), ".") || part != setup.ConfigPart && !keptFile.MatchString(name) {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			info, err := os.Stat(path)
			if err != nil {
				return fmt.Errorf("%s is a link that leads nowhere. Remove it, or put the file in place: %w", path, err)
			}
			if info.IsDir() {
				return fmt.Errorf("%s is a link to a folder, and a backup cannot hold it. Put the folder itself there", path)
			}
			d = fs.FileInfoToDirEntry(info)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if len(out) == maxFiles {
			return fmt.Errorf("%s has more than %d files: something else is in it", dir, maxFiles)
		}
		f := one{name: part + "/" + name, path: path}
		if part != setup.ConfigPart {
			f.within = dir
		}
		out = append(out, f)
		return nil
	})
	return out, err
}

// keptFile is what a backup has of the published settings, and of the last good ones of the collector: the settings, and the AS
// data that they name. What else the collector keeps, such as templates, stays out: another server has other ones.
var keptFile = regexp.MustCompile(`^(settings\.json|as-data[A-Za-z0-9._-]*\.csv)$`)

// copyFile copies a file and gives the checksum of the copy. A larger one could not be put back.
func copyFile(from one, to string) (string, error) {
	in, err := from.open()
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, hash), io.LimitReader(in, model.MaxSettingsFile+1))
	if n > model.MaxSettingsFile {
		err = fmt.Errorf("it is larger than %d MB, and no settings file is", model.MaxSettingsFile>>20)
	}
	return hex.EncodeToString(hash.Sum(nil)), errors.Join(err, out.Close())
}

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

// Prune removes the oldest backups of a kind that this server made, and keeps some. The one that was made now is one of them,
// also when an older one has a later date in its name: the clock was wrong once.
func Prune(made, kind string, keep int) (removed []string, err error) {
	found, err := filepath.Glob(filepath.Join(filepath.Dir(made), kind+"-"+server()+"-????????T??????Z"+ending))
	if err != nil {
		return nil, err
	}
	found = slices.DeleteFunc(found, func(path string) bool { return path == made })
	slices.Sort(found) // the time is in the name
	for _, path := range found[:max(0, len(found)-keep+1)] {
		if err := os.Remove(path); err != nil {
			return removed, err
		}
		removed = append(removed, path)
	}
	return removed, nil
}
