package settings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/category"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// versionsWhole is how many published versions keep their content.
const versionsWhole = 50

// build makes the settings from the tables, as they are in this transaction.
func (tx *Tx) build(ctx context.Context) (*model.Settings, []model.RangeConflict, error) {
	n := &model.Settings{Format: model.SettingsFormat}
	since := time.Now().Add(-tx.s.o.Keep())
	if err := tx.plain(ctx, n, since); err != nil {
		return nil, nil, err
	}
	numbers, err := tx.provided(ctx, n, since)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.defined(ctx, n, numbers, since); err != nil {
		return nil, nil, err
	}
	if n.CheckLimits, _, err = checkLimits(ctx, tx); err != nil {
		return nil, nil, err
	}
	if err := tx.connected(ctx, n); err != nil {
		return nil, nil, err
	}
	conflicts, err := tx.mergeAll(ctx, n, since)
	return n, conflicts, err
}

// same compares what two versions say, without their numbers.
func same(a, b *model.Settings) (bool, error) {
	x, y := *a, *b
	x.Version, y.Version, x.PublishedAt, y.PublishedAt = 0, 0, time.Time{}, time.Time{}
	one, err := json.Marshal(x)
	if err != nil {
		return false, err
	}
	two, err := json.Marshal(y)
	return bytes.Equal(one, two), err
}

// make adds the version that the change gives, when it differs from what is there. Its file is written beside the published one: so
// a disk without space stops the change. It gets into its place only when the change is saved (putFile): the collector must never count flows
// by settings that nobody has, or give them numbers that go to another thing later.
func (tx *Tx) make(ctx context.Context, p *Preview, dry bool) error {
	n, conflicts, err := tx.build(ctx)
	if err != nil {
		return err
	}
	// flod refuses settings whose groups or rules lead nowhere, and a flod that starts with them does not start.
	if _, err := category.New(n); err != nil {
		return apitypes.NotPossible("The collector cannot use these settings: "+err.Error()+".", "Correct the group or the rule that it names.")
	}
	if !dry {
		if err := tx.keepConflicts(ctx, conflicts); err != nil {
			return err
		}
	}
	equal, err := same(p.Before, n)
	if err != nil {
		return err
	}
	if equal && !tx.force && p.Before.Version != 0 {
		return nil
	}
	p.After = n
	if dry {
		n.Version = p.Before.Version
		return nil
	}
	if err := tx.restrictViews(ctx, n); err != nil {
		return err
	}
	p.describe(tx, false)
	n.PublishedAt = time.Now().UTC().Truncate(time.Millisecond)
	err = tx.QueryRow(ctx, "INSERT INTO settings_version (at, account_id, actor, summary, restores) VALUES ($1, $2, $3, $4, $5) RETURNING version",
		n.PublishedAt, tx.Who.ID(), tx.Who.Shown(), p.Summary, tx.restores).Scan(&n.Version)
	if err != nil {
		return err
	}
	p.Version = n.Version
	raw, err := json.Marshal(n)
	if err != nil {
		return err
	}
	if len(raw) > model.MaxSettingsFile {
		return apitypes.NotPossible("The settings are larger than the collector can read.", "Leave out ranges that lie inside a larger one with the same facts.")
	}
	if err := tx.keep(ctx, n.Version, raw); err != nil {
		return err
	}
	tx.raw = raw
	if _, err := model.WriteBeside(tx.s.file(), raw, 0o640); err != nil {
		why := "the file cannot be written"
		if n, ok := errors.AsType[syscall.Errno](err); ok {
			why = n.Error() // without the path
		}
		return fmt.Errorf("%w (%w)", apitypes.Problem{Code: "not_published", Status: http.StatusServiceUnavailable, Title: "The settings cannot be published, so nothing was changed: " + why + ".",
			Next: "Someone who runs the server must put that right. Then try again."}, err)
	}
	return nil
}

// putFile publishes a version that is saved. A newer one is published by its own change.
func (s *Store) putFile(ctx context.Context, version uint32, raw []byte) error {
	return pgx.BeginFunc(ctx, s.db, func(db pgx.Tx) error {
		if _, err := lock(ctx, db); err != nil {
			return err
		}
		var newest uint32
		if err := db.QueryRow(ctx, "SELECT max(version) FROM settings_version").Scan(&newest); err != nil || newest != version {
			return err
		}
		return model.WriteFile(s.file(), raw, 0o640)
	})
}

// keep stores the content of a version, and drops that of the oldest one.
func (tx *Tx) keep(ctx context.Context, version uint32, raw []byte) error {
	file, err := pack(raw)
	if err != nil {
		return err
	}
	rows, err := tx.snapshot(ctx)
	if err != nil {
		return err
	}
	source, err := pack(rows)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE settings_version SET file = $2, source = $3 WHERE version = $1", version, file, source); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "UPDATE settings_version SET file = NULL, source = NULL WHERE file IS NOT NULL AND version <= (SELECT version FROM settings_version ORDER BY version DESC OFFSET $1 LIMIT 1)", versionsWhole)
	return err
}

// Finish makes the published file and the newest version agree. flo-worker calls it at its start and each minute, and
// flo-api at its start. It says what it did, or "".
func (s *Store) Finish(ctx context.Context) (string, error) {
	did := ""
	_, err := s.Change(ctx, audit.System, false, func(ctx context.Context, tx *Tx) error {
		file, err := os.ReadFile(s.file())
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("the published settings cannot be read: %w", err)
		}
		newest := s.Current().Version // Change has just read it
		var there model.Settings
		if json.Unmarshal(file, &there) == nil && there.Version > newest {
			// The collector may use it already, and takes only a newer one. So the settings go out again with a higher number.
			did, tx.publish, tx.force = fmt.Sprintf("The settings file has version %d, and the database knows only %d. They were published again, with a higher number.", there.Version, newest), true, true
			tx.Say("Published again: the file was newer than the database.")
			_, err := tx.Exec(ctx, "SELECT setval(pg_get_serial_sequence('settings_version', 'version'), greatest($1, (SELECT last_value FROM settings_version_version_seq)))", int64(there.Version))
			return err
		}
		if newest == 0 {
			did, tx.publish = "The first settings were published.", true
			tx.Say("The first settings.")
			return nil
		}
		raw, err := stored(ctx, tx, "file", newest)
		if err != nil {
			return err
		}
		if bytes.Equal(raw, file) {
			return nil
		}
		did = fmt.Sprintf("The settings file was missing or old. Version %d was written again.", newest)
		return model.WriteFile(s.file(), raw, 0o640)
	})
	if err != nil {
		return "", err
	}
	return did, nil
}

// Republish publishes what time has changed: a range that expired, or an ended one that no summary knows any more.
// flo-worker calls it each hour. Nothing happens when nothing changed.
func (s *Store) Republish(ctx context.Context) (*Preview, error) {
	return s.Change(ctx, audit.System, false, func(_ context.Context, tx *Tx) error {
		tx.publish = true
		tx.Say("Ranges that have expired are gone.")
		return nil
	})
}

// Versions gives the published versions, newest first. loaded is the one that the collector uses, or 0.
func (s *Store) Versions(ctx context.Context, who audit.Actor, cursor string, limit int, loaded uint32) (*apitypes.SettingsVersionList, error) {
	if err := Check(who.Viewer, "listSettingsVersions"); err != nil {
		return nil, err
	}
	if limit < 1 || limit > maxPage {
		limit = usualPage
	}
	before := int64(1 << 40)
	if cursor != "" {
		n, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil {
			return nil, apitypes.BadCursor()
		}
		before = n
	}
	out := &apitypes.SettingsVersionList{}
	if err := s.db.QueryRow(ctx, "SELECT count(*) FROM settings_version").Scan(&out.Total); err != nil {
		return nil, err
	}
	var err error
	out.Items, err = list[apitypes.SettingsVersion](ctx, s.db, `SELECT to_jsonb(q) FROM (SELECT version, at, actor AS "by", summary, restores, source IS NOT NULL AS can_restore, version = @loaded AS loaded
		FROM settings_version WHERE version < @before::bigint ORDER BY version DESC LIMIT @limit) q`, pgx.NamedArgs{"before": before, "limit": limit + 1, "loaded": int64(loaded)})
	if err != nil {
		return nil, err
	}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		out.Next = strconv.FormatInt(out.Items[limit-1].Version, 10)
	}
	return out, nil
}
