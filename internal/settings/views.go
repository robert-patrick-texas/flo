package settings

import (
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// restricted says that a view selects watched or threat ranges: by their class, or by naming such a range, which a
// read-only account does not know either (D-26). A view is the selection and the search text of a link, a dashboard, a
// panel or an alert rule. The query layer marks the same ones for an operator: apitypes.Chip.
func restricted(now *model.Settings, search string, selection []apitypes.Term) bool {
	return hidden(search) || slices.ContainsFunc(slices.Concat(selection, searched(search)), func(t apitypes.Term) bool {
		_, field, _ := model.FindField(t.Field)
		return slices.ContainsFunc(t.Values, func(v string) bool {
			if field.Name == "class" {
				return hidden(v)
			}
			p, err := netip.ParsePrefix(v)
			number, _ := strconv.ParseUint(v, 10, 32)
			if err != nil && (field.Name != "range" || number == 0) {
				return false
			}
			for i := range now.Ranges {
				if r := &now.Ranges[i]; r.Class.Restricted() && (r.Number == uint32(number) || err == nil && r.Prefix == p.Masked()) {
					return true
				}
			}
			return false
		})
	})
}

func hidden(text string) bool {
	text = strings.ToLower(text)
	return strings.Contains(text, "watched") || strings.Contains(text, "threat")
}

// searched reads a search text as far as this package needs it: what is written as field:value,value, and prefixes.
// contract/query.md has the rules, under "The search box", and internal/query reads all of it.
func searched(text string) []apitypes.Term {
	var out []apitypes.Term
	for _, word := range unquoted(text, " \t\n") {
		word = strings.TrimPrefix(word, "-")
		field, values, _ := strings.Cut(word, ":")
		if _, err := netip.ParsePrefix(word); err == nil { // one of IPv6 has colons
			field, values = "address", word
		}
		t := apitypes.Term{Field: strings.ToLower(field)}
		for _, v := range unquoted(values, ",") {
			t.Values = append(t.Values, strings.ReplaceAll(v, `"`, ""))
		}
		out = append(out, t)
	}
	return out
}

// unquoted cuts a text at each of the characters of at that is not inside quotes.
func unquoted(text, at string) []string {
	const mark = '\x00' // no stored text has it
	quoted := false
	return strings.FieldsFunc(strings.Map(func(r rune) rune {
		quoted = quoted != (r == '"')
		if !quoted && strings.ContainsRune(at, r) {
			return mark
		}
		return r
	}, text), func(r rune) bool { return r == mark })
}

// hideWatched takes the selections about watched and threat ranges out of a dashboard for a read-only account: the
// selection itself says what is watched (D-26). It is the same rule as that of a link: see OpenShare.
func (s *Store) hideWatched(v model.Viewer, d *apitypes.Dashboard) {
	if v.Role.Allows(model.Operator) {
		return
	}
	now := s.Current()
	if f := &d.Content.Focus; restricted(now, f.Search, f.Selection) {
		f.Search, f.Selection = "", nil
	}
	for i := range d.Content.Panels {
		p := &d.Content.Panels[i]
		if restricted(now, p.Query.Search, p.Query.Selection) || restrictedBody(now, p.Ask) {
			*p = apitypes.Panel{Id: p.Id, Width: p.Width, Height: p.Height, Wall: p.Wall, Visual: "text", Title: "Hidden", Text: "Only operators see watched and threat ranges."}
		}
	}
}

// restrictedBody is restricted for the body of a route that a panel asks. One that does not have the form of a view is hidden.
func restrictedBody(now *model.Settings, body map[string]any) bool {
	var view struct {
		Search    string
		Selection []apitypes.Term
	}
	raw, err := json.Marshal(body)
	if err == nil {
		err = json.Unmarshal(raw, &view)
	}
	return err != nil || hidden(string(raw)) || restricted(now, view.Search, view.Selection)
}

// restrictedRule says that a rule is about watched or threat ranges: read-only accounts never see it (D-26).
func restrictedRule(now *model.Settings, kind string, focus apitypes.Focus) bool {
	return kind == "contact" || restricted(now, focus.Search, focus.Selection)
}

// restrictRules marks the alert rules again: a range that a rule names may be watched since this version, or not any more.
func (tx *Tx) restrictRules(ctx context.Context, now *model.Settings) error {
	rules, err := list[apitypes.AlertRule](ctx, tx, "SELECT jsonb_build_object('id', id, 'kind', kind, 'restricted', restricted, 'content', content) FROM alert_rule WHERE deleted_at IS NULL")
	if err != nil {
		return err
	}
	for _, r := range rules {
		if is := restrictedRule(now, string(r.Kind), r.Content.Focus); is != r.Restricted {
			if _, err := tx.Exec(ctx, "UPDATE alert_rule SET restricted = $2 WHERE id = $1", r.Id, is); err != nil {
				return err
			}
		}
	}
	return nil
}
