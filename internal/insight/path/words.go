package path

import (
	"slices"
	"strconv"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// few is how many routers a sentence names.
const few = 3

// words says what the order rests on, and what it cannot know.
func (n *Network) words(order []*node, links, cut int) string {
	if len(order) == 0 {
		return "No router saw this direction. Either nothing was sent, or it went by routers that send flo no flows."
	}
	var out []string
	switch {
	case len(order) == 1:
		out = append(out, "Only one router saw it, so there is no order to find.")
	case links > 0:
		out = append(out, "From next hops and the addresses of interfaces.")
	default:
		out = append(out, "From the place where the traffic entered, and from the sites and roles of the interfaces. No next hop leads from one of these routers to another.")
	}
	if !slices.ContainsFunc(order, func(x *node) bool { return x.counted }) {
		out = append(out, "No router counted it where it entered, so a router before the first one can be missing.")
	}
	none, strange, quiet, guess := n.gaps(order)
	var beside []string
	for i, x := range order {
		if name := n.name(x.Router); (x.Beside || i+1 < len(order) && order[i+1].Beside) && !slices.Contains(beside, name) {
			beside = append(beside, name)
		}
	}
	if len(order) > 1 {
		if len(none) > 0 {
			out = append(out, some(none)+" sent no next hop.")
		}
		if len(strange) > 0 {
			out = append(out, some(strange)+" named a next hop that is no address of a router in flo, such as one of a carrier.")
		}
	}
	if len(quiet) > 0 {
		out = append(out, "A next hop is "+some(quiet)+", and no record of this traffic came from there.")
	}
	if len(beside) > 0 {
		out = append(out, "Side by side, each with a part of the traffic: "+some(beside)+".")
	}
	if len(guess) > 0 {
		out = append(out, "The place of "+some(guess)+" is a guess.")
	}
	if cut > 0 {
		out = append(out, format.Plural(cut, "more place")+" with less traffic "+map[bool]string{true: "is", false: "are"}[cut == 1]+" left out.")
	}
	return strings.Join(out, " ")
}

// gaps names the routers without a next hop, those whose next hop is not in flo, those that should have seen the traffic, and those
// whose place is a guess.
func (n *Network) gaps(order []*node) (none, strange, quiet, guess []string) {
	add := func(list *[]string, name string) {
		if !slices.Contains(*list, name) {
			*list = append(*list, name)
		}
	}
	for _, x := range order {
		name := n.name(x.Router)
		if !x.Sure {
			add(&guess, name)
		}
		if x.stage >= exit {
			continue // where it went from here is known
		}
		if len(x.nexts) == 0 {
			add(&none, name)
		}
		for _, next := range x.nexts {
			owners := n.owners[model.PlainAddress(next)]
			switch {
			case len(owners) == 0:
				add(&strange, name)
			case len(n.targets(x, next, order)) == 0 && !next.IsLinkLocalUnicast() && owners[0].Router != x.Router:
				add(&quiet, n.name(owners[0].Router))
			}
		}
	}
	return none, strange, quiet, guess
}

func (n *Network) name(router uint32) string {
	if r := n.routers[router]; r != nil {
		return r.Name
	}
	return "Router " + strconv.FormatUint(uint64(router), 10)
}

// some names the first ones of a list, and says how many more there are: in the words of the notes of an answer.
func some(names []string) string {
	if more := len(names) - few; more > 0 {
		return strings.Join(names[:few], ", ") + " and " + strconv.Itoa(more) + " more"
	}
	return strings.Join(names, ", ")
}
