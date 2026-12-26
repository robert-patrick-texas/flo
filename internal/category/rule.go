package category

import (
	"errors"
	"fmt"
	"slices"

	"github.com/gaissmai/bart"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// rule is a model.Rule made ready. A test that it does not have is empty.
type rule struct {
	number    uint32
	dscp      uint64 // one bit for each value
	protocols []uint8
	apps      []string
	end       *endTests // nil: it tests neither end
}

// endTests are the tests that one end alone must pass, all of them.
type endTests struct {
	ports     []model.PortRange
	prefixes  *bart.Lite
	labels    []uint32
	providers []uint32
	sites     []uint32
	classes   model.Class
	groups    []*group
}

func makeRules(in []model.Rule, groups map[uint32]*group) ([]rule, error) {
	out := make([]rule, 0, len(in))
	for i := range in {
		x := &in[i]
		r := rule{number: x.Number, protocols: x.Protocols, apps: x.RouterApps}
		if x.Number == 0 {
			return nil, errors.New("a rule has no number: publish the settings again")
		}
		for _, d := range x.DSCP {
			if d > 63 {
				return nil, fmt.Errorf("rule %d tests DSCP %d, and the highest is 63: correct the rule", x.Number, d)
			}
			r.dscp |= 1 << d
		}
		e := endTests{ports: x.Ports, prefixes: prefixSet(x.Prefixes), labels: x.Labels, providers: x.Providers, sites: x.Sites, classes: x.Classes}
		for _, id := range x.Groups {
			g := groups[id]
			if g == nil {
				return nil, fmt.Errorf("rule %d tests the group %d, which is not in the settings: correct the rule", x.Number, id)
			}
			e.groups = append(e.groups, g)
		}
		if e.any() {
			r.end = &e
		}
		if r.dscp == 0 && len(r.protocols) == 0 && len(r.apps) == 0 && r.end == nil {
			return nil, fmt.Errorf("rule %d tests nothing, so it would take every flow: give it a test", x.Number)
		}
		out = append(out, r)
	}
	return out, nil
}

func (e *endTests) any() bool {
	return len(e.ports) > 0 || e.prefixes != nil || len(e.labels) > 0 || len(e.providers) > 0 || len(e.sites) > 0 || e.classes != 0 || len(e.groups) > 0
}

func firstMatch(rules []rule, r *model.Record, src, dst *ranges.End) uint32 {
	for i := range rules {
		if rules[i].matches(r, src, dst) {
			return rules[i].number
		}
	}
	return 0
}

// matches says that every test holds. Ports and addresses are tested on the same end, and either end will do.
func (x *rule) matches(r *model.Record, src, dst *ranges.End) bool {
	switch {
	case x.dscp != 0 && x.dscp&(1<<r.DSCP) == 0,
		len(x.protocols) > 0 && !slices.Contains(x.protocols, r.Protocol),
		len(x.apps) > 0 && !slices.Contains(x.apps, r.App):
		return false
	}
	if x.end == nil {
		return true
	}
	hasPorts := HasPorts(r.Protocol)
	return x.end.match(end{r.Src, r.SrcPort, hasPorts, src}) || x.end.match(end{r.Dst, r.DstPort, hasPorts, dst})
}

// HasPorts says that a protocol has ports: TCP, UDP, DCCP, SCTP and UDP-Lite. The port fields of any other one hold
// something else, such as the type of an ICMP message.
func HasPorts(protocol uint8) bool {
	switch protocol {
	case 6, 17, 33, 132, 136:
		return true
	}
	return false
}
