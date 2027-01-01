package imports

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/ClickHouse/ch-go/chpool"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/jobs"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/secret"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// Options say what Imports works with. flo-api needs only the first four and Files: it never opens a secret, and reads no source.
type Options struct {
	DB     *pgxpool.Pool
	Store  *settings.Store
	Folder string     // settings.directory
	Stop   func() int // worker.stop_percent

	Opener  *secret.Opener
	OpenErr error                                                                       // why there is no Opener
	Files   map[string]func(ctx context.Context, content []byte) (*model.Import, error) // of files that are no CSV, by the kind of the import
	Sources map[string]func(Source) (model.Importer, error)                             // of other systems, by the kind of the source
	CAFile  string                                                                      // network.ca_file
	Flows   func(context.Context) (*chpool.Pool, error)                                 // the flow database, for the figures of a plan
}

// Source is a connected system, with its secret open. It never goes into a log.
type Source struct {
	ID                        int64
	Kind, Name, Address, User string
	Options                   map[string]any
	Secret                    string
}

// Imports plans and applies. It is safe for several goroutines.
type Imports struct {
	o      Options
	speeds speeds
}

// New makes one that also reads hirdir and vakr.
func New(o Options) *Imports {
	i := &Imports{o: o, speeds: speeds{most: vakrDetails, without: map[string]time.Time{}}}
	i.o.Sources = map[string]func(Source) (model.Importer, error){}
	maps.Copy(i.o.Sources, o.Sources)
	return i
}

// errMistakes takes a change back: one mistake stops all of an import.
var errMistakes = errors.New("the import has mistakes")

// run does what an import says, and gives the plan of it. dry takes it all back. more goes into the same transaction.
func (i *Imports) run(ctx context.Context, who audit.Actor, from origin, ch choice, d *data, dry bool, more func(context.Context, *settings.Tx) error) (*apitypes.ImportPlan, *settings.Preview, error) {
	plan, unread := newPlan(), map[int64]bool{}
	for _, m := range d.Mistakes { // the rest of the file is tried all the same: a person sees all mistakes at once
		plan.Mistakes, unread[m.Line], dry = append(plan.Mistakes, m), true, true
	}
	c := &change{store: i.o.Store, from: from, choice: ch, dry: dry, stop: i.o.Stop(), plan: plan, unread: unread, noted: map[string][]string{}}
	p, err := i.o.Store.Change(ctx, who, dry, func(ctx context.Context, tx *settings.Tx) error {
		c.tx, tx.Source = tx, from.kind
		tx.Say("Import of %s.", from.name)
		if err := c.write(ctx, d, i.o.Folder); err != nil {
			return err
		}
		if len(plan.Mistakes) > 0 {
			return errMistakes
		}
		tx.Say("%s.", format.Changes(plan.Added, plan.Changed, plan.Removed))
		if !dry {
			if err := c.keepConflicts(ctx); err != nil {
				return err
			}
		}
		if more != nil {
			return more(ctx, tx)
		}
		return nil
	})
	if errors.Is(err, errMistakes) {
		slices.SortStableFunc(plan.Mistakes, func(a, b apitypes.FieldProblem) int { return cmp.Compare(a.Line, b.Line) })
		plan.Effect.Summary = "Nothing changes: the file has mistakes."
		return plan, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	c.finish(p, d)
	d.leftBehind = c.leftBehind
	return plan, p, nil
}

// write goes from what others name to what names it.
func (c *change) write(ctx context.Context, d *data, folder string) error {
	for _, step := range []func() error{
		func() error { return c.rekey(ctx, d.replaces) },
		func() error { return c.sites(ctx, d.Sites) },
		func() error { return c.organizations(ctx, d.Organizations) },
		func() error { return c.routers(ctx, d.Routers) },
		func() error { return c.interfaces(ctx, d.Interfaces) },
		func() error { return c.circuits(ctx, d.Circuits) },
		func() error { return c.ranges(ctx, d.entries) },
		func() error { return c.watchList(ctx, d.watched) },
		func() error { return c.labels(ctx, d.Labels) },
		func() error { return c.servers(ctx, d.Servers) },
		func() error { return c.namedServers(ctx, d.named) },
		func() error { return c.connections(ctx, d.connections) },
		func() error { return c.hosts(ctx, d.hosts) },
		func() error { return c.providers(ctx, d.Providers) },
		func() error { return c.asData(ctx, d.AS, folder) },
	} {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// finish puts into the plan what is known only at the end: the effect, the warnings, and why a person must say yes.
func (c *change) finish(p *settings.Preview, d *data) {
	c.plan.Effect = p.Effect
	var all []string
	warn := func(text string) {
		if text != "" {
			all = append(all, text)
		}
	}
	for _, text := range d.notes {
		warn(text)
	}
	for _, remark := range slices.Sorted(maps.Keys(c.noted)) {
		at := strings.LastIndex(remark, "%s") // before it the name of a source may stand, with any character
		warn(remark[:at] + names(c.noted[remark]) + remark[at+2:])
	}
	for _, why := range c.leftBehind {
		warn(why)
	}
	if p.After != nil {
		warn(outsiders(d.entries, p.After))
	}
	warn(shown(d))
	c.plan.Effect.Warnings = fewer(append(c.plan.Effect.Warnings, all...))
	why := c.approval
	if len(c.first) > 0 {
		why = append(why, fmt.Sprintf("flo pairs these with %s for the first time, and a person confirms that: %s.", c.from.name, names(c.first)))
	}
	if p.NeedsApproval != "" {
		why = append(why, p.NeedsApproval)
	}
	c.plan.Effect.NeedsApproval = strings.Join(why, " ")
}

const maxPlanWarnings = 100

// fewer cuts a list of warnings to what a plan holds, and says so: whoever approves it must know that there is more.
func fewer(list []string) []string {
	if len(list) <= maxPlanWarnings {
		return list
	}
	const kept = maxPlanWarnings - 1
	return append(list[:kept:kept], fmt.Sprintf("%d more remarks have no room here.", len(list)-kept))
}

// keepConflicts makes the list of things on which this source and a higher one disagree. One that a person accepted stays so while
// both say the same.
func (c *change) keepConflicts(ctx context.Context) error {
	if c.from.file {
		return nil
	}
	list := c.conflicts[:min(len(c.conflicts), maxConflicts)]
	columns := make([][]string, 6)
	for _, x := range list {
		for j, v := range []string{x.kind, x.object, x.field, x.winner, x.winnerValue, x.loserValue} {
			columns[j] = append(columns[j], v)
		}
	}
	const given = "unnest($1::text[], $2::text[], $3::text[], $4::text[], $5::text[], $6::text[]) AS n (kind, object, field, winner, winner_value, loser_value)"
	args := []any{columns[0], columns[1], columns[2], columns[3], columns[4], columns[5], c.from.name}
	if _, err := c.tx.Exec(ctx, "DELETE FROM conflict c WHERE c.kind <> 'range' AND c.loser_source = $7 AND NOT EXISTS (SELECT FROM "+given+" WHERE (n.kind, n.object, n.field) = (c.kind, c.object, c.field))", args...); err != nil {
		return err
	}
	const same = "(conflict.winner_value, conflict.loser_value) IS NOT DISTINCT FROM (EXCLUDED.winner_value, EXCLUDED.loser_value)"
	_, err := c.tx.Exec(ctx, `INSERT INTO conflict (kind, object, field, winner_source, winner_value, loser_source, loser_value)
		SELECT DISTINCT ON (kind, object, field) kind, object, field, winner, winner_value, $7, loser_value FROM `+given+`
		ON CONFLICT (kind, object, field, loser_source) DO UPDATE SET winner_source = EXCLUDED.winner_source, winner_value = EXCLUDED.winner_value, loser_value = EXCLUDED.loser_value,
			accepted_at = CASE WHEN `+same+` THEN conflict.accepted_at END, accepted_by = CASE WHEN `+same+` THEN conflict.accepted_by END`, args...)
	return err
}

// Kinds gives the jobs of this package.
func (i *Imports) Kinds() map[string]model.JobFunc {
	return map[string]model.JobFunc{readJob: i.readSource, checkJob: func(ctx context.Context, input []byte, progress func(float64)) (any, error) {
		out, err := i.check(ctx, input, progress)
		return out, jobs.IfAway(err)
	}}
}

const (
	checkJob = "import-check"
	readJob  = "read-source"
)

// Begin adds a job for each file that waits for its check, and for each source whose time has come. flo-worker calls it again and
// again. A source without an address is only for files, but for a list that its provider publishes. A run from the future does not count:
// the clock was ahead then.
func (i *Imports) Begin(ctx context.Context) error {
	if err := i.refuse(ctx); err != nil {
		return err
	}
	if _, err := i.o.DB.Exec(ctx, `INSERT INTO job (kind, input, unique_key, created_by, actor) SELECT $1, jsonb_build_object('import', id), id::text, account_id, actor FROM import WHERE state = 'checking' ON CONFLICT DO NOTHING`, checkJob); err != nil {
		return err
	}
	kinds := []string{hirdirKind, vakrKind}
	for kind := range i.o.Sources {
		kinds = append(kinds, kind)
	}
	_, err := i.o.DB.Exec(ctx, `INSERT INTO job (kind, input, unique_key) SELECT $1, jsonb_build_object('source', id), id::text FROM source
		WHERE deleted_at IS NULL AND disabled_at IS NULL AND kind = ANY($2) AND (address <> '' OR kind = 'provider') AND (last_run_at IS NULL OR last_run_at NOT BETWEEN now() - make_interval(mins => every_minutes) AND now()) ON CONFLICT DO NOTHING`, readJob, kinds)
	return err
}

// refuse ends the imports whose check failed for good, whatever the cause: else the same check would begin again and again.
func (i *Imports) refuse(ctx context.Context) error {
	rows, err := i.o.DB.Query(ctx, `SELECT DISTINCT ON (i.id) i.id, coalesce(j.error, 'Someone stopped the check of this file.') FROM import i JOIN job j ON j.kind = $1 AND j.unique_key = i.id::text AND j.state IN ('failed', 'cancelled')
		WHERE i.state = 'checking' ORDER BY i.id, j.id DESC`, checkJob)
	if err != nil {
		return err
	}
	type failed struct {
		ID    int64
		Error string
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[failed])
	if err != nil {
		return err
	}
	for _, x := range list {
		if err := i.save(ctx, x.ID, "refused", wrongFile(x.Error)); err != nil {
			return err
		}
	}
	return nil
}

// BeginEvery is how often flo-worker calls Begin: a person waits for the check of a file.
const BeginEvery = 2 * time.Second
