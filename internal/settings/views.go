package settings

import (
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// views says what the selection and the search text of a link, a dashboard, a panel or an alert rule are about. The parser
// of the pages reads the text: a second one would miss what the first one finds.
type views struct {
	of     model.SettingsSource
	search *query.Querier
	lists  atomic.Pointer[watchList]
}

func viewsOf(s model.SettingsSource) *views {
	return &views{of: s, search: query.New(query.Options{Settings: s})} // without a directory it asks no database
}

// everything is a viewer from whom the parser hides nothing.
var everything = model.Viewer{Role: model.Operator}

// restricted says that a view names what no read-only account knows: the class watched or threat, a group made of them, or a
// range that only the list of those ranges names (D-32). Any other range that is watched shows as if it were not.
func (v *views) restricted(search string, selection []apitypes.Term) bool {
	now := v.of.Current()
	read, err := v.search.Parse(context.Background(), everything, search)
	return err != nil || slices.ContainsFunc(slices.Concat(selection, read.Terms), v.about) ||
		// A word that means nothing can still show the range to whoever reads the text.
		len(read.Mistakes) > 0 && slices.ContainsFunc(now.Ranges, func(r model.Range) bool {
			return r.WatchOnly && strings.Contains(strings.ToLower(search), r.Prefix.String())
		})
}

// about is restricted for one term.
func (v *views) about(t apitypes.Term) bool {
	_, field, _ := model.FindField(t.Field)
	return slices.ContainsFunc(t.Values, func(value string) bool {
		number, _ := strconv.ParseUint(value, 10, 32)
		switch field.Name {
		case "class":
			var c model.Class
			return c.UnmarshalText([]byte(strings.ToLower(value))) == nil && c.Restricted()
		case "group":
			return v.search.WatchGroup(uint32(number))
		case "range":
			if v.list().numbers[uint32(number)] {
				return true
			}
		}
		return v.watchOnly(value)
	})
}

// watchOnly says that a text is a range, or an address that is a range by itself, that only the list of watched and threat
// ranges names.
func (v *views) watchOnly(text string) bool {
	p, err := netip.ParsePrefix(text)
	if a, not := netip.ParseAddr(text); not == nil {
		p, err = netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()), nil
	}
	return err == nil && v.list().prefixes[p.Masked()]
}

// watchList has the ranges of one version of the settings that nothing but the watch list names.
type watchList struct {
	of       *model.Settings
	numbers  map[uint32]bool
	prefixes map[netip.Prefix]bool
}

func (v *views) list() *watchList {
	now := v.of.Current()
	if l := v.lists.Load(); l != nil && l.of == now {
		return l
	}
	l := &watchList{now, map[uint32]bool{}, map[netip.Prefix]bool{}}
	inForce := map[netip.Prefix]bool{} // it says more than one that has ended
	for i := range now.Ranges {
		r := &now.Ranges[i]
		if r.WatchOnly {
			l.numbers[r.Number] = true
		}
		if r.Ended == nil {
			inForce[r.Prefix], l.prefixes[r.Prefix] = true, r.WatchOnly
		} else if r.WatchOnly && !inForce[r.Prefix] {
			l.prefixes[r.Prefix] = true
		}
	}
	v.lists.Store(l)
	return l
}

// hidePanels takes the panels away that a read-only account may not see. It does not say so: that would tell.
func (s *Store) hidePanels(v model.Viewer, d *apitypes.Dashboard) {
	if v.Role.Allows(model.Operator) {
		return
	}
	d.Content.Panels = slices.DeleteFunc(d.Content.Panels, func(p apitypes.Panel) bool {
		return s.views.restricted(p.Query.Search, p.Query.Selection) || s.views.restrictedBody(p.Ask)
	})
}

// restrictedBody is restricted for the body of a route that a panel or a pin asks. One that does not have the form of a
// view is restricted.
func (v *views) restrictedBody(body map[string]any) bool {
	var view apitypes.GraphQuery // it has the fields of a Focus, and the hosts that are open
	raw, err := json.Marshal(body)
	if err == nil {
		err = json.Unmarshal(raw, &view)
	}
	return err != nil || v.restricted(view.Search, append(view.Selection, apitypes.Term{Field: "host", Values: view.Open}))
}

// hidePins takes the pins away that a read-only account may not see, by their question or by an answer that an operator got.
func (s *Store) hidePins(v model.Viewer, x *apitypes.Investigation) {
	if v.Role.Allows(model.Operator) {
		return
	}
	x.Pins = slices.DeleteFunc(x.Pins, func(p apitypes.Pin) bool {
		return Check(v, string(p.Source)) != nil || s.views.restrictedBody(p.Ask) || s.views.tells(p.Ask) || s.views.tells(p.Answer)
	})
}

// tells says that a question or an answer names what no read-only account knows, however deep it stands: as a Ref, as the class
// of an address, or as the range itself.
func (v *views) tells(value any) bool {
	switch x := value.(type) {
	case []any:
		return slices.ContainsFunc(x, v.tells)
	case map[string]any:
		kind, _ := x["kind"].(string)
		id, _ := x["id"].(string)
		class, _ := x["class"].(string)
		if v.about(apitypes.Term{Field: "class", Values: []string{class}}) || id != "" && slices.Contains([]string{"class", "group", "range"}, kind) && v.about(apitypes.Term{Field: kind, Values: []string{id}}) {
			return true
		}
		if columns, ok := x["columns"].([]any); ok && v.rowsTell(columns, x["rows"]) {
			return true
		}
		for _, part := range x {
			if v.tells(part) {
				return true
			}
		}
	case string:
		return slices.ContainsFunc(strings.Split(x, " <-> "), v.watchOnly) // so a row for a conversation is written
	}
	return false
}

// rowsTell says so of the rows of an Answer: what their keys mean stands in its columns.
func (v *views) rowsTell(columns []any, rows any) bool {
	list, _ := rows.([]any)
	return slices.ContainsFunc(list, func(row any) bool {
		fields, _ := row.(map[string]any)
		keys, _ := fields["key"].([]any)
		for i := range min(len(keys), len(columns)) {
			key, _ := keys[i].(map[string]any)
			field, _ := columns[i].(string)
			id, _ := key["id"].(string)
			if v.about(apitypes.Term{Field: field, Values: []string{id}}) {
				return true
			}
		}
		return false
	})
}

// restrictedRule says that a rule is about watched or threat ranges: read-only accounts never see it (D-26).
func (v *views) restrictedRule(kind string, focus apitypes.Focus) bool {
	return kind == "contact" || v.restricted(focus.Search, focus.Selection)
}

// next is a source of settings that are not in force yet.
type next struct{ *model.Settings }

func (n next) Current() *model.Settings { return n.Settings }

// restrictViews marks the alert rules and the dashboards again: only the watch list may name a range since this version, or
// something else names it too.
func (tx *Tx) restrictViews(ctx context.Context, now *model.Settings) error {
	views := viewsOf(next{now})
	for _, table := range []string{"alert_rule", "dashboard"} {
		type row struct {
			ID         int64          `json:"id"`
			Kind       string         `json:"kind"`
			Restricted bool           `json:"restricted"`
			Focus      apitypes.Focus `json:"focus"`
		}
		rows, err := list[row](ctx, tx, "SELECT jsonb_build_object('id', x.id, 'kind', to_jsonb(x)->'kind', 'restricted', x.restricted, 'focus', x.content->'focus') FROM "+table+" x WHERE x.deleted_at IS NULL")
		if err != nil {
			return err
		}
		for _, r := range rows {
			if is := views.restrictedRule(r.Kind, r.Focus); is != r.Restricted {
				if _, err := tx.Exec(ctx, "UPDATE "+table+" SET restricted = $2 WHERE id = $1", r.ID, is); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
