package settings

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/pgjson"
)

// maxDisabled is how many disabled things of one kind the report shows.
const maxDisabled = 1000

// switchable is a Set of any kind, for the report of disabled things.
type switchable interface {
	disabledOnes(context.Context, audit.Actor, time.Time) ([]apitypes.Disabled, error)
	enableIn(context.Context, *Tx, int64) error
	DeleteIn(context.Context, *Tx, int64, int64) error
	users(context.Context, querier, model.Viewer, int64) ([]apitypes.Ref, error)
}

type switchKind struct {
	kind, still string
	set         switchable
}

// kinds lists what can be disabled, and what each one still does then (docs/design/addresses.md).
func (s *Store) kinds() []switchKind {
	return []switchKind{
		{"tag", "It still marks new flows.", s.Tags},
		{"group", "It still counts inside the groups that hold it.", s.Groups},
		{"label", "Its ranges stay reserved.", s.Labels},
		{"category", "Nothing. Its flows go to the next one that matches.", s.Categories},
		{"dashboard", "People who can edit it still see it.", s.Dashboards},
		{"organization", "Its ranges still belong to it.", s.Organizations},
		{"region", "Its sites still belong to it.", s.Regions},
		{"site", "Its flows are still counted.", s.Sites},
		{"location", "Nothing.", s.Locations},
		{"router", "Nothing. Its new flows wait like those of an unknown sender.", s.Routers},
		{"circuit", "Nothing. Its use is not measured.", s.Circuits},
		{"snmp_credential", "Nothing. flo does not ask its routers.", s.Credentials},
		{"watch", "Nothing. It opens no alert.", s.Watched},
		{"alert_rule", "Nothing. It opens no alert.", s.AlertRules},
		{"source", "What it said last stays in use.", s.Sources},
		{"account", "Its tokens still work. The person cannot sign in.", s.Accounts},
	}
}

// disabledOnes lists what was disabled before a time.
func (t *Set[In, Out]) disabledOnes(ctx context.Context, who audit.Actor, before time.Time) ([]apitypes.Disabled, error) {
	args := t.args(who.Viewer)
	args["before"] = before
	rows, err := t.s.db.Query(ctx, t.body(t.order, t.where()+" AND x.disabled_at <= @before", fmt.Sprintf(" ORDER BY x.disabled_at, %s LIMIT %d", t.id(), maxDisabled)), args)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []apitypes.Disabled
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw, nil, nil); err != nil {
			return nil, err
		}
		var common apitypes.Stored
		if err := pgjson.Read(raw, &common); err != nil {
			return nil, err
		}
		thing, err := t.read(who.Viewer, raw)
		if err != nil {
			return nil, err
		}
		out = append(out, apitypes.Disabled{Kind: t.kind, Id: common.Id, Name: nameOf(thing), At: common.DisabledAt, By: common.DisabledBy})
	}
	if rows.Close(); rows.Err() != nil {
		return nil, rows.Err()
	}
	if t.watched && len(out) > 0 { // the report names the ranges
		return out, audit.Write(ctx, t.s.db, audit.Entry{Who: who, Action: audit.Viewed, Kind: t.kind, Name: "disabled ones"})
	}
	return out, nil
}

// Disabled lists the disabled things, oldest first. kind "" means all. Nobody but an admin sees it.
func (s *Store) Disabled(ctx context.Context, who audit.Actor, kind string, olderThanDays int) ([]apitypes.Disabled, error) {
	if err := Check(who.Viewer, "listDisabled"); err != nil {
		return nil, err
	}
	kinds := s.kinds()
	if kind != "" && !slices.ContainsFunc(kinds, func(k switchKind) bool { return k.kind == kind }) {
		var words []string
		for _, k := range kinds {
			words = append(words, k.kind)
		}
		return nil, apitypes.Mistakes([]apitypes.FieldProblem{{Field: "kind", Message: "is one of: " + strings.Join(words, ", ")}})
	}
	out := []apitypes.Disabled{}
	for _, k := range kinds {
		if kind != "" && kind != k.kind {
			continue
		}
		found, err := k.set.disabledOnes(ctx, who, time.Now().AddDate(0, 0, -olderThanDays))
		if err != nil {
			return nil, err
		}
		for _, d := range found {
			d.Still = k.still
			if err := s.db.QueryRow(ctx, "SELECT coalesce(sum(uses), 0) FROM use_of_disabled WHERE kind = $1 AND object_id = $2 AND day > current_date - 30", d.Kind, d.Id).Scan(&d.Uses30Days); err != nil {
				return nil, err
			}
			by, err := k.set.users(ctx, s.db, who.Viewer, d.Id)
			if err != nil {
				return nil, err
			}
			d.UsedBy = append([]apitypes.Ref{}, by[:min(len(by), maxUsers)]...)
			out = append(out, d)
		}
	}
	slices.SortStableFunc(out, func(a, b apitypes.Disabled) int { return cmp.Compare(a.At.UnixNano(), b.At.UnixNano()) })
	return out, nil
}

func (t *Set[In, Out]) enableIn(ctx context.Context, tx *Tx, id int64) error {
	old, err := t.one(ctx, tx, tx.Who.Viewer, id)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(old)
	if err != nil {
		return err
	}
	in := new(In)
	if err := json.Unmarshal(raw, in); err != nil {
		return err
	}
	reflect.ValueOf(in).Elem().FieldByName("Enabled").SetBool(true)
	_, err = t.UpdateIn(ctx, tx, id, Newest, *in)
	return err
}

// ChangeDisabled enables or deletes all that the filter gives. What something still uses is kept, and named.
func (s *Store) ChangeDisabled(ctx context.Context, who audit.Actor, in apitypes.DisabledAction, dry bool) (*apitypes.DisabledResult, error) {
	if err := Check(who.Viewer, "changeDisabled"); err != nil {
		return nil, err
	}
	if in.Reason != "" {
		who.Reason = in.Reason
	}
	things, err := s.Disabled(ctx, who, in.Kind, int(in.OlderThanDays))
	if err != nil {
		return nil, err
	}
	if in.Things != nil { // what a person saw, and nothing that came since
		seen := map[string]bool{}
		for _, x := range in.Things {
			seen[fmt.Sprint(x.Kind, " ", x.Id)] = true
		}
		things = slices.DeleteFunc(things, func(d apitypes.Disabled) bool { return !seen[fmt.Sprint(d.Kind, " ", d.Id)] })
	}
	sets := map[string]switchable{}
	for _, k := range s.kinds() {
		sets[k.kind] = k.set
	}
	out := &apitypes.DisabledResult{Done: []apitypes.Disabled{}, Kept: []apitypes.Disabled{}}
	_, err = s.Change(ctx, who, dry, func(ctx context.Context, tx *Tx) error {
		// What holds a thing back may go itself in this run: a region goes after its site. So try the rest again, as long as
		// that helps.
		left := things
		for pass, before := 0, -1; pass < maxPasses && len(left) > 0 && len(out.Done) > before; pass++ {
			before, out.Kept = len(out.Done), []apitypes.Disabled{}
			for _, d := range left {
				err := tx.try(ctx, func() error {
					if in.Action == "enable" {
						return sets[d.Kind].enableIn(ctx, tx, d.Id)
					}
					return sets[d.Kind].DeleteIn(ctx, tx, d.Id, Newest)
				})
				if why, refused := errors.AsType[apitypes.Problem](err); refused {
					if len(why.UsedBy) > 0 {
						d.UsedBy = why.UsedBy
					}
					out.Kept = append(out.Kept, d)
				} else if err != nil {
					return err
				} else {
					out.Done = append(out.Done, d)
				}
			}
			left = out.Kept
		}
		tx.said = nil
		if n := len(out.Done); n > 0 {
			tx.Say("%s %sd.", many(n, "disabled thing was", "disabled things were"), in.Action)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// maxPasses bounds how often ChangeDisabled tries again what something else held back.
const maxPasses = 10

// CountUse notes that someone tried to use a disabled thing. A day without one is a sign that it can go.
func (s *Store) CountUse(ctx context.Context, kind string, id int64) error {
	_, err := s.db.Exec(ctx, "INSERT INTO use_of_disabled (kind, object_id, day) VALUES ($1, $2, current_date) ON CONFLICT (kind, object_id, day) DO UPDATE SET uses = use_of_disabled.uses + 1", kind, id)
	return err
}
