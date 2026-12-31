package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// changeLock is the one lock of every change of the settings. internal/migrate has another number.
const changeLock = 7_035_112

// Tx is one change, or many that belong together. Everything in it is kept, or nothing.
type Tx struct {
	pgx.Tx
	Who audit.Actor
	// Source is the word of the system that this change comes from, such as hirdir. "" is a person, in flo.
	Source string

	s         *Store
	dry       bool
	publish   bool   // the published file may differ
	force     bool   // publish again, also when nothing differs
	raw       []byte // the file of the new version
	restores  *uint32
	later     []func(context.Context) error                   // the history of what a restore changed
	published func(ctx context.Context, version uint32) error // see AtEnd
	said      []string
	warnings  []string
	approval  string
	usedBy    []apitypes.Ref
	servers   map[int64]bool // an import changed their public addresses: see changedServers
}

// Say adds to the summary of the version, such as "Import of ranges.csv: 12 added, 3 changed".
func (tx *Tx) Say(format string, args ...any) {
	tx.said = append(tx.said, fmt.Sprintf(format, args...))
}

// Warn adds to what a person should look at before saving.
func (tx *Tx) Warn(format string, args ...any) {
	if text := fmt.Sprintf(format, args...); len(tx.warnings) < maxWarnings && !slices.Contains(tx.warnings, text) {
		tx.warnings = append(tx.warnings, text)
	}
}

const maxWarnings = 50

// NeedsApproval says why a second yes is needed.
func (tx *Tx) NeedsApproval(why string) { tx.approval = why }

func (tx *Tx) source() string {
	if tx.Source == "" {
		return "flo"
	}
	return tx.Source
}

// Publish asks for a new version, for a change that the importer wrote itself.
func (tx *Tx) Publish() { tx.publish = true }

// AtEnd does work at the end of this change, still in its transaction, with the new version of the settings. 0: there is none.
func (tx *Tx) AtEnd(do func(ctx context.Context, version uint32) error) { tx.published = do }

// Preview is what a change does. Effect has no figures of traffic: the API asks the query layer for them, with Ranges.
type Preview struct {
	apitypes.Effect
	Before, After *model.Settings
	Ranges        []uint32 // the numbers in Before whose stored flows the change touches
	Own           []uint32 // those of them that change or go, and are not only around a new range
	Fresh         []Fresh  // the new ranges
	Version       uint32   // 0: nothing was published
}

// Fresh is a new range. The stored flows of its addresses have the number of the range around it.
type Fresh struct {
	Prefix netip.Prefix
	Around uint32
}

// Change does the work in one transaction, and publishes the settings when they differ. With dry, nothing is kept.
func (s *Store) Change(ctx context.Context, who audit.Actor, dry bool, work func(context.Context, *Tx) error) (*Preview, error) {
	db, err := s.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("the settings database does not answer: %w", err)
	}
	defer func() { _ = db.Rollback(context.WithoutCancel(ctx)) }() // after a commit it does nothing
	number, err := lock(ctx, db)
	if err != nil {
		return nil, err
	}
	tx := &Tx{Tx: db, Who: who, s: s, dry: dry, servers: map[int64]bool{}}
	before, err := s.newest(ctx, tx)
	if err != nil {
		return nil, err
	}
	if err := work(ctx, tx); err != nil {
		return nil, err
	}
	if len(tx.servers) > 0 { // only now: an import can end an address and bring it again
		if err := tx.changedServers(ctx); err != nil {
			return nil, err
		}
	}
	p := &Preview{Before: before, After: before}
	if tx.publish {
		if err := tx.make(ctx, p, dry); err != nil {
			return nil, err
		}
	}
	if p.Version > 0 { // a version that is saved is published too, so a browser that goes away stops nothing any more
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(context.WithoutCancel(ctx), longestEnd)
		defer stop()
	}
	if tx.published != nil {
		if err := tx.published(ctx, p.Version); err != nil {
			return nil, err
		}
	}
	p.describe(tx, dry)
	if dry {
		return p, nil
	}
	if err := db.Commit(ctx); err != nil {
		if saved, unknown := s.saved(ctx, number); unknown != nil {
			return nil, apitypes.Problem{Code: "database_away", Status: http.StatusServiceUnavailable, Title: "The settings database went away, and it is not known whether your change was saved.", Next: "Open the page again, and look before you repeat it."}
		} else if !saved {
			return nil, fmt.Errorf("the change was not saved: %w", explain(err, "thing", nil))
		}
	}
	if p.Version > 0 {
		s.use(p.After)
		if s.putFile(ctx, p.Version, tx.raw) != nil {
			p.Warnings = append(p.Warnings, "The change is saved, and the collector gets it a little later: flo-worker publishes it within a minute, when the settings database answers.")
		}
	}
	return p, nil
}

// lock waits for the turn of a change, and gives the number of its transaction. Whoever waits for too long is told so.
func lock(ctx context.Context, db pgx.Tx) (number string, err error) {
	if _, err = db.Exec(ctx, "SET LOCAL lock_timeout = '15s'"); err == nil {
		err = db.QueryRow(ctx, "SELECT pg_current_xact_id()::text, pg_advisory_xact_lock($1)", changeLock).Scan(&number, nil)
	}
	return number, explain(err, "", nil)
}

// saved says how a change ended whose COMMIT has no good answer: the connection may have broken after PostgreSQL saved it.
// Whoever gets the lock knows that the change has ended.
func (s *Store) saved(ctx context.Context, number string) (yes bool, err error) {
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), longestEnd)
	defer stop()
	err = pgx.BeginFunc(ctx, s.db, func(db pgx.Tx) error {
		if _, err := lock(ctx, db); err != nil {
			return err
		}
		return db.QueryRow(ctx, "SELECT pg_xact_status($1::text::xid8) = 'committed'", number).Scan(&yes)
	})
	return yes, err
}

// longestEnd is how long the end of a change may take, from its file on.
const longestEnd = 30 * time.Second

func (p *Preview) describe(tx *Tx, dry bool) {
	p.Warnings, p.UsedBy, p.NeedsApproval = []string{}, []apitypes.Ref{}, tx.approval
	p.Warnings = append(p.Warnings, tx.warnings...)
	p.UsedBy = append(p.UsedBy, tx.usedBy[:min(len(tx.usedBy), maxUsers)]...)
	said := tx.said
	if dry && p.After != p.Before {
		said = append(said, p.compare()...)
	}
	if len(p.Warnings) > maxWarnings {
		p.Warnings = p.Warnings[:maxWarnings]
	}
	p.Summary = strings.Join(said, " ")
	if p.Summary == "" {
		p.Summary = "Nothing changes."
	}
}

// try does a part of the change that may fail by itself: then only that part is undone, and the rest goes on. PostgreSQL
// takes nothing more in a transaction after an error, unless it goes back to a savepoint.
func (tx *Tx) try(ctx context.Context, do func() error) error {
	outer, was := tx.Tx, *tx
	part, err := outer.Begin(ctx)
	if err != nil {
		return err
	}
	tx.Tx = part
	if err := do(); err != nil {
		*tx = was
		return errors.Join(err, part.Rollback(ctx))
	}
	tx.Tx = outer
	return part.Commit(ctx)
}

// Enqueue adds work for flo-worker, and gives the ID of the job. It is seen when the change is saved. A job with the
// same key that waits or runs is enough: then its ID comes back.
func (tx *Tx) Enqueue(ctx context.Context, kind string, input any, key string) (int64, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return 0, err
	}
	var id int64
	var unique, actor *string // actor is the one who asked for it, also root and a token, which have no account
	if tx.Who.Key != audit.System.Key {
		actor = new(tx.Who.Shown())
	}
	if key != "" {
		unique = &key
		err := tx.QueryRow(ctx, "SELECT id FROM job WHERE kind = $1 AND unique_key = $2 AND state IN ('waiting', 'running')", kind, key).Scan(&id)
		if err == nil && actor != nil { // routine work that a person asks for too is that person's from now on
			_, err = tx.Exec(ctx, "UPDATE job SET created_by = $2, actor = $3 WHERE id = $1 AND num_nonnulls(created_by, actor) = 0", id, tx.Who.ID(), actor)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return id, err
		}
	}
	err = tx.QueryRow(ctx, "INSERT INTO job (kind, input, unique_key, created_by, actor) VALUES ($1, $2, $3, $4, $5) RETURNING id", kind, raw, unique, tx.Who.ID(), actor).Scan(&id)
	return id, err
}
