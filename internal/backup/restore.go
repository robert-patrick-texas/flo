package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/setup"
)

// Open unpacks a backup into a folder and checks each file. Nothing outside the folder is written, whatever the file says.
func Open(path, into string) (*Manifest, error) {
	in, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	zip, err := gzip.NewReader(in)
	if err != nil {
		return nil, fmt.Errorf("%s is not a backup of flo: %w", path, err)
	}
	r := tar.NewReader(zip)
	first, err := r.Next()
	if err != nil || first.Name != manifestName {
		return nil, fmt.Errorf("%s is not a backup of flo: it does not begin with %s", path, manifestName)
	}
	m := new(Manifest)
	if err := json.NewDecoder(io.LimitReader(r, 1<<20)).Decode(m); err != nil {
		return nil, fmt.Errorf("the manifest of %s is damaged: %w", path, err)
	}
	if m.Format != format {
		return nil, fmt.Errorf("%s has format %d, and flo %s reads format %d: use the flo that wrote it, version %s", path, m.Format, flo.Version(), format, m.Version)
	}
	if setup.Newer(m.Version, flo.Version()) {
		return nil, fmt.Errorf("%s comes from flo %s, which is newer than this flo %s. Update first: an older flo cannot read its database", path, m.Version, flo.Version())
	}
	left := map[string]string{}
	for name, want := range m.Files {
		left[name] = want
	}
	for range maxFiles * 4 {
		head, err := r.Next()
		if errors.Is(err, io.EOF) {
			if len(left) > 0 {
				return nil, fmt.Errorf("%s is cut short: %d files are missing", path, len(left))
			}
			return m, nil
		}
		if err != nil {
			return nil, fmt.Errorf("%s is damaged: %w", path, err)
		}
		if err := unpack(r, head, into, left); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		delete(left, head.Name)
	}
	return nil, fmt.Errorf("%s has too many files", path)
}

func unpack(r io.Reader, head *tar.Header, into string, left map[string]string) error {
	want, known := left[head.Name]
	if !known || head.Typeflag != tar.TypeReg || !filepath.IsLocal(head.Name) {
		return fmt.Errorf("it holds %q, which its manifest does not name", head.Name)
	}
	limit := int64(model.MaxSettingsFile)
	if head.Name == dumpName {
		limit = maxFile
	}
	if head.Size > limit {
		return fmt.Errorf("%s is larger than %d MB", head.Name, limit>>20)
	}
	to := filepath.Join(into, head.Name)
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if have, err := sum(to); err != nil || have != want {
		return fmt.Errorf("%s was changed or damaged: its checksum differs (%v)", head.Name, err)
	}
	return nil
}

const (
	arriving = setup.Database + "_restore" // the copy, until it is whole
	leaving  = setup.Database + "_before"  // the database that it takes the place of
)

// Restore puts a backup back. flod goes on: it keeps the settings that it has, and no flow is lost. flo-api and flo-worker
// stop for the time. saved is a backup of the state before, for the way back: also when there is an error.
func Restore(ctx context.Context, h *setup.Host, dir, path string) (m *Manifest, saved string, err error) {
	if err := os.MkdirAll(Directory, 0o700); err != nil {
		return nil, "", err
	}
	work, err := os.MkdirTemp(Directory, ".restore-")
	if err != nil {
		return nil, "", err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(work)) }()
	if m, err = Open(path, work); err != nil {
		return nil, "", err
	}
	c, err := config.Load(filepath.Join(work, "config"))
	if err != nil {
		return nil, "", fmt.Errorf("this release refuses the settings in the backup: %w", err)
	}
	before, err := config.Load(dir)
	if err != nil {
		return nil, "", fmt.Errorf("the settings on this server have a mistake. flo config edit corrects it: %w", err)
	}
	h.Out("saves the state of now")
	if saved, err = Create(ctx, h, dir, before, Directory, "before-restore"); err != nil {
		return nil, "", fmt.Errorf("nothing was changed: %w", err)
	}
	h.Out("reads the settings database of the backup")
	if err := load(ctx, h, filepath.Join(work, dumpName)); err != nil {
		return nil, "", fmt.Errorf("nothing was changed: %w", err)
	}
	ran := []string{}
	for _, unit := range []string{"flo-api.service", "flo-worker.service"} {
		if h.Active(ctx, unit) {
			ran = append(ran, unit)
		}
	}
	if _, err := h.Run(ctx, "systemctl", "stop", "flo-api.service", "flo-worker.service"); err != nil {
		return nil, saved, err
	}
	h.Out("puts the settings in place")
	if err := h.PutBack(work, dir, c, m.Files); err != nil {
		return nil, saved, err
	}
	if err := swap(ctx, h); err != nil {
		return nil, saved, err
	}
	if err := finish(ctx, h, dir, c, ran); err != nil {
		return nil, saved, fmt.Errorf("the backup is in place, but flo does not run on it yet: %w", err)
	}
	return m, saved, nil
}

// load reads the dump into a database of its own. A dump that does not load leaves everything as it was.
func load(ctx context.Context, h *setup.Host, dump string) error {
	if _, err := h.SQL(ctx, "postgres", "DROP DATABASE IF EXISTS "+arriving); err != nil {
		return err
	}
	if _, err := h.SQL(ctx, "postgres", setup.NewDatabase(arriving)); err != nil {
		return err
	}
	port, err := h.Port(ctx)
	if err != nil {
		return err
	}
	err = h.FromFile(ctx, dump, "runuser", "-u", "postgres", "--", "pg_restore", "--exit-on-error", "--single-transaction", "--role=flo", "-p", port, "-d", arriving)
	if err != nil {
		return fmt.Errorf("the settings database of the backup does not load: %w", err)
	}
	return nil
}

// swap gives the copy the name of the settings database, in one step.
func swap(ctx context.Context, h *setup.Host) error {
	_, err := h.SQL(ctx, "postgres", `SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity WHERE datname IN ('`+setup.Database+`', '`+arriving+`') AND pid <> pg_backend_pid();
		DROP DATABASE IF EXISTS `+leaving+`;
		BEGIN; ALTER DATABASE `+setup.Database+` RENAME TO `+leaving+`; ALTER DATABASE `+arriving+` RENAME TO `+setup.Database+`; COMMIT;`)
	if err != nil {
		return fmt.Errorf("the settings database cannot take its place: somebody may be connected to it: %w", err)
	}
	return nil
}

// finish raises the numbers before any service starts: stored flows have numbers that the older copy would give out again.
func finish(ctx context.Context, h *setup.Host, dir string, c *config.Config, ran []string) error {
	if err := h.Databases(ctx, dir, c); err != nil {
		return err
	}
	if _, err := h.Sockets(ctx, c); err != nil { // for the next start: the sockets that are open stay open
		return err
	}
	h.Out("raises the numbers above those of the stored flows")
	done, err := h.Database(ctx, dir, setup.Task{Raise: true})
	if err != nil {
		return err
	}
	if done.Did != "" {
		h.Out(done.Did)
	}
	if _, err := h.SQL(ctx, "postgres", "DROP DATABASE IF EXISTS "+leaving); err != nil {
		return err
	}
	if h.Active(ctx, "flod.service") {
		ran = slices.Insert(ran, 0, "flod.service") // for the options that came back. The sockets keep what arrives
	}
	for _, unit := range ran {
		if _, err := h.Run(ctx, "systemctl", "restart", unit); err != nil {
			return fmt.Errorf("%s does not start: journalctl -u %s says why: %w", unit, strings.TrimSuffix(unit, ".service"), err)
		}
	}
	return nil
}
