package settings

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robert-patrick-texas/flo/internal/audit"
)

// Newest is the revision of a change that takes whatever is there: an import has read it in the same transaction.
const Newest = 0

// Create adds one. With dry, nothing is kept, and only the Preview comes back.
func (t *Set[In, Out]) Create(ctx context.Context, who audit.Actor, in In, dry bool) (*Out, *Preview, error) {
	var out *Out
	p, err := t.s.Change(ctx, who, dry, func(ctx context.Context, tx *Tx) (err error) {
		_, out, err = t.CreateIn(ctx, tx, in)
		return err
	})
	if err != nil || dry {
		return nil, p, err
	}
	return out, p, nil
}

// Update changes one, or disables or enables it. revision is the one that the person began with.
func (t *Set[In, Out]) Update(ctx context.Context, who audit.Actor, id, revision int64, in In, dry bool) (*Out, *Preview, error) {
	if revision < 1 {
		return nil, nil, wrongRevision(t.name())
	}
	var out *Out
	p, err := t.s.Change(ctx, who, dry, func(ctx context.Context, tx *Tx) (err error) {
		out, err = t.UpdateIn(ctx, tx, id, revision, in)
		return err
	})
	if err != nil || dry {
		return nil, p, err
	}
	return out, p, nil
}

// Delete takes one away. Its row stays, so old flows keep its name.
func (t *Set[In, Out]) Delete(ctx context.Context, who audit.Actor, id, revision int64) error {
	if revision < 1 {
		return wrongRevision(t.name())
	}
	_, err := t.s.Change(ctx, who, false, func(ctx context.Context, tx *Tx) error { return t.DeleteIn(ctx, tx, id, revision) })
	return err
}

// CreateIn adds one within a larger change.
func (t *Set[In, Out]) CreateIn(ctx context.Context, tx *Tx, in In) (int64, *Out, error) {
	if err := Check(tx.Who.Viewer, "create"+cmp.Or(t.by, t.op)); err != nil {
		return 0, nil, err
	}
	if err := new(mistakes).within(&in); err != nil {
		return 0, nil, err
	}
	return t.add(ctx, tx, in, nil)
}

// add inserts without asking for the right to it: accepting a sender makes a router too. more has columns that only flo sets.
func (t *Set[In, Out]) add(ctx context.Context, tx *Tx, in In, more map[string]any) (int64, *Out, error) {
	if t.check != nil {
		if err := t.check(ctx, tx, nil, &in); err != nil {
			return 0, nil, err
		}
	}
	args, err := t.values(&in, true)
	if err != nil {
		return 0, nil, err
	}
	maps.Copy(args, t.first)
	maps.Copy(args, more)
	args["updated_by"] = tx.Who.ID()
	if !t.hard {
		args["created_by"] = tx.Who.ID()
	}
	if t.sourced {
		args["source"] = tx.source()
	}
	if t.owned {
		args["owner_id"] = tx.Who.Account
	}
	if enabled(&in) == off {
		args["disabled_at"], args["disabled_by"] = time.Now(), tx.Who.ID()
	}
	names := slices.Sorted(maps.Keys(args))
	values := "@" + strings.Join(names, ", @")
	for _, column := range slices.Sorted(maps.Keys(t.asked)) {
		names, values = append(names, column), values+", ("+t.asked[column]+")"
	}
	var id int64
	err = tx.QueryRow(ctx, "INSERT INTO "+t.table+" AS x ("+strings.Join(names, ", ")+") VALUES ("+values+") RETURNING "+t.id(), args).Scan(&id)
	if err != nil {
		return 0, nil, explain(err, t.name(), t.taken)
	}
	if t.after != nil {
		if err := t.after(ctx, tx, id, nil, &in); err != nil {
			return 0, nil, explain(err, t.name(), t.taken)
		}
	}
	out, err := t.one(ctx, tx, tx.Who.Viewer, id)
	if err != nil {
		return 0, nil, err
	}
	return id, out, t.log(ctx, tx, audit.Created, id, nil, out, &in)
}

// values gives the columns, with a new secret sealed. A new thing always has one, also an empty one.
func (t *Set[In, Out]) values(in *In, always bool) (pgx.NamedArgs, error) {
	args := pgx.NamedArgs(t.columns(in))
	if t.seals == nil || !always && !t.secret(in) {
		return args, nil
	}
	use, plain, err := t.seals(in)
	if err != nil || plain == nil {
		return args, err
	}
	args["secrets"], err = t.s.seal(use, plain)
	return args, err
}

type tristate int

const (
	unsaid tristate = iota
	on
	off
)

// enabled reads the field Enabled, where the kind has one.
func enabled(v any) tristate {
	f := reflect.ValueOf(v).Elem().FieldByName("Enabled")
	switch {
	case !f.IsValid():
		return unsaid
	case f.Bool():
		return on
	}
	return off
}

// assignments gives the SET list of an update, and the word for the audit. It adds to args what the list needs.
func (t *Set[In, Out]) assignments(tx *Tx, args pgx.NamedArgs, old *Out, in *In) (string, []string) {
	action, set := audit.Changed, []string{}
	for _, name := range slices.Sorted(maps.Keys(args)) {
		set = append(set, name+" = @"+name)
	}
	set = append(set, "revision = x.revision + 1", "updated_at = now()", "updated_by = @who")
	if t.sourced { // what a person changes is no longer that of the CSV file. What hirdir supplies stays so
		args["source"], set = tx.source(), append(set, "source = CASE WHEN x.source IN ('flo', 'csv') OR @source <> 'flo' THEN @source ELSE x.source END")
	}
	switch was, is := enabled(old), enabled(in); {
	case was == on && is == off:
		action, set = audit.Disabled, append(set, "disabled_at = now()", "disabled_by = @who")
	case was == off && is == on:
		action, set = audit.Enabled, append(set, "disabled_at = NULL", "disabled_by = NULL")
	}
	return action, set
}

// UpdateIn changes one within a larger change.
func (t *Set[In, Out]) UpdateIn(ctx context.Context, tx *Tx, id, revision int64, in In) (*Out, error) {
	if err := Check(tx.Who.Viewer, "update"+cmp.Or(t.by, t.op)); err != nil {
		return nil, err
	}
	if err := new(mistakes).within(&in); err != nil {
		return nil, err
	}
	old, err := t.one(ctx, tx, tx.Who.Viewer, id)
	if err != nil {
		return nil, err
	}
	if revision != Newest && revisionOf(old) != revision {
		return nil, wrongRevision(t.name())
	}
	if t.check != nil {
		if err := t.check(ctx, tx, old, &in); err != nil {
			return nil, err
		}
	}
	same, err := t.same(old, &in)
	if err != nil || same {
		return old, err
	}
	args, err := t.values(&in, false)
	if err == nil && t.keeps != nil {
		err = t.keeps(old, &in, args)
	}
	if err != nil {
		return nil, err
	}
	action, set := t.assignments(tx, args, old, &in)
	args["who"], args["id"] = tx.Who.ID(), id
	if _, err := tx.Exec(ctx, "UPDATE "+t.table+" x SET "+strings.Join(set, ", ")+" WHERE "+t.id()+" = @id", args); err != nil {
		return nil, explain(err, t.name(), t.taken)
	}
	if t.after != nil {
		if err := t.after(ctx, tx, id, old, &in); err != nil {
			return nil, explain(err, t.name(), t.taken)
		}
	}
	out, err := t.one(ctx, tx, tx.Who.Viewer, id)
	if err != nil {
		return nil, err
	}
	if tx.usedBy == nil {
		if tx.usedBy, err = t.users(ctx, tx, tx.Who.Viewer, id); err != nil {
			return nil, err
		}
	}
	return out, t.log(ctx, tx, action, id, old, out, &in)
}

func revisionOf(v any) int64 {
	if f := reflect.Indirect(reflect.ValueOf(v).Elem().FieldByName("Revision")); f.IsValid() { // a HostName can have none
		return f.Int()
	}
	return 0
}

// same says that a change would change nothing. Then it makes no revision, no version and no line in the audit.
func (t *Set[In, Out]) same(old *Out, in *In) (bool, error) {
	if t.secret != nil && t.secret(in) || t.brings != nil && t.brings(in) {
		return false, nil
	}
	before, err := t.content(old)
	if err != nil {
		return false, err
	}
	after, err := fieldsOf(in)
	return reflect.DeepEqual(before, after), err
}

// DeleteIn takes one away within a larger change.
func (t *Set[In, Out]) DeleteIn(ctx context.Context, tx *Tx, id, revision int64) error {
	if err := Check(tx.Who.Viewer, "delete"+cmp.Or(t.by, t.op)); err != nil {
		return err
	}
	old, err := t.one(ctx, tx, tx.Who.Viewer, id)
	if err != nil {
		return err
	}
	if revision != Newest && revisionOf(old) != revision {
		return wrongRevision(t.name())
	}
	by, err := t.users(ctx, tx, tx.Who.Viewer, id)
	if err != nil {
		return err
	}
	if len(by) > 0 {
		return inUse(t.name(), nameOf(old), by)
	}
	if t.removes != nil {
		if err := t.removes(ctx, tx, id, old); err != nil {
			return err
		}
	}
	sql := "UPDATE " + t.table + " x SET deleted_at = now(), revision = x.revision + 1, updated_at = now(), updated_by = @who WHERE " + t.id() + " = @id"
	if t.hard {
		sql = "DELETE FROM " + t.table + " x WHERE " + t.id() + " = @id"
	}
	if _, err := tx.Exec(ctx, sql, pgx.NamedArgs{"id": id, "who": tx.Who.ID()}); err != nil {
		return explain(err, t.name(), nil)
	}
	return t.log(ctx, tx, audit.Deleted, id, old, nil, nil)
}

// nameOf gives the name that people know a thing by.
func nameOf(v any) string {
	e := reflect.ValueOf(v).Elem()
	for _, field := range []string{"Code", "Name", "Title", "Prefix"} {
		if f := e.FieldByName(field); f.IsValid() && f.String() != "" {
			return f.String()
		}
	}
	return ""
}

// log writes the audit and the history, and says what the version is about.
func (t *Set[In, Out]) log(ctx context.Context, tx *Tx, action string, id int64, old, out *Out, in *In) error {
	var before, after map[string]any
	var err error
	name := ""
	if old != nil {
		name = nameOf(old)
		if before, err = t.content(old); err != nil {
			return err
		}
	}
	if out != nil {
		name = nameOf(out)
		if after, err = t.content(out); err != nil {
			return err
		}
	}
	b, a := audit.Diff(maps.Clone(before), maps.Clone(after))
	shorten(b)
	shorten(a)
	if before["shared"] == false || after["shared"] == false { // the audit says who reads a personal dashboard, so it does not show the content itself
		if b["content"] != nil {
			b["content"] = "personal"
		}
		if a["content"] != nil {
			a["content"] = "personal. The history has it"
		}
	}
	if in != nil && t.secret != nil && t.secret(in) {
		a["secret"] = "a new one"
	}
	if err := audit.Write(ctx, tx, audit.Entry{Who: tx.Who, Action: action, Kind: t.kind, ObjectID: strconv.FormatInt(id, 10), Name: name, Before: b, After: a}); err != nil {
		return err
	}
	if t.publishes {
		tx.publish = true
	}
	tx.count(action, t.name(), name)
	if !t.history || out == nil {
		return nil
	}
	return keepVersion(ctx, tx, t.kind, id, revisionOf(out), after)
}

// versionsKept is how many contents of one thing stay.
const versionsKept = 50

func keepVersion(ctx context.Context, tx *Tx, kind string, id, revision int64, content map[string]any) error {
	raw, err := json.Marshal(content)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "INSERT INTO object_version (kind, object_id, revision, account_id, content) VALUES ($1, $2, $3, $4, $5) ON CONFLICT (kind, object_id, revision) DO UPDATE SET content = EXCLUDED.content",
		kind, id, revision, tx.Who.ID(), raw); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM object_version WHERE kind = $1 AND object_id = $2 AND revision <= (SELECT revision FROM object_version
		WHERE kind = $1 AND object_id = $2 ORDER BY revision DESC OFFSET $3 LIMIT 1)`, kind, id, versionsKept)
	return err
}

// count keeps the sentence for a version. An import says its own: then single changes are left out.
func (tx *Tx) count(action, word, name string) {
	tx.sayFirst("The %s %s %s %s.", word, name, tx.tense("was"), action)
}

// tense gives was or were, and for a dry run what will be: nothing is saved then.
func (tx *Tx) tense(past string) string {
	if tx.dry {
		return "will be"
	}
	return past
}

// sayFirst says something, unless the change has its own words already.
func (tx *Tx) sayFirst(format string, args ...any) {
	if len(tx.said) == 0 {
		tx.Say(format, args...)
	}
}
