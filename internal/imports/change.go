package imports

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// origin is where an import comes from.
type origin struct {
	source int64  // row of the table source
	kind   string // csv, hirdir, vakr, infoblox and so on: the word in the columns source
	name   string // for people: the name of the file, or of the source
	file   bool   // a person gave a file, so what it says is a wish of that person
	csv    string // the kind of the file, such as labels
}

// choice is what a person decided.
type choice struct {
	replace bool // what the file does not name goes
	edits   bool // also replace what a person changed in flo
}

// change writes what an import says into the settings, in one transaction, and keeps what it did as the plan.
type change struct {
	tx     *settings.Tx
	store  *settings.Store
	from   origin
	choice choice
	dry    bool
	stop   int // worker.stop_percent
	plan   *apitypes.ImportPlan
	unread map[int64]bool // lines with a mistake that the reader found

	first     []string // pairs that a person must confirm
	conflicts []clash
	approval  []string
	noted     map[string][]string // kind of remark to the things that it is about

	leftBehind []string // why some routers got nothing
}

// clash is a value that a source of a lower rank says, and that flo does not take.
type clash struct{ kind, object, field, winner, winnerValue, loserValue string }

func newPlan() *apitypes.ImportPlan {
	return &apitypes.ImportPlan{Rows: []apitypes.ImportRow{}, Mistakes: []apitypes.FieldProblem{}, Questions: []apitypes.Conflict{}, Effect: apitypes.Effect{Warnings: []string{}, UsedBy: []apitypes.Ref{}}}
}

const (
	maxPlanRows  = 1000 // of rows, mistakes and questions each: ImportPlan of the contract
	maxNamed     = 5    // things that one remark names
	maxConflicts = 1000 // of one source
)

// values are the fields of a row of a plan. Only those that differ are in it.
type values = map[string]string

// differ leaves out what is equal. A value that is not said is not in after.
func differ(before, after values) (values, values) {
	b, a := values{}, values{}
	for k, v := range after {
		if before[k] != v {
			b[k], a[k] = before[k], v
		}
	}
	return b, a
}

// row notes one change. Without any difference it counts as the same.
func (c *change) row(line int, object string, exists bool, before, after values) {
	switch {
	case !exists:
		c.plan.Added++
		c.keep(apitypes.ImportRow{Line: int64(line), Change: "added", Object: object, After: after})
	case len(after) == 0:
		c.plan.Same++
	default:
		c.plan.Changed++
		c.keep(apitypes.ImportRow{Line: int64(line), Change: "changed", Object: object, Before: before, After: after})
	}
}

func (c *change) removed(object string, before values) {
	c.plan.Removed++
	c.keep(apitypes.ImportRow{Change: "removed", Object: object, Before: before})
}

func (c *change) keep(r apitypes.ImportRow) {
	if len(c.plan.Rows) < maxPlanRows {
		c.plan.Rows = append(c.plan.Rows, r)
	}
}

// mistake notes one. What follows from a line that was not read is no mistake of its own.
func (c *change) mistake(line int, field, format string, args ...any) {
	if c.unread[int64(line)] || line == 0 && len(c.unread) > 0 {
		return
	}
	if len(c.plan.Mistakes) < maxMistakes {
		c.plan.Mistakes = append(c.plan.Mistakes, apitypes.FieldProblem{Line: int64(line), Field: field, Message: fmt.Sprintf(format, args...)})
	}
}

// note collects things about which one sentence is enough. remark has a %s for their names, behind everything else.
func (c *change) note(remark, thing string) { c.noted[remark] = append(c.noted[remark], thing) }

// names lists some things, and says how many more there are.
func names(list []string) string { return format.Some(list, maxNamed) }

// verdict says what happens to a value that differs from the one that is there.
type verdict int

const (
	write verdict = iota
	ask           // a person made it in flo
	keep          // a source of a higher rank gave it
)

// may decides for a thing that is there. owner is the word in its column source.
func (c *change) may(owner string) verdict {
	switch {
	case c.from.file && owner == "flo":
		if c.choice.edits {
			return write
		}
		return ask
	case c.from.file || owner == c.from.kind || c.rank(c.from.kind) < c.rank(owner):
		return write
	}
	return keep
}

// routerSources are the sources of routers and sites, highest first. No two bring the same field yet, so nobody can choose the order.
var routerSources = []string{"csv", hirdirKind, vakrKind}

// rank is the place of a source of routers and sites. What a person makes in flo counts as CSV.
func (c *change) rank(kind string) int {
	if kind == "flo" {
		kind = "csv"
	}
	if i := slices.Index(routerSources, kind); i >= 0 {
		return i
	}
	return len(routerSources)
}

// settle applies the verdict to the fields that differ, and gives those to write. blank says that the thing has no value
// there yet: then any source may fill it.
func (c *change) settle(kind, object, owner string, before, after values) values {
	if v := c.may(owner); v != write {
		for _, field := range slices.Sorted(maps.Keys(after)) {
			if before[field] == "" {
				continue
			}
			x := clash{kind, object, field, owner, before[field], after[field]}
			if v == ask {
				c.ask(x)
			} else {
				c.conflicts = append(c.conflicts, x)
			}
			delete(after, field)
			delete(before, field)
		}
	}
	return after
}

func (c *change) ask(x clash) {
	if len(c.plan.Questions) < maxPlanRows {
		c.plan.Questions = append(c.plan.Questions, apitypes.Conflict{Kind: x.kind, Object: x.object, Field: x.field, Winner: "flo", WinnerValue: x.winnerValue, Loser: c.from.name, LoserValue: x.loserValue})
	}
}

// try does a part that may fail by itself. Then only that part is undone, and the mistake stands in the plan with its line. An
// error of the database ends the import.
func (c *change) try(ctx context.Context, line int, object string, do func() error) error {
	outer := c.tx.Tx
	part, err := outer.Begin(ctx)
	if err != nil {
		return err
	}
	c.tx.Tx = part
	err = do()
	c.tx.Tx = outer
	if err == nil {
		return part.Commit(ctx)
	}
	if back := part.Rollback(ctx); back != nil {
		return errors.Join(err, back)
	}
	p, ok := errors.AsType[apitypes.Problem](err)
	if !ok || p.Status >= 500 {
		return err
	}
	if len(p.Fields) == 0 {
		c.mistake(line, object, "%s %s", p.Title, p.Next)
	}
	for _, f := range p.Fields {
		c.mistake(line, c.from.column(f.Field), "%s: %s", object, f.Message)
	}
	return nil
}

// column gives the column of a CSV file for a field of the API.
func (o origin) column(field string) string {
	switch {
	case !o.file:
	case field == "ranges":
		return "range"
	case field == "behind_ids":
		return "behind"
	case field == "name" && (o.csv == "labels" || o.csv == "published-servers"):
		return model.CSVColumns[o.csv][0]
	default:
		return strings.TrimSuffix(field, "_id") // parent_id, site_id
	}
	return field
}

// as does something in the name of a source, so that the thing keeps it as its owner.
func (c *change) as(source string, do func() error) error {
	was := c.tx.Source
	defer func() { c.tx.Source = was }()
	c.tx.Source = source
	return do()
}

// owner is the source that a thing has after a write: the one of the highest rank stays when a lower one only fills a gap.
func (c *change) owner(old string) string {
	if old == "" || c.may(old) == write {
		return c.from.kind
	}
	return old
}

// all reads rows into a map by a key.
func all[T any](ctx context.Context, tx pgx.Tx, key func(*T) string, sql string, args ...any) (map[string]*T, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToAddrOfStructByPos[T])
	out := make(map[string]*T, len(list))
	for _, x := range list {
		out[key(x)] = x
	}
	return out, err
}

// tooMany asks for an admin when an import takes away more than a part of what the source supplies. The limit is
// worker.stop_percent.
func (c *change) tooMany(removed, had int, what string) { c.beyond("remove", removed, had, what) }

// tooManyEnd does the same for what a source retires. flo takes no flows from a retired router any more.
func (c *change) tooManyEnd(ended, had int, what string) { c.beyond("retire", ended, had, what) }

func (c *change) beyond(does string, n, had int, what string) {
	if n > 0 && n*100 > had*c.stop {
		c.approval = append(c.approval, fmt.Sprintf("It would %s %d of %d %s, and the limit is %d%%.", does, n, had, what, c.stop))
	}
}

// supplies says whether a thing is one of those that this source supplies: it made it, or a key pairs the two.
func (c *change) supplies(owner, key string) bool { return owner == c.from.kind || key != "" }

// text gives what is said, else what is there.
func text(said, there string) string { return cmp.Or(said, there) }
