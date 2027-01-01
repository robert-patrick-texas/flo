package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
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
	"github.com/robert-patrick-texas/flo/internal/auth"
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

// rightName says whether flo gives a file such a name. A name such as config/../cron.d/x would leave its folder later, and an
// option in the backup can say that any folder is the one of the published settings.
func rightName(name string) bool {
	part, rest, inside := strings.Cut(name, "/")
	switch {
	case name != filepath.Clean(name) || !filepath.IsLocal(name):
		return false
	case !inside:
		return name == dumpName
	case part == setup.ConfigPart:
		return true
	case part == setup.KeysPart:
		return slices.Contains(setup.KeyOptions, rest)
	}
	return (part == setup.PublishedPart || part == setup.KeptPart) && keptFile.MatchString(rest)
}

func unpack(r io.Reader, head *tar.Header, into string, left map[string]string) error {
	want, known := left[head.Name]
	if !known || head.Typeflag != tar.TypeReg {
		return fmt.Errorf("it holds %q, which its manifest does not name", head.Name)
	}
	if !rightName(head.Name) {
		return fmt.Errorf("it holds %q, which flo never saves: do not trust this file", head.Name)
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

// leaving is the database that the copy takes the place of.
const leaving = setup.Database + "_before"

// keptBefore is how many states before a restore stay. Each one holds all passwords and keys.
const keptBefore = 5

// unpacked begins the name of the folder in which a restore reads its backup.
const unpacked = ".restore-"

// restoring is one restore on its way.
type restoring struct {
	h    *setup.Host
	dir  string // of config.toml
	work string // where the backup lies unpacked
	m    *Manifest
	c    *config.Config // of the backup, right for this server
	ran  []string       // the services to start again
	back []string       // accounts that cannot sign in now, and can with the backup

	sockets error // why flows do not arrive on the addresses of the backup
}

// Restore puts a backup back. flod goes on: it keeps the settings that it has, and no flow is lost. flo-api and flo-worker
// stop for the time. saved is a backup of the state before, for the way back: also when there is an error.
func Restore(ctx context.Context, h *setup.Host, dir, path string) (m *Manifest, saved string, err error) {
	if err := os.MkdirAll(Directory, 0o700); err != nil {
		return nil, "", err
	}
	work, err := os.MkdirTemp(Directory, unpacked)
	if err != nil {
		return nil, "", err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(work)) }()
	r := &restoring{h: h, dir: dir, work: work}
	if r.m, err = Open(path, work); err != nil {
		return nil, "", err
	}
	before, err := config.Load(dir)
	if err != nil {
		return nil, "", fmt.Errorf("the settings on this server have a mistake. flo config edit corrects it: %w", err)
	}
	if r.c, err = h.Fit(ctx, work, r.m.Files); err != nil {
		return nil, "", fmt.Errorf("nothing was changed: %w", err)
	}
	h.Out("saves the current state")
	if saved, err = Create(ctx, h, dir, before, Directory, BeforeRestore); err != nil {
		return nil, "", fmt.Errorf("nothing was changed: %w", err)
	}
	if err := r.prepare(ctx); err != nil {
		return nil, "", fmt.Errorf("nothing was changed: %w", err)
	}
	ctx = context.WithoutCancel(ctx) // half of it is worse than a minute more
	if err := r.replace(ctx); err != nil {
		return nil, saved, fmt.Errorf("the restore stopped half way. %s stand still until a restore ends well: %w", strings.Join(stopped, " and "), err)
	}
	if len(r.back) > 0 {
		h.Out("NOTE: these accounts have back what somebody took from them after the backup. It is the right to sign in, a higher role or an older password: " + strings.Join(r.back, ", ") + ". Look at each one under Admin, Users. To stop one: flo user disable NAME")
	}
	if err := h.Nights(ctx, r.c); err != nil {
		h.Out("NOTE: the nightly updates keep their old time. sudo flo setup gives them the one of the backup: " + err.Error())
	}
	if r.sockets != nil {
		return nil, saved, fmt.Errorf("the backup is in place and flo runs, but not on the addresses for flows that are in it: %w", r.sockets)
	}
	if _, err := Prune(saved, BeforeRestore, keptBefore); err != nil {
		h.Out("NOTE: the older states before a restore cannot be removed: " + err.Error())
	}
	return r.m, saved, nil
}

// stopped are the services that stand still during a restore.
var stopped = []string{"flo-api.service", "flo-worker.service"}

// stoppedFile keeps their names from a restore that failed, for the next one. After a restart of the server they run anyway.
const stoppedFile = "/run/flo-restore-stopped"

// prepare does all that can fail while the database of now is still in its place. The numbers go up in the copy: so no older
// database is ever in force without that, whatever stops the restore later.
func (r *restoring) prepare(ctx context.Context) (err error) {
	h := r.h
	h.Out("reads the settings database of the backup")
	if err := load(ctx, h, filepath.Join(r.work, dumpName)); err != nil {
		return err
	}
	kept, err := h.Read(stoppedFile)
	if err != nil {
		return err
	}
	var now []string
	for _, unit := range stopped {
		if h.Runs(ctx, unit) {
			now = append(now, unit)
		} else if !slices.Contains(strings.Fields(kept), unit) {
			continue
		}
		r.ran = append(r.ran, unit)
	}
	defer func() {
		if err == nil {
			return
		}
		ctx := context.WithoutCancel(ctx)
		_, dropErr := h.SQL(ctx, "postgres", "DROP DATABASE IF EXISTS "+setup.Arriving)
		err = errors.Join(err, dropErr, start(ctx, h, now), os.WriteFile(stoppedFile, []byte(kept), 0o600))
	}()
	if err := os.WriteFile(stoppedFile, []byte(strings.Join(r.ran, "\n")), 0o600); err != nil {
		return err
	}
	if _, err := h.Run(ctx, "systemctl", append([]string{"stop"}, stopped...)...); err != nil {
		return err
	}
	h.Out("ends all sessions, and the tokens that ended since the backup")
	if err := r.keepEnded(ctx); err != nil {
		return err
	}
	h.Out("raises the numbers above those of the stored flows")
	_, err = h.Database(ctx, r.dir, setup.Task{Raise: true, Copy: setup.Arriving})
	return err
}

// keepEnded ends in the copy what has ended in the database of now: sessions and tokens. A rebuild that has begun comes along.
func (r *restoring) keepEnded(ctx context.Context) error {
	statements, err := r.h.SQL(ctx, setup.Database, auth.AfterOlder("flo restore of the backup of "+r.m.At.Format(time.RFC3339)))
	if err != nil {
		return err
	}
	back, err := r.h.SQL(ctx, setup.Arriving, statements)
	r.back = strings.Fields(back)
	return err
}

func start(ctx context.Context, h *setup.Host, units []string) error {
	for _, unit := range units {
		if _, err := h.Run(ctx, "systemctl", "restart", unit); err != nil {
			return fmt.Errorf("%s does not start: journalctl -u %s says why: %w", unit, strings.TrimSuffix(unit, ".service"), err)
		}
	}
	return nil
}

// load reads the dump into a database of its own. A dump that does not load leaves everything as it was.
func load(ctx context.Context, h *setup.Host, dump string) error {
	if _, err := h.SQL(ctx, "postgres", "DROP DATABASE IF EXISTS "+setup.Arriving); err != nil {
		return err
	}
	if _, err := h.SQL(ctx, "postgres", setup.NewDatabase(setup.Arriving)); err != nil {
		return err
	}
	port, err := h.Port(ctx)
	if err != nil {
		return err
	}
	err = h.FromFile(ctx, dump, "runuser", "-u", "postgres", "--", "pg_restore", "--exit-on-error", "--single-transaction", "--role=flo", "-p", port, "-d", setup.Arriving)
	if err != nil {
		return fmt.Errorf("the settings database of the backup does not load: %w", err)
	}
	return nil
}

// swap gives the copy the name of the settings database, in one step. The state before is in a file already.
func swap(ctx context.Context, h *setup.Host) error {
	_, err := h.SQL(ctx, "postgres", `SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity WHERE datname IN ('`+setup.Database+`', '`+setup.Arriving+`') AND pid <> pg_backend_pid();
		DROP DATABASE IF EXISTS `+leaving+`;
		BEGIN; ALTER DATABASE `+setup.Database+` RENAME TO `+leaving+`; ALTER DATABASE `+setup.Arriving+` RENAME TO `+setup.Database+`; COMMIT;
		DROP DATABASE `+leaving+` WITH (FORCE);`)
	if err != nil {
		return fmt.Errorf("the settings database cannot take its place: somebody may be connected to it: %w", err)
	}
	return nil
}

// replace puts the backup in place, and starts what ran.
func (r *restoring) replace(ctx context.Context) error {
	h := r.h
	h.Out("puts the settings in place")
	if err := h.Folders(ctx, r.c); err != nil {
		return err
	}
	if err := h.PutBack(r.work, r.dir, r.c, r.m.Files); err != nil {
		return err
	}
	if err := swap(ctx, h); err != nil {
		return err
	}
	c, err := config.Load(r.dir) // from now on, messages name the files that a person can edit
	if err != nil {
		return err
	}
	if err := h.Databases(ctx, r.dir, c); err != nil {
		return err
	}
	done, err := h.Database(ctx, r.dir, setup.Task{Raise: true}) // once more: flows came meanwhile, and this publishes
	if err != nil {
		return err
	}
	if done.Did != "" {
		h.Out(done.Did)
	}
	// flod needs the options that came back. The sockets keep what arrives, unless the backup has other addresses. When those do
	// not open, flod goes on with the ones of before, and so does the rest.
	var opened bool
	opened, r.sockets = h.OpenSockets(ctx, c)
	if !opened && h.Runs(ctx, "flod.service") {
		if err := start(ctx, h, []string{"flod.service"}); err != nil {
			return err
		}
	}
	if err := start(ctx, h, r.ran); err != nil {
		return err
	}
	if err := os.Remove(stoppedFile); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
