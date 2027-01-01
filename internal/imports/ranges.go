package imports

import (
	"context"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// held is what a source said of a prefix until now.
type held struct {
	Prefix       netip.Prefix
	Site         *string
	Scope        *string
	Class        *string
	Organization *string
	Function     *string
	Tags         map[string]string
	Overrule     *string
	Expires      *time.Time
	Reason       *string
	Origin       *string
}

func or(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func day(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.Format(time.DateOnly)
}

func (h *held) values() values {
	v := values{"site": or(h.Site), "scope": or(h.Scope), "class": or(h.Class), "organization": or(h.Organization), "function": or(h.Function), "overrule": or(h.Overrule), "expires": day(h.Expires), "reason": or(h.Reason)}
	for key, value := range h.Tags {
		v["tag "+key] = value
	}
	return v
}

// said gives the word none for a value that was cleared on purpose.
func said(s *string) string {
	if s == nil {
		return ""
	}
	return text(*s, none)
}

// values gives what a row says, by the words of the table range_entry. What it does not say is not there.
func (e *entry) values() values {
	v := values{"site": said(e.Site), "organization": said(e.Organization), "function": said(e.Function), "overrule": e.Overrule, "reason": e.Reason, "expires": day(&e.Expires)}
	if e.Scope != nil {
		v["scope"] = none
		if *e.Scope != 0 && *e.Scope != model.ScopeNone {
			v["scope"] = e.Scope.String()
		}
	}
	if e.Class != nil {
		v["class"] = text(e.Class.ForReader().String(), none)
	}
	for key, value := range e.Tags {
		v["tag "+key] = text(value, none)
	}
	for k, x := range v {
		if x == "" {
			delete(v, k)
		}
	}
	return v
}

// fill takes over what is there and the row does not say.
func (e *entry) fill(h *held) error {
	word := func(to **string, from *string) {
		if *to == nil && from != nil {
			v := strings.TrimSpace(*from)
			if v == none {
				v = ""
			}
			*to = &v
		}
	}
	word(&e.Site, h.Site)
	word(&e.Organization, h.Organization)
	word(&e.Function, h.Function)
	if e.Scope == nil && h.Scope != nil {
		e.Scope = new(model.Scope)
		if *h.Scope != none {
			if err := e.Scope.UnmarshalText([]byte(*h.Scope)); err != nil {
				return err
			}
		}
	}
	if e.Class == nil && h.Class != nil {
		e.Class = new(model.Class)
		if *h.Class != none {
			if err := e.Class.UnmarshalText([]byte(*h.Class)); err != nil {
				return err
			}
		}
	}
	e.Overrule, e.Reason = text(e.Overrule, or(h.Overrule)), text(e.Reason, or(h.Reason))
	if e.Expires.IsZero() && h.Expires != nil {
		e.Expires = *h.Expires
	}
	tags := map[string]string{}
	for _, list := range []map[string]string{h.Tags, e.Tags} {
		for k, v := range list {
			if tags[k] = v; v == none {
				tags[k] = ""
			}
		}
	}
	e.Tags = tags
	return nil
}

// ranges writes the rows of one source. A source of its own says everything each time, so what it no longer names goes, and a
// value that it leaves out is not said any more. A file only adds and changes, unless the person says that it is the whole.
func (c *change) ranges(ctx context.Context, list []entry) error {
	if list == nil {
		return nil
	}
	have, err := all(ctx, c.tx, func(h *held) string { return h.Prefix.String() }, "SELECT prefix, site, scope, class, organization, function, tags, overrule, expires, reason, origin FROM range_entry WHERE source_id = $1", c.from.source)
	if err != nil {
		return err
	}
	codes, err := c.codes(ctx)
	if err != nil {
		return err
	}
	whole := !c.from.file || c.choice.replace
	named := make(map[string]bool, len(list))
	var rows []settings.Entry
	for i := range list {
		e := &list[i]
		object := e.Prefix.String()
		if named[object] { // two views of one source can hold a range twice
			c.note("The source has these ranges twice, and flo takes the first: %s.", object)
			continue
		}
		named[object] = true
		c.right(e, codes)
		old := have[object]
		if old != nil && c.from.file && old.Origin == nil && c.edited(e, old, whole) {
			continue
		}
		before, after := values{}, e.values()
		if old != nil {
			if !whole {
				if err := e.fill(old); err != nil {
					return err
				}
			}
			before, after = differ(old.values(), withEmpty(old.values(), e.values()))
		}
		c.row(e.line, object, old != nil, before, after)
		if old == nil || len(after) > 0 {
			e.Origin = text(e.Origin, c.from.name)
			rows = append(rows, e.Entry)
			if c.store.Expired(e.Expires) {
				c.note("The last day of these ranges is over, so they have no effect: %s.", object)
			}
		}
	}
	var remove []netip.Prefix
	if whole {
		remove = c.missing(have, named)
	}
	if len(c.plan.Mistakes) > 0 || len(rows)+len(remove) == 0 {
		return nil
	}
	_, _, _, err = c.tx.PutEntries(ctx, c.from.source, rows, remove)
	return err
}

// withEmpty adds the fields that are there now and that the row no longer says.
func withEmpty(before, after values) values {
	for k := range before {
		if _, there := after[k]; !there {
			after[k] = ""
		}
	}
	return after
}

// edited asks before a file replaces what a person typed. It says whether the row stays as it is.
func (c *change) edited(e *entry, old *held, whole bool) bool {
	says := e.values()
	if whole {
		says = withEmpty(old.values(), says)
	}
	before, after := differ(old.values(), says)
	for field := range before {
		if before[field] == "" {
			delete(after, field) // a gap that the file fills is nobody's edit
		}
	}
	if len(after) == 0 || c.choice.edits {
		return false
	}
	for _, field := range slices.Sorted(maps.Keys(after)) {
		c.ask(clash{kind: "range", object: e.Prefix.String(), field: field, winnerValue: before[field], loserValue: after[field]})
	}
	c.plan.Same++
	return true
}

// codes are the sites and organizations that a row can name, by their codes in one case.
func (c *change) codes(ctx context.Context) (map[string]string, error) {
	type code struct{ Kind, Code string }
	have, err := all(ctx, c.tx, func(x *code) string { return x.Kind + " " + strings.ToLower(x.Code) },
		"SELECT 'site', code FROM site WHERE deleted_at IS NULL UNION ALL SELECT 'organization', code FROM organization WHERE deleted_at IS NULL")
	out := make(map[string]string, len(have))
	for k, x := range have {
		out[k] = x.Code
	}
	return out, err
}

// right brings codes into the form in which flo has them. In a file a code that flo does not have is a mistake. In another system it is
// not: one wrong row there must not stop the rest, and the next source decides about that value.
func (c *change) right(e *entry, codes map[string]string) {
	for field, p := range map[string]*string{"site": e.Site, "organization": e.Organization} {
		if p == nil || *p == "" {
			continue
		}
		if known, ok := codes[field+" "+strings.ToLower(*p)]; ok {
			*p = known
		} else if c.from.file {
			c.mistake(e.line, field, "%q is not the code of one that flo has", *p)
		} else {
			c.note("flo has no "+field+" with these codes, so it takes that value from the next source: %s.", *p)
		}
	}
}

// missing gives the ranges that the source no longer has. Too many, or the last ones of a site, wait for an admin.
func (c *change) missing(have map[string]*held, named map[string]bool) (remove []netip.Prefix) {
	left, lost := map[string]bool{}, map[string]bool{}
	for _, object := range slices.Sorted(maps.Keys(have)) {
		h := have[object]
		if named[object] || c.from.file && h.Origin == nil && !c.choice.edits {
			if !named[object] {
				c.ask(clash{kind: "range", object: object, field: "range", winnerValue: object})
			}
			left[strings.ToUpper(or(h.Site))] = true
			continue
		}
		lost[strings.ToUpper(or(h.Site))] = true
		remove = append(remove, h.Prefix)
		c.removed(object, h.values())
	}
	c.tooMany(len(remove), len(have), "ranges")
	var empty []string
	for site := range lost {
		if site != "" && site != strings.ToUpper(none) && !left[site] {
			empty = append(empty, site)
		}
	}
	if slices.Sort(empty); len(empty) > 0 {
		c.approval = append(c.approval, "It would take the last range of these sites: "+names(empty)+".")
	}
	return remove
}

type watch struct {
	ID                                    int64
	Prefix, Class, Owner, Reason, Expires string
	Source                                string
	Enabled                               bool
}

// watchList writes the watched and threat ranges of a file of ranges to their own list. Its owner there is the name of the file.
func (c *change) watchList(ctx context.Context, list []watched) error {
	if !c.from.file || list == nil {
		return nil
	}
	have, err := all(ctx, c.tx, func(w *watch) string { return w.Class + " " + w.Prefix }, `SELECT id, prefix::text, class, owner, reason, coalesce(expires::text, ''), source, disabled_at IS NULL FROM watch_range WHERE deleted_at IS NULL`)
	if err != nil {
		return err
	}
	named := map[string]bool{}
	for _, w := range list {
		key := w.class + " " + w.prefix
		named[key] = true
		if err := c.watch(ctx, w, have[key]); err != nil {
			return err
		}
	}
	return c.leftOut(ctx, len(have), "watched and threat ranges", func(yield func(gone) bool) {
		for key, w := range have {
			if w.Source == "csv" && !named[key] && !yield(gone{"the", w.Class + " range " + w.Prefix, w.ID, c.store.Watched.DeleteIn}) {
				return
			}
		}
	})
}

func (c *change) watch(ctx context.Context, w watched, old *watch) error {
	object := w.class + " range " + w.prefix
	in := apitypes.WatchRangeInput{Prefix: w.prefix, Class: apitypes.WatchRangeInputClass(w.class), Owner: c.from.name, Reason: text(w.reason, "From the file "+c.from.name), Enabled: true, Confirm: !c.dry}
	if w.expires != "" {
		in.Expires = &w.expires
	}
	if old == nil {
		c.row(w.line, object, false, nil, values{"class": w.class, "reason": in.Reason, "expires": w.expires})
		return c.try(ctx, w.line, w.prefix, func() error {
			_, _, err := c.store.Watched.CreateIn(ctx, c.tx, in)
			return err
		})
	}
	before, after := values{"reason": old.Reason, "expires": old.Expires}, values{"reason": text(w.reason, old.Reason), "expires": text(w.expires, old.Expires)}
	before, after = differ(before, after)
	after = c.settle("watch", object, old.Source, before, after)
	c.row(w.line, object, true, before, after)
	if len(after) == 0 {
		return nil
	}
	in.Owner, in.Enabled = old.Owner, old.Enabled
	in.Reason = text(after["reason"], old.Reason)
	if to := text(after["expires"], old.Expires); to != "" {
		in.Expires = &to
	}
	return c.try(ctx, w.line, w.prefix, func() error {
		_, err := c.store.Watched.UpdateIn(ctx, c.tx, old.ID, settings.Newest, in)
		return err
	})
}

// shown names the watched and threat ranges of a file of which it says something else too: such a range is known from elsewhere than the
// list of those ranges, so a read-only account sees it, without the class (D-32).
func shown(d *data) string {
	secret := make(map[string]bool, len(d.watched))
	for _, w := range d.watched {
		secret[w.prefix] = true
	}
	var out []string
	for _, e := range d.entries {
		if secret[e.Prefix.String()] {
			out = append(out, e.Prefix.String())
		}
	}
	if len(out) == 0 {
		return ""
	}
	return fmt.Sprintf("Everybody sees these ranges, because the file gives them a site, a scope or another fact. Only operators and admins see that they are watched or a threat: %s. "+
		"To hide a range, give only its prefix, class, reason and expires.", names(out))
}

// outsiders names the public ranges with an organization, a function or tags that flo still takes as outside: a partner has those
// too. after are the settings that the import gives.
func outsiders(list []entry, after *model.Settings) string {
	facts := make(map[netip.Prefix]*model.Range, len(after.Ranges))
	for i := range after.Ranges {
		if r := &after.Ranges[i]; r.Ended == nil {
			facts[r.Prefix] = r
		}
	}
	var out []string
	for _, e := range list {
		r := facts[e.Prefix]
		if r != nil && r.Scope.Outside() && r.Class&model.ClassExtranet == 0 && (e.Scope == nil || !e.Scope.Outside()) && (or(e.Organization) != "" || or(e.Function) != "" || len(e.Tags) > 0) {
			out = append(out, e.Prefix.String())
		}
	}
	if len(out) == 0 {
		return ""
	}
	return fmt.Sprintf("flo takes these public ranges as outside the enterprise, because no site, scope or class says that they are yours: %s.", names(out))
}
