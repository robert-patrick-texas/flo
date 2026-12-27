package settings

import (
	"cmp"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// compare says in words what changes between the two versions of a dry run, and fills Ranges and Warnings.
func (p *Preview) compare() []string {
	was, is := versionOf(p.Before), versionOf(p.After)
	counts := map[string]int{}
	touched := map[uint32]bool{}
	left := map[string][]string{} // name of a group to the ranges that leave it
	codes := siteCodes(p.After)
	for prefix, now := range is.active {
		before, there := was.active[prefix]
		if !there {
			counts["added"]++
			before = was.around(prefix)
			p.Fresh = append(p.Fresh, Fresh{prefix, before.Number})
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
			if there {
				p.Own = append(p.Own, before.Number)
			}
			for _, g := range p.After.Groups {
				if !g.Rest && !g.Disabled && was.holds(g.ID, prefix, before, 0) && !is.holds(g.ID, prefix, now, 0) {
					left[g.Name] = append(left[g.Name], prefix.String())
				}
			}
		}
	}
	for prefix, r := range was.active {
		if _, there := is.active[prefix]; !there {
			counts["removed"]++
			touched[r.Number] = true
			p.Own = append(p.Own, r.Number)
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

// version is one of the two that compare looks at.
type version struct {
	groups []model.Group
	active map[netip.Prefix]model.Range
	space  *ranges.Table // what the collector says of an address that no range holds, and the published lists
}

func versionOf(s *model.Settings) version {
	v := version{groups: s.Groups, active: make(map[netip.Prefix]model.Range, len(s.Ranges)), space: ranges.TableOf(&model.Settings{Providers: s.Providers})}
	for _, r := range s.Ranges {
		if r.Ended == nil {
			v.active[r.Prefix] = r
		}
	}
	return v
}

func siteCodes(s *model.Settings) map[uint32]string {
	m := map[uint32]string{model.SiteOutside: "outside", model.SiteUnknown: "no site", model.SiteNone: "no site"}
	for _, x := range s.Sites {
		m[x.ID] = x.Code
	}
	return m
}

// around gives what flo says of a prefix which had no range of its own: the smallest range that holds it, or the kind of
// address space. As for the collector, a range for much of the Internet does not hold the private space inside it.
func (v version) around(p netip.Prefix) model.Range {
	e := v.space.Find(p.Addr())
	for bits := p.Bits() - 1; bits > 0; bits-- {
		if r, ok := v.active[netip.PrefixFrom(p.Addr(), bits).Masked()]; ok {
			if r.Scope.Outside() && !e.Scope.Outside() {
				break
			}
			return r
		}
	}
	return model.Range{Number: e.Range, Site: e.Site, Scope: e.Scope, Class: e.Class}
}

// holds says that a group holds a prefix, with the facts of r. It is the rule of internal/query (memberOf).
func (v version) holds(group uint32, p netip.Prefix, r model.Range, depth int) bool {
	i := slices.IndexFunc(v.groups, func(g model.Group) bool { return g.ID == group })
	if i < 0 || depth > model.MaxGroupDepth {
		return false
	}
	in := func(m model.Members) bool {
		return m.Enterprise && !r.Scope.Outside() || r.Class&m.Classes != 0 || slices.Contains(m.Sites, r.Site) || r.Label != 0 && slices.Contains(m.Labels, r.Label) ||
			r.Scope.Outside() && slices.Contains(m.Providers, v.space.ListOf(p)) ||
			slices.ContainsFunc(m.Prefixes, func(x netip.Prefix) bool { return ranges.Holds(x, p) }) ||
			slices.ContainsFunc(m.Groups, func(g uint32) bool { return v.holds(g, p, r, depth+1) })
	}
	return (v.groups[i].Rest || in(v.groups[i].Includes)) && !in(v.groups[i].Excludes)
}
