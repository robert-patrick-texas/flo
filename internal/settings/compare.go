package settings

import (
	"cmp"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// compare says in words what changes between the two versions of a dry run, and fills Ranges and Warnings.
func (p *Preview) compare() []string {
	was, is := active(p.Before), active(p.After)
	counts := map[string]int{}
	touched := map[uint32]bool{}
	left := map[string][]string{} // name of a group to the ranges that leave it
	codes := siteCodes(p.After)
	for prefix, now := range is {
		before, there := was[prefix]
		if !there {
			counts["added"]++
			before = around(was, prefix)
		}
		moves := false
		if before.Site != now.Site {
			counts["move| to "+codes[now.Site]]++
			moves = true
		}
		for what, differs := range map[string]bool{"get| another scope": before.Scope != now.Scope, "get| another class": before.Class != now.Class,
			"get| another organization": before.Organization != now.Organization, "get| another label": before.Label != now.Label} {
			if differs {
				counts[what]++
				moves = true
			}
		}
		if moves {
			touched[before.Number] = true
			for _, g := range p.After.Groups {
				if !g.Rest && !g.Disabled && holdsRange(p.Before, g.ID, before, 0) && !holdsRange(p.After, g.ID, now, 0) {
					left[g.Name] = append(left[g.Name], prefix.String())
				}
			}
		}
	}
	for prefix, r := range was {
		if _, there := is[prefix]; !there {
			counts["removed"]++
			touched[r.Number] = true
		}
	}
	p.Ranges = slices.Sorted(maps.Keys(touched))
	for _, name := range slices.Sorted(maps.Keys(left)) {
		verb := "leaves"
		if len(left[name]) > 1 {
			verb = "leave"
		}
		p.Warnings = append(p.Warnings, fmt.Sprintf("%s %s the group %s.", refsOf(left[name]), verb, name))
	}
	return sentences(counts)
}

func sentences(counts map[string]int) []string {
	var out []string
	say := func(n int, one, many string) {
		if n == 1 {
			out = append(out, "1 "+one+".")
		} else if n > 1 {
			out = append(out, fmt.Sprintf("%d %s.", n, many))
		}
	}
	say(counts["added"], "new range", "new ranges")
	say(counts["removed"], "range goes away", "ranges go away")
	delete(counts, "added")
	delete(counts, "removed")
	keys := slices.SortedFunc(maps.Keys(counts), func(a, b string) int { return cmp.Or(counts[b]-counts[a], cmp.Compare(a, b)) })
	for i, k := range keys {
		if i == maxSentences {
			out = append(out, "And more.")
			break
		}
		say(counts[k], "range "+strings.Replace(k, "|", "s", 1), "ranges "+strings.Replace(k, "|", "", 1))
	}
	return out
}

// maxSentences keeps the summary readable.
const maxSentences = 10

func active(s *model.Settings) map[netip.Prefix]model.Range {
	m := make(map[netip.Prefix]model.Range, len(s.Ranges))
	for _, r := range s.Ranges {
		if r.Ended == nil {
			m[r.Prefix] = r
		}
	}
	return m
}

func siteCodes(s *model.Settings) map[uint32]string {
	m := map[uint32]string{model.SiteOutside: "outside", model.SiteUnknown: "no site", model.SiteNone: "no site"}
	for _, x := range s.Sites {
		m[x.ID] = x.Code
	}
	return m
}

// around gives the smallest range that holds a prefix which had no range of its own.
func around(all map[netip.Prefix]model.Range, p netip.Prefix) model.Range {
	for bits := p.Bits() - 1; bits > 0; bits-- {
		if r, ok := all[netip.PrefixFrom(p.Addr(), bits).Masked()]; ok {
			return r
		}
	}
	if p.Addr().IsPrivate() {
		return model.Range{Number: model.RangeUnassigned, Site: model.SiteUnknown, Scope: model.ScopePrivate, Class: model.ClassInternal}
	}
	return model.Range{Number: model.RangeInternet, Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet}
}

// holdsRange says that a group holds a range. Providers are no ranges, so they do not matter here.
func holdsRange(s *model.Settings, group uint32, r model.Range, depth int) bool {
	i := slices.IndexFunc(s.Groups, func(g model.Group) bool { return g.ID == group })
	if i < 0 || depth > 50 {
		return false
	}
	in := func(m model.Members) bool {
		return m.Enterprise && !r.Scope.Outside() || r.Class&m.Classes != 0 || slices.Contains(m.Sites, r.Site) || r.Label != 0 && slices.Contains(m.Labels, r.Label) ||
			slices.ContainsFunc(m.Prefixes, func(p netip.Prefix) bool { return p.Bits() <= r.Prefix.Bits() && p.Contains(r.Prefix.Addr()) }) ||
			slices.ContainsFunc(m.Groups, func(g uint32) bool { return holdsRange(s, g, r, depth+1) })
	}
	return in(s.Groups[i].Includes) && !in(s.Groups[i].Excludes)
}
