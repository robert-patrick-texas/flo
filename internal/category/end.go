package category

import (
	"fmt"
	"net/netip"
	"slices"

	"github.com/gaissmai/bart"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// end is one end of a record, with what flo knows of it.
type end struct {
	address  netip.Addr
	port     uint16
	hasPorts bool
	*ranges.End
}

func (t *endTests) match(e end) bool {
	return (len(t.ports) == 0 || e.hasPorts && inPorts(t.ports, e.port)) &&
		(t.prefixes == nil || t.prefixes.Contains(e.address)) &&
		(len(t.labels) == 0 || slices.Contains(t.labels, e.Label)) &&
		(len(t.providers) == 0 || slices.Contains(t.providers, e.Provider)) &&
		(len(t.sites) == 0 || slices.Contains(t.sites, e.Site)) &&
		(t.classes == 0 || t.classes&e.Class != 0) &&
		(len(t.groups) == 0 || inGroups(t.groups, e))
}

func inPorts(ports []model.PortRange, port uint16) bool {
	for _, p := range ports {
		if port >= p.From && port <= p.To {
			return true
		}
	}
	return false
}

func inGroups(groups []*group, e end) bool {
	for _, g := range groups {
		if g.holds(e) {
			return true
		}
	}
	return false
}

// prefixSet gives nil for no prefixes.
func prefixSet(prefixes []netip.Prefix) *bart.Lite {
	if len(prefixes) == 0 {
		return nil
	}
	set := new(bart.Lite)
	for _, p := range prefixes {
		set.Insert(p)
	}
	return set
}

// Limits of groups in groups. A group is worked out for each record, and once more for each way that leads to it.
const (
	maxGroupDepth = model.MaxGroupDepth
	maxGroupTests = 1000
)

// group is a model.Group made ready, for the rules of tags. A disabled one still holds what it holds.
type group struct {
	rest               bool
	includes, excludes members
	depth, tests       int // with the groups inside it
}

type members struct {
	*model.Members
	prefixes *bart.Lite
	groups   []*group
}

func (g *group) holds(e end) bool {
	return (g.rest || g.includes.hold(e)) && !g.excludes.hold(e)
}

func (m *members) hold(e end) bool {
	return m.Enterprise && !e.Scope.Outside() ||
		m.Classes&e.Class != 0 ||
		slices.Contains(m.Sites, e.Site) ||
		e.Label != 0 && slices.Contains(m.Labels, e.Label) ||
		e.Provider != 0 && slices.Contains(m.Providers, e.Provider) ||
		m.prefixes != nil && m.prefixes.Contains(e.address) ||
		inGroups(m.groups, e)
}

// makeGroups makes every group, each with the groups that it names. A group that contains itself is an error: else a
// flow would never come to an end of it.
func makeGroups(in []model.Group) (map[uint32]*group, error) {
	m := groupMaker{source: make(map[uint32]*model.Group, len(in)), made: map[uint32]*group{}, open: map[uint32]bool{}}
	for i := range in {
		m.source[in[i].ID] = &in[i]
	}
	for i := range in {
		if _, err := m.group(in[i].ID); err != nil {
			return nil, err
		}
	}
	return m.made, nil
}

type groupMaker struct {
	source map[uint32]*model.Group
	made   map[uint32]*group
	open   map[uint32]bool // begun: to meet one again means a circle
}

func (m *groupMaker) group(id uint32) (*group, error) {
	if g := m.made[id]; g != nil {
		return g, nil
	}
	x := m.source[id]
	if x == nil {
		return nil, fmt.Errorf("a group names the group %d, which is not in the settings: correct the group", id)
	}
	if m.open[id] {
		return nil, fmt.Errorf("the group %s contains itself: correct the group", x.Name)
	}
	m.open[id] = true
	in, err := m.members(&x.Includes)
	if err != nil {
		return nil, err
	}
	out, err := m.members(&x.Excludes)
	if err != nil {
		return nil, err
	}
	g := &group{rest: x.Rest, includes: in, excludes: out, tests: 1}
	for _, inside := range slices.Concat(in.groups, out.groups) {
		g.depth = max(g.depth, inside.depth)
		g.tests += inside.tests
	}
	if g.depth++; g.depth > maxGroupDepth {
		return nil, fmt.Errorf("the group %s has groups in more than %d levels: name the inner groups directly", x.Name, maxGroupDepth)
	}
	if g.tests > maxGroupTests {
		return nil, fmt.Errorf("the group %s leads to more than %d groups: name fewer groups in it", x.Name, maxGroupTests)
	}
	m.made[id] = g
	return g, nil
}

func (m *groupMaker) members(x *model.Members) (members, error) {
	out := members{Members: x, prefixes: prefixSet(x.Prefixes)}
	for _, id := range x.Groups {
		g, err := m.group(id)
		if err != nil {
			return out, err
		}
		out.groups = append(out.groups, g)
	}
	return out, nil
}
