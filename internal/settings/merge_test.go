package settings

import (
	"net/netip"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// The two functions of package ranges, as short as these tests allow: the smallest range with a value wins, and the
// higher source for the same range. There is no overrule here.
var (
	mergeRanges  model.MergeRanges = shortMerge
	finishRanges FinishRanges      = shortFinish
)

func inside(outer, p netip.Prefix) bool { return outer.Bits() <= p.Bits() && outer.Contains(p.Addr()) }

func shortMerge(rows []model.SourceRange, names *model.Settings) (out []model.Range, lost []model.RangeConflict, err error) {
	rows = slices.Clone(rows)
	slices.SortStableFunc(rows, func(a, b model.SourceRange) int {
		if a.Prefix.Bits() != b.Prefix.Bits() {
			return b.Prefix.Bits() - a.Prefix.Bits()
		}
		return a.Rank - b.Rank
	})
	seen := map[netip.Prefix]bool{}
	for _, row := range rows {
		if seen[row.Prefix] {
			continue
		}
		seen[row.Prefix] = true
		r := model.Range{Prefix: row.Prefix, Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet}
		var site, organization, function *string
		var siteFrom model.SourceRange
		var class model.Class
		for _, x := range rows {
			if !inside(x.Prefix, row.Prefix) {
				continue
			}
			if x.Site != nil && site == nil {
				site, siteFrom = x.Site, x
			} else if x.Site != nil && x.Prefix == siteFrom.Prefix && *x.Site != *site {
				lost = append(lost, model.RangeConflict{Prefix: x.Prefix, Field: "site", Winner: siteFrom.Source, WinnerValue: *site, Loser: x.Source, LoserValue: *x.Site})
			}
			if organization == nil {
				organization = x.Organization
			}
			if function == nil {
				function = x.Function
			}
			if x.Class != nil {
				class |= *x.Class
			}
		}
		for _, s := range names.Sites {
			if site != nil && s.Code == *site {
				r.Site, r.Scope, r.Class = s.ID, model.ScopePrivate, model.ClassInternal
			}
		}
		for _, o := range names.Organizations {
			if organization != nil && o.Code == *organization {
				r.Organization = o.ID
			}
		}
		if function != nil {
			r.Function = *function
		}
		r.Class |= class
		out = append(out, r)
	}
	return out, lost, nil
}

func shortFinish(all []model.Range, labels map[netip.Prefix]uint32) {
	for i := range all {
		r := &all[i]
		best := -1
		for _, x := range all {
			if x.Ended == nil && x.Number != r.Number && inside(x.Prefix, r.Prefix) && x.Prefix.Bits() > best {
				best, r.Parent = x.Prefix.Bits(), x.Number
				if r.Ended != nil {
					r.Site, r.Scope, r.Class, r.Organization = x.Site, x.Scope, x.Class, x.Organization
				}
			}
		}
		if best < 0 {
			r.Parent = model.RangeInternet
			if r.Ended != nil {
				r.Site, r.Scope, r.Class = model.SiteOutside, model.ScopeInternet, model.ClassInternet
			}
		}
		best = -1
		for p, l := range labels {
			if inside(p, r.Prefix) && p.Bits() > best {
				best, r.Label = p.Bits(), l
			}
		}
	}
}
