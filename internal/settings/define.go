package settings

import (
	"context"
	"fmt"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

func (s *Store) definitions() {
	s.Labels = s.labels()
	s.Groups = s.groups()
	s.Categories = s.categories()
	s.Tags = s.tags()
}

// inGroups gives the groups that name the thing {id} in one of their lists.
func inGroups(field string) string {
	return used("group", "traffic_group", "name", "(o.includes->'"+field+"' @> to_jsonb({id}) OR o.excludes->'"+field+"' @> to_jsonb({id}))")
}

// inRules gives the categories and tags with a rule that names the thing {id}.
func inRules(field string) string {
	names := func(kind string) string {
		return used(kind, kind, "name", "EXISTS (SELECT FROM rule u WHERE u."+kind+"_id = o.id AND u.ended_at IS NULL AND u.tests->'"+field+"' @> to_jsonb({id}))")
	}
	return union(names("category"), names("tag"))
}

// inViews gives the alert rules and the dashboards that select the thing {id}, for a viewer who may see them. An admin sees all, so
// nothing that stops an admin is hidden from him. Only the terms of a selection count, and no words that somebody typed in a search.
func inViews(field string) string {
	const may = " AND (NOT o.restricted OR " + canEdit + ")"
	selects := `jsonb_path_exists(o.content, '$.**.selection[*] ? (@.field like_regex "^((near|far)[.])?` + field + `$" && @.values[*] == $id)', jsonb_build_object('id', ({id})::text))` + may
	return union(used("alert_rule", "alert_rule", "name", selects),
		used("dashboard", "dashboard", "name", "(o.shared OR o.owner_id = @viewer::bigint OR @viewer_role::text = 'admin') AND "+selects))
}

// named checks a name that people also type in a search, as its slug.
func (m *mistakes) named(name, note *string) {
	m.line("name", name, 1)
	m.text("note", note, 0)
	m.typeable("name", *name)
}

func (m *mistakes) typeable(field, name string) {
	if name != "" && model.Slug(name) == "" {
		m.add(field, "holds no letter and no digit, so nobody could type it in a search")
	}
}

func (s *Store) labels() *Set[apitypes.LabelInput, apitypes.Label] {
	return &Set[apitypes.LabelInput, apitypes.Label]{s: s, kind: "label", op: "Label", table: "label", publishes: true, history: true,
		fields: storedFields + `, x.name, x.slug, x.note, {uses} AS used_by,
			coalesce((SELECT jsonb_agg(l.prefix ORDER BY ` + byAddress("l.prefix") + ` COLLATE "C") FROM label_range l WHERE l.label_id = x.id), '[]') AS ranges`,
		order: "x.name", find: "concat_ws(' ', x.name, (SELECT string_agg(l.prefix::text, ' ') FROM label_range l WHERE l.label_id = x.id))",
		uses:  union(inGroups("labels"), inRules("labels"), inViews("label")),
		taken: map[string]string{"label_slug_key": "name"},
		check: func(ctx context.Context, tx *Tx, old *apitypes.Label, in *apitypes.LabelInput) error {
			var m mistakes
			m.named(&in.Name, &in.Note)
			in.Ranges = m.ranges("ranges", in.Ranges, 5000)
			if err := m.problem(); err != nil {
				return err
			}
			var self int64
			if old != nil {
				self = old.Id
			}
			// The names of the prefix and of the label that has it, for each one that is not free.
			held, err := list[[2]string](ctx, tx, `SELECT jsonb_build_array(r.prefix, l.name) FROM label_range r JOIN label l ON l.id = r.label_id
				WHERE r.prefix = ANY($1::cidr[]) AND r.label_id <> $2 LIMIT $3`, ranges.Prefixes(in.Ranges...), self, maxMistakes)
			if err != nil || len(held) == 0 {
				return err
			}
			for _, h := range held {
				m.add("ranges", "%s belongs to the label %s", h[0], h[1])
			}
			return apitypes.Problem{Code: "taken", Status: 409, Title: "A range belongs to one label.", Next: "Take it out of the other label first. A smaller range inside it is allowed.", Fields: m}
		},
		columns: func(in *apitypes.LabelInput) map[string]any {
			return map[string]any{"name": in.Name, "slug": model.Slug(in.Name), "note": in.Note}
		},
		after: func(ctx context.Context, tx *Tx, id int64, _ *apitypes.Label, in *apitypes.LabelInput) error {
			if _, err := tx.Exec(ctx, "DELETE FROM label_range WHERE label_id = $1 AND prefix <> ALL($2::cidr[])", id, ranges.Prefixes(in.Ranges...)); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, "INSERT INTO label_range (prefix, label_id) SELECT unnest($2::cidr[]), $1 ON CONFLICT DO NOTHING", id, ranges.Prefixes(in.Ranges...))
			return err
		},
		removes: func(ctx context.Context, tx *Tx, id int64, _ *apitypes.Label) error {
			_, err := tx.Exec(ctx, "DELETE FROM label_range WHERE label_id = $1", id)
			return err
		}}
}

var errRest = apitypes.NotPossible("flo works this group out from the others.", "Change Enterprise or Internet business instead.")

func (s *Store) groups() *Set[apitypes.GroupInput, apitypes.Group] {
	return &Set[apitypes.GroupInput, apitypes.Group]{s: s, kind: "group", op: "Group", table: "traffic_group", publishes: true, history: true,
		fields: storedFields + ", x.name, x.slug, x.note, x.builtin, x.rest, x.includes, x.excludes, {uses} AS used_by",
		order:  "to_char(x.list_order, 'FM0000000000')", find: "x.name",
		uses:  union(inGroups("groups"), inRules("groups"), inViews("group")),
		taken: map[string]string{"traffic_group_slug_key": "name"},
		check: func(ctx context.Context, tx *Tx, old *apitypes.Group, in *apitypes.GroupInput) error {
			if old != nil && old.Rest {
				return errRest
			}
			var m mistakes
			m.named(&in.Name, &in.Note)
			for _, x := range []struct {
				field string
				list  *apitypes.GroupMembers
			}{{"includes", &in.Includes}, {"excludes", &in.Excludes}} {
				if err := m.members(ctx, tx, x.field, x.list); err != nil {
					return err
				}
			}
			if err := m.problem(); err != nil {
				return err
			}
			if old == nil {
				return nil
			}
			return tx.noCircle(ctx, old, append(append([]int64{}, in.Includes.Groups...), in.Excludes.Groups...))
		},
		columns: func(in *apitypes.GroupInput) map[string]any {
			return map[string]any{"name": in.Name, "slug": model.Slug(in.Name), "note": in.Note, "includes": in.Includes, "excludes": in.Excludes}
		},
		// A new group comes last. So it never takes traffic from Enterprise or Internet in a chart with one group for each conversation.
		asked: map[string]string{"list_order": "SELECT coalesce(max(list_order), 0) + 1 FROM traffic_group"},
		removes: func(_ context.Context, _ *Tx, _ int64, old *apitypes.Group) error {
			if old.Rest {
				return errRest
			}
			if old.Builtin {
				return apitypes.NotPossible("The group "+old.Name+" comes with flo and cannot be deleted.", "Disable it instead.")
			}
			return nil
		}}
}

// noCircle refuses a group that would hold itself, through any number of others.
func (tx *Tx) noCircle(ctx context.Context, group *apitypes.Group, members []int64) error {
	var circle bool
	err := tx.QueryRow(ctx, `WITH RECURSIVE inside (id) AS (SELECT unnest($1::bigint[]) UNION
		SELECT m.value::bigint FROM inside i JOIN traffic_group g ON g.id = i.id, jsonb_array_elements_text(coalesce(g.includes->'groups', '[]') || coalesce(g.excludes->'groups', '[]')) m)
		SELECT EXISTS (SELECT FROM inside WHERE id = $2)`, members, group.Id).Scan(&circle)
	if err != nil || !circle {
		return err
	}
	return apitypes.NotPossible("The group "+group.Name+" would hold itself.", "Take out the group that leads back to it.")
}

func (m *mistakes) members(ctx context.Context, tx *Tx, field string, list *apitypes.GroupMembers) error {
	list.Prefixes = m.ranges(field+".prefixes", list.Prefixes, 1000)
	list.Classes = m.classes(field+".classes", list.Classes)
	return m.ids(ctx, tx, field+".", list.Sites, list.Labels, list.Providers, list.Groups)
}

// classes refuses watched and threat: a group, a category or a tag would show to everyone what only operators may see (D-26).
func (m *mistakes) classes(field string, words []string) []string {
	for i, w := range words {
		var c model.Class
		if err := c.UnmarshalText([]byte(w)); err != nil || c == 0 {
			m.add(fmt.Sprintf("%s.%d", field, i), "%q is not extranet, internal or internet", w)
		} else if c.Restricted() {
			m.add(fmt.Sprintf("%s.%d", field, i), "everyone sees this, and only operators may see watched and threat ranges. Use an alert, or the page Security")
		}
	}
	return words
}

// ids checks that the things that a group or a rule names are there.
func (m *mistakes) ids(ctx context.Context, tx *Tx, prefix string, sites, labels, providers, groups []int64) error {
	for _, x := range []struct {
		field, table string
		ids          []int64
	}{{"sites", "site", sites}, {"labels", "label", labels}, {"providers", "provider", providers}, {"groups", "traffic_group", groups}} {
		if len(x.ids) == 0 {
			continue
		}
		missing, err := list[int64](ctx, tx, "SELECT to_jsonb(i) FROM unnest($1::bigint[]) i WHERE NOT EXISTS (SELECT FROM "+x.table+" t WHERE t.id = i AND t.deleted_at IS NULL)", x.ids)
		if err != nil {
			return err
		}
		if len(missing) > 0 {
			m.add(prefix+x.field, "%s of these are not there: %s", fmt.Sprint(len(missing)), strings.Trim(fmt.Sprint(missing), "[]"))
		}
	}
	return nil
}

// OrderCategories sets the order in which the rules are tried. ids has each category once.
func (s *Store) OrderCategories(ctx context.Context, who audit.Actor, ids []int64, dry bool) (*Preview, error) {
	if err := Check(who.Viewer, "orderCategories"); err != nil {
		return nil, err
	}
	return s.Change(ctx, who, dry, func(ctx context.Context, tx *Tx) error {
		before, err := list[int64](ctx, tx, "SELECT to_jsonb(id) FROM category WHERE deleted_at IS NULL ORDER BY list_order, id")
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE category c SET list_order = n.place * 10 FROM unnest($1::bigint[]) WITH ORDINALITY n (id, place) WHERE c.id = n.id AND c.deleted_at IS NULL`, ids)
		if err != nil {
			return err
		}
		if int(tag.RowsAffected()) != len(before) || len(ids) != len(before) {
			return conflict("wrong_revision", "The list does not have each category once.", "Open the page again and repeat your change.")
		}
		tx.publish = true
		tx.Say("The order of the applications changes.")
		return audit.Write(ctx, tx, audit.Entry{Who: who, Action: audit.Changed, Kind: "category", Name: "order", Before: map[string]any{"ids": before}, After: map[string]any{"ids": ids}})
	})
}
