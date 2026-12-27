package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func rulesOf(kind string) string {
	return "coalesce((SELECT jsonb_agg(u.tests ORDER BY u.place) FROM rule u WHERE u." + kind + "_id = x.id AND u.ended_at IS NULL), '[]')"
}

func (s *Store) categories() *Set[apitypes.CategoryInput, apitypes.Category] {
	return &Set[apitypes.CategoryInput, apitypes.Category]{s: s, kind: "category", op: "Category", table: "category", publishes: true, history: true,
		fields: storedFields + ", x.name, x.slug, x.note, x.slot, " + rulesOf("category") + " AS rules, {uses} AS used_by, x.shipped IS NOT NULL AS shipped, x.shipped IS NOT NULL AND x.shipped <> " + rulesOf("category") + ` AS changed,
			(SELECT count(*) FROM category c WHERE c.deleted_at IS NULL AND (c.list_order, c.id) <= (x.list_order, x.id)) AS place`,
		order: "to_char(x.list_order, 'FM0000000000')", find: "x.name",
		uses:  inViews("app"),
		taken: map[string]string{"category_slug_key": "name", "category_slot_key": "slot"},
		check: func(ctx context.Context, tx *Tx, _ *apitypes.Category, in *apitypes.CategoryInput) error {
			var m mistakes
			m.named(&in.Name, &in.Note)
			for i := range in.Rules {
				if len(in.Rules[i].Groups) > 0 {
					m.add(fmt.Sprintf("rules.%d.groups", i), "only a tag can test a traffic group")
				}
			}
			if err := m.rules(ctx, tx, in.Rules); err != nil {
				return err
			}
			return m.problem()
		},
		columns: func(in *apitypes.CategoryInput) map[string]any {
			return map[string]any{"name": in.Name, "slug": model.Slug(in.Name), "note": in.Note, "slot": in.Slot}
		},
		asked: map[string]string{"list_order": "SELECT coalesce(max(list_order), 0) + 10 FROM category"},
		after: func(ctx context.Context, tx *Tx, id int64, _ *apitypes.Category, in *apitypes.CategoryInput) error {
			return tx.keepRules(ctx, "category_id", id, in.Rules)
		},
		removes: func(ctx context.Context, tx *Tx, id int64, _ *apitypes.Category) error {
			return tx.keepRules(ctx, "category_id", id, nil)
		}}
}

func (s *Store) tags() *Set[apitypes.TagInput, apitypes.Tag] {
	return &Set[apitypes.TagInput, apitypes.Tag]{s: s, kind: "tag", op: "Tag", table: "tag", publishes: true, history: true,
		fields: storedFields + `, x.name, x.slug, x.note, x.from_at AS from, x.to_at AS to, ` + rulesOf("tag") + " AS rules, {uses} AS used_by",
		order:  "x.name", find: "concat_ws(' ', x.name, x.slug)",
		uses:  inViews("tag"),
		taken: map[string]string{"tag_slug_key": "name"},
		check: func(ctx context.Context, tx *Tx, _ *apitypes.Tag, in *apitypes.TagInput) error {
			var m mistakes
			m.named(&in.Name, &in.Note)
			m.moment("from", in.From)
			m.moment("to", in.To)
			if !in.From.IsZero() && !in.To.IsZero() && !in.To.After(in.From) {
				m.add("to", "comes before from")
			}
			if err := m.rules(ctx, tx, in.Rules); err != nil {
				return err
			}
			return m.problem()
		},
		columns: func(in *apitypes.TagInput) map[string]any {
			return map[string]any{"name": in.Name, "slug": model.Slug(in.Name), "note": in.Note, "from_at": model.OrNil(in.From), "to_at": model.OrNil(in.To)}
		},
		after: func(ctx context.Context, tx *Tx, id int64, _ *apitypes.Tag, in *apitypes.TagInput) error {
			return tx.keepRules(ctx, "tag_id", id, in.Rules)
		},
		removes: func(ctx context.Context, tx *Tx, id int64, _ *apitypes.Tag) error {
			return tx.keepRules(ctx, "tag_id", id, nil)
		}}
}

// maxRules is how many rules a category or a tag may have.
const maxRules = 100

func (m *mistakes) rules(ctx context.Context, tx *Tx, rules []apitypes.RuleTests) error {
	if len(rules) > maxRules {
		m.add("rules", "has %d rules: %d at most", len(rules), maxRules)
	}
	for i := range rules {
		r, at := &rules[i], fmt.Sprintf("rules.%d.", i)
		r.Prefixes = m.ranges(at+"prefixes", r.Prefixes, 1000)
		if len(r.Prefixes) == 0 {
			r.Prefixes = nil
		}
		r.Classes = m.classes(at+"classes", r.Classes)
		for j, text := range r.Ports {
			if _, err := ParsePorts(text); err != nil {
				m.add(fmt.Sprintf("%sports.%d", at, j), "%s", err)
			}
		}
		for j, p := range r.Protocols {
			if p < 0 || p > 255 {
				m.add(fmt.Sprintf("%sprotocols.%d", at, j), "is a number from 0 to 255, such as 6 for TCP")
			}
		}
		for j, d := range r.Dscp {
			if d < 0 || d > 63 {
				m.add(fmt.Sprintf("%sdscp.%d", at, j), "is a number from 0 to 63, such as 46 for EF")
			}
		}
		if len(r.Ports) > 0 && len(r.Protocols) == 0 {
			m.add(at+"protocols", "is missing: a port belongs to TCP (6) or UDP (17)")
		}
		if err := m.ids(ctx, tx, at, r.Sites, r.Labels, r.Providers, r.Groups); err != nil {
			return err
		}
		if raw, err := json.Marshal(r); err != nil {
			return err
		} else if string(raw) == "{}" {
			m.add(strings.TrimSuffix(at, "."), "tests nothing, so it would match every flow")
		}
	}
	return nil
}

// ParsePorts reads 443 or 3478-3481.
func ParsePorts(text string) (model.PortRange, error) {
	from, to, dash := strings.Cut(text, "-")
	if !dash {
		to = from
	}
	a, err1 := strconv.ParseUint(strings.TrimSpace(from), 10, 16)
	b, err2 := strconv.ParseUint(strings.TrimSpace(to), 10, 16)
	if err1 != nil || err2 != nil || b < a {
		return model.PortRange{}, fmt.Errorf("%q is not a port, such as 443, or a range, such as 3478-3481", text)
	}
	return model.PortRange{From: uint16(a), To: uint16(b)}, nil
}

// keepRules makes the rules of a category or a tag those of the list. The number of a rule stands in flows and says what
// was tested, so a rule that changed ends, and a new one begins. One that stays keeps its number.
func (tx *Tx) keepRules(ctx context.Context, owner string, id int64, rules []apitypes.RuleTests) error {
	type row struct {
		Number int64              `json:"number"`
		Tests  apitypes.RuleTests `json:"tests"`
	}
	have, err := list[row](ctx, tx, "SELECT jsonb_build_object('number', number, 'tests', tests) FROM rule WHERE "+owner+" = $1 AND ended_at IS NULL ORDER BY place", id)
	if err != nil {
		return err
	}
	free := map[string][]int64{}
	for _, r := range have {
		raw, err := json.Marshal(r.Tests)
		if err != nil {
			return err
		}
		free[string(raw)] = append(free[string(raw)], r.Number)
	}
	for i, r := range rules {
		raw, err := json.Marshal(r)
		if err != nil {
			return err
		}
		if numbers := free[string(raw)]; len(numbers) > 0 {
			free[string(raw)] = numbers[1:]
			_, err = tx.Exec(ctx, "UPDATE rule SET place = $2 WHERE number = $1", numbers[0], i+1)
		} else {
			_, err = tx.Exec(ctx, "INSERT INTO rule ("+owner+", place, tests) VALUES ($1, $2, $3)", id, i+1, raw)
		}
		if err != nil {
			return err
		}
	}
	for _, numbers := range free {
		if _, err := tx.Exec(ctx, "UPDATE rule SET ended_at = now() WHERE number = ANY($1)", numbers); err != nil {
			return err
		}
	}
	return nil
}

// ResetCategory takes the shipped rules again.
func (s *Store) ResetCategory(ctx context.Context, who audit.Actor, id int64) (*apitypes.Category, *Preview, error) {
	if err := Check(who.Viewer, "resetCategory"); err != nil {
		return nil, nil, err
	}
	var out *apitypes.Category
	p, err := s.Change(ctx, who, false, func(ctx context.Context, tx *Tx) error {
		old, err := s.Categories.one(ctx, tx, who.Viewer, id)
		if err != nil {
			return err
		}
		if !old.Shipped {
			return apitypes.NotPossible("The application "+old.Name+" does not come with flo, so there are no shipped rules.", "Look at its history instead.")
		}
		rules, err := list[[]apitypes.RuleTests](ctx, tx, "SELECT shipped FROM category WHERE id = $1", id)
		if err != nil {
			return err
		}
		out, err = s.Categories.UpdateIn(ctx, tx, id, Newest, apitypes.CategoryInput{Name: old.Name, Note: old.Note, Slot: old.Slot, Enabled: old.Enabled, Rules: rules[0]})
		return err
	})
	return out, p, err
}

// History gives the earlier contents of a thing, newest first. PUT one to restore it. kind is group, category, tag,
// organization, dashboard, investigation or watch.
func (s *Store) History(ctx context.Context, who audit.Actor, kind string, id int64) ([]apitypes.Saved, error) {
	var board *apitypes.Dashboard
	see := map[string]func() error{
		"label":        func() error { _, err := s.Labels.Get(ctx, who, id); return err },
		"group":        func() error { _, err := s.Groups.Get(ctx, who, id); return err },
		"category":     func() error { _, err := s.Categories.Get(ctx, who, id); return err },
		"tag":          func() error { _, err := s.Tags.Get(ctx, who, id); return err },
		"organization": func() error { _, err := s.Organizations.Get(ctx, who, id); return err },
		"dashboard": func() (err error) {
			board, err = s.Dashboards.Get(ctx, who, id)
			return err
		},
		"investigation": func() error { _, err := s.Investigations.Get(ctx, who, id); return err },
		"watch":         func() error { _, err := s.Watched.Get(ctx, who, id); return err },
	}[kind]
	if see == nil {
		return nil, apitypes.NotFound("history")
	}
	if err := Check(who.Viewer, "listHistory"); err != nil {
		return nil, err
	}
	if err := see(); err != nil { // the rights of the thing itself hold
		return nil, err
	}
	saved, err := list[apitypes.Saved](ctx, s.db, `SELECT jsonb_build_object('revision', v.revision, 'at', v.at, 'by', coalesce(a.name, 'flo'), 'content', v.content)
		FROM object_version v LEFT JOIN account a ON a.id = v.account_id WHERE v.kind = $1 AND v.object_id = $2 ORDER BY v.revision DESC`, kind, id)
	if err != nil || kind != "dashboard" {
		return saved, err
	}
	seen, opened := []apitypes.Saved{}, false
	for _, v := range saved { // what the dashboard hides from this viewer, its history hides too
		raw, err := json.Marshal(v.Content)
		if err != nil {
			return nil, err
		}
		d, err := s.Dashboards.read(who.Viewer, raw)
		if err != nil {
			return nil, err
		}
		personal := !d.Shared && !board.Mine
		if f := d.Content.Focus; personal && who.Role != model.Admin || !who.Role.Allows(model.Operator) && s.views.restricted(f.Search, f.Selection) { // it was personal then, or about a watched range
			continue
		}
		if v.Content, err = s.Dashboards.content(d); err != nil {
			return nil, err
		}
		seen, opened = append(seen, v), opened || personal
	}
	if opened {
		err = s.openedPersonal(ctx, who, board)
	}
	return seen, err
}

// Audit gives who did what, newest first.
func (s *Store) Audit(ctx context.Context, who audit.Actor, f audit.Filter) (*apitypes.AuditEntryList, error) {
	if err := Check(who.Viewer, "listAudit"); err != nil {
		return nil, err
	}
	if err := plainSearch(f.Find + f.Kind + f.Action + f.By); err != nil {
		return nil, err
	}
	return audit.List(ctx, s.db, f)
}
