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
	"github.com/robert-patrick-texas/flo/internal/query"
)

// views says what the selection and the search text of a link, a dashboard, a panel or an alert rule are about. The parser
// of the pages reads the text: a second one would miss what the first one finds.
type views struct {
	of     model.SettingsSource
	search *query.Querier
}

func viewsOf(s model.SettingsSource) *views {
	return &views{s, query.New(query.Options{Settings: s})} // without a directory it asks no database
}

// everything is a viewer from whom the parser hides nothing.
var everything = model.Viewer{Role: model.Operator}

// restricted says that a view selects watched or threat ranges: by their class, or by naming such a range, which a
// read-only account does not know either (D-26).
func (v *views) restricted(search string, selection []apitypes.Term) bool {
	now := v.of.Current()
	read, err := v.search.Parse(context.Background(), everything, search)
	return err != nil || slices.ContainsFunc(slices.Concat(selection, read.Terms), func(t apitypes.Term) bool { return about(now, t) }) ||
		// A word that means nothing can still show the range to whoever reads the text.
		len(read.Mistakes) > 0 && slices.ContainsFunc(now.Ranges, func(r model.Range) bool {
			return r.Class.Restricted() && strings.Contains(strings.ToLower(search), r.Prefix.String())
		})
}

// about says that a term names a watched or threat range, or the class.
func about(now *model.Settings, t apitypes.Term) bool {
	_, field, _ := model.FindField(t.Field)
	return slices.ContainsFunc(t.Values, func(v string) bool {
		if field.Name == "class" {
			var c model.Class
			return c.UnmarshalText([]byte(strings.ToLower(v))) == nil && c.Restricted()
		}
		p, err := netip.ParsePrefix(v)
		if a, not := netip.ParseAddr(v); not == nil { // a range can be one address
			p, err = netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()), nil
		}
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
}

// hideWatched takes the selections about watched and threat ranges out of a dashboard for a read-only account: the
// selection itself says what is watched (D-26). It is the same rule as that of a link: see OpenShare.
func (s *Store) hideWatched(v model.Viewer, d *apitypes.Dashboard) {
	if v.Role.Allows(model.Operator) {
		return
	}
	if f := &d.Content.Focus; s.views.restricted(f.Search, f.Selection) {
		f.Search, f.Selection = "", nil
	}
	for i := range d.Content.Panels {
		p := &d.Content.Panels[i]
		if s.views.restricted(p.Query.Search, p.Query.Selection) || s.views.restrictedBody(p.Ask) {
			*p = apitypes.Panel{Id: p.Id, Width: p.Width, Height: p.Height, Wall: p.Wall, Visual: "text", Title: "Hidden", Text: "Only operators see watched and threat ranges."}
		}
	}
}

// restrictedBody is restricted for the body of a route that a panel asks. One that does not have the form of a view is hidden.
func (v *views) restrictedBody(body map[string]any) bool {
	var view apitypes.GraphQuery // it has the fields of a Focus, and the hosts that are open
	raw, err := json.Marshal(body)
	if err == nil {
		err = json.Unmarshal(raw, &view)
	}
	return err != nil || v.restricted(view.Search, append(view.Selection, apitypes.Term{Field: "host", Values: view.Open}))
}

// restrictedRule says that a rule is about watched or threat ranges: read-only accounts never see it (D-26).
func (v *views) restrictedRule(kind string, focus apitypes.Focus) bool {
	return kind == "contact" || v.restricted(focus.Search, focus.Selection)
}

// next is a source of settings that are not in force yet.
type next struct{ *model.Settings }

func (n next) Current() *model.Settings { return n.Settings }

// restrictRules marks the alert rules again: a range that a rule names may be watched since this version, or not any more.
func (tx *Tx) restrictRules(ctx context.Context, now *model.Settings) error {
	rules, err := list[apitypes.AlertRule](ctx, tx, "SELECT jsonb_build_object('id', id, 'kind', kind, 'restricted', restricted, 'content', content) FROM alert_rule WHERE deleted_at IS NULL")
	if err != nil {
		return err
	}
	views := viewsOf(next{now})
	for _, r := range rules {
		if is := views.restrictedRule(string(r.Kind), r.Content.Focus); is != r.Restricted {
			if _, err := tx.Exec(ctx, "UPDATE alert_rule SET restricted = $2 WHERE id = $1", r.Id, is); err != nil {
				return err
			}
		}
	}
	return nil
}
