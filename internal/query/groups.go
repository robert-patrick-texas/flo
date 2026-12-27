package query

import (
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// maxGroupDepth stops a circle that slipped through: publishing refuses it.
const maxGroupDepth = model.MaxGroupDepth

// ordered gives the groups in the order in which a flow is put in one. Disabled ones are passed over, and for a reader
// also those that would show what is watched.
func (ix *index) ordered(reader bool) []*model.Group {
	var out []*model.Group
	for i := range ix.s.Groups {
		if g := &ix.s.Groups[i]; !g.Disabled && (!reader || !ix.restricted(g, 0)) {
			out = append(out, g)
		}
	}
	slices.SortStableFunc(out, func(a, b *model.Group) int { return a.Order - b.Order })
	return out
}

// WatchGroup says that a group is made of watched or threat ranges. No read-only account sees it, or a view with it.
func (q *Querier) WatchGroup(id uint32) bool {
	ix := q.current()
	return ix.groups[id] != nil && ix.restricted(ix.groups[id], 0)
}

// restricted says that a group is made of watched or threat ranges.
func (ix *index) restricted(g *model.Group, depth int) bool {
	if g.Includes.Classes.Restricted() || g.Excludes.Classes.Restricted() {
		return true
	}
	return depth < maxGroupDepth && slices.ContainsFunc(slices.Concat(g.Includes.Groups, g.Excludes.Groups), func(id uint32) bool {
		return ix.groups[id] != nil && ix.restricted(ix.groups[id], depth+1)
	})
}

// member is the condition that the address at one side is in a group.
func (b *builder) member(id uint32, side string, depth int) string {
	g := b.q.ix.groups[id]
	if g == nil || depth > maxGroupDepth {
		return "0"
	}
	includes, excludes := b.anyOf(&g.Includes, side, depth), b.anyOf(&g.Excludes, side, depth)
	switch {
	case g.Rest && excludes == "":
		return "1"
	case g.Rest:
		return not(excludes)
	case includes == "":
		return "0"
	case excludes == "":
		return includes
	}
	return and(includes, not(excludes))
}

// anyOf is true for an address that any list of m names. "" when the lists are empty.
func (b *builder) anyOf(m *model.Members, side string, depth int) string {
	ix := b.q.ix
	var any []string
	if m.Enterprise {
		any = append(any, b.col("scope", side)+" != "+itoa(model.ScopeInternet))
	}
	if len(m.Sites) > 0 {
		any = append(any, in(b.col("site", side), b.a.ids(m.Sites)))
	}
	if m.Classes != 0 {
		any = append(any, "bitAnd("+b.col("class", side)+", "+itoa(m.Classes)+") != 0")
	}
	var numbers []uint32
	numbers = append(numbers, m.Providers...)
	for i := range ix.s.Ranges {
		r := &ix.s.Ranges[i]
		named := r.Label != 0 && slices.Contains(m.Labels, r.Label) || len(m.Providers) > 0 && slices.Contains(m.Providers, ix.listOf(r))
		for _, p := range m.Prefixes {
			named = named || ranges.Holds(p.Masked(), r.Prefix)
		}
		if named {
			numbers = append(numbers, r.Number)
		}
	}
	if len(numbers) > 0 {
		any = append(any, in(b.col("range", side), b.a.ids(numbers)))
	}
	for _, id := range m.Groups {
		any = append(any, b.member(id, side, depth+1))
	}
	return or(any...)
}

// facts gives the columns that the groups of a question need.
func (ix *index) facts(ids []uint32, need map[string]bool, depth int) {
	for _, id := range ids {
		g := ix.groups[id]
		if g == nil || depth > maxGroupDepth {
			continue
		}
		for _, m := range []*model.Members{&g.Includes, &g.Excludes} {
			need["scope"] = need["scope"] || m.Enterprise
			need["site"] = need["site"] || len(m.Sites) > 0
			need["class"] = need["class"] || m.Classes != 0
			need["range"] = need["range"] || len(m.Labels)+len(m.Providers)+len(m.Prefixes) > 0
			ix.facts(m.Groups, need, depth+1)
		}
	}
}
