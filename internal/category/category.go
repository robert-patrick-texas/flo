// Package category says what a flow is, on its arrival: its application category, by the first rule that matches,
// and its tags. The number of the rule stands in the flow and says why. docs/design/addresses.md has the rules.
package category

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// Rules are the categories and tags of one version of the settings, made ready for fast tests. They never change, so
// every worker may use them at once.
type Rules struct {
	categories []category
	tags       []tag
}

type category struct {
	id    uint16
	rules []rule
}

type tag struct {
	id       uint32
	rules    []rule
	from, to *int64 // in ms. nil: no limit
}

// New makes the rules. An error means that the settings are not complete, and names what to correct.
func New(s *model.Settings) (*Rules, error) {
	groups, err := makeGroups(s.Groups)
	if err != nil {
		return nil, err
	}
	c := new(Rules)
	for _, x := range s.Categories {
		if x.Disabled {
			continue // its flows go to the next one that matches
		}
		rules, err := makeRules(x.Rules, groups)
		if err != nil {
			return nil, fmt.Errorf("the category %s: %w", x.Name, err)
		}
		c.categories = append(c.categories, category{x.ID, rules})
	}
	for _, x := range s.Tags {
		if x.Deleted {
			continue // a disabled one still marks: only the pages hide it
		}
		rules, err := makeRules(x.Rules, groups)
		if err != nil {
			return nil, fmt.Errorf("the tag %s: %w", x.Name, err)
		}
		t := tag{id: x.ID, rules: rules}
		if x.From != nil {
			t.from = new(x.From.UnixMilli())
		}
		if x.To != nil {
			t.to = new(x.To.UnixMilli())
		}
		c.tags = append(c.tags, t)
	}
	slices.SortFunc(c.tags, func(a, b tag) int { return cmp.Compare(a.id, b.id) })
	return c, nil
}

// Category gives the category of the first rule that matches, and the number of that rule.
func (c *Rules) Category(r *model.Record, src, dst *ranges.End) (id uint16, rule uint32) {
	for i := range c.categories {
		if n := firstMatch(c.categories[i].rules, r, src, dst); n != 0 {
			return c.categories[i].id, n
		}
	}
	return model.Unclassified, model.RuleNone
}

// Tags gives the tags whose rules match, sorted. A tag with a start and an end marks the flows that began in that time.
// It allocates only when there is a tag.
func (c *Rules) Tags(r *model.Record, src, dst *ranges.End) (ids []uint32) {
	from, _ := r.Span()
	for i := range c.tags {
		t := &c.tags[i]
		if t.from != nil && from < *t.from || t.to != nil && from >= *t.to {
			continue
		}
		if firstMatch(t.rules, r, src, dst) != 0 {
			ids = append(ids, t.id)
		}
	}
	return ids
}
