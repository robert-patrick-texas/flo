package api

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	onceLeast   = 0.01 // a smaller part of an interface is no finding: a router can lose a packet with records
	onceSources = 5    // named in a finding
	mostOnly    = 50   // sites of an interface, as the contract has it
	mostBehind  = 8    // gateways of a site
)

// finder says of the sample what counted twice, and what counted nowhere. It looks at what the routers sent, and at the settings only to say what would
// mend it.
type finder struct {
	s             *model.Settings
	rules         *counting.Rules
	at            int64 // ms: the end of the hour
	sites         map[uint32]*model.Site
	routers       map[uint32]*model.Router
	counters      map[uint32][]uint32
	arrived       map[seat]float64 // all bytes of the hour, by the interface that they came in by
	whole         map[uint32]bool  // the sites with a full coverage of what they send
	conversations int64
	counted       map[seat]*countedAt
	counts        map[uint32]bool // the sites of which something counted
	several       map[string]*severalTimes
	lost          []*onceGroup
}

// amount is what the sample has of something: all of it, and what its largest source sent.
type amount struct{ seen, largest float64 }

func (a amount) plus(b amount) amount { return amount{a.seen + b.seen, max(a.largest, b.largest)} }

// all is how much there is of it, about, for a person to read. A source is in the sample whole or not at all. So the largest one stands for itself alone: that
// there are 64 of its size is no guess to make. The others stand for 64 each.
func (a amount) all() float64 {
	one := min(a.largest, a.seen)
	return one + (a.seen-one)*oneIn
}

// times is the same with 64 for each source. What flo proposes goes by it: many a site has only one source in the sample.
func (a amount) times() float64 { return a.seen * oneIn }

func (g *onceGroup) amount() amount { return amount{g.Bytes, g.Largest} }

// countedAt is what counts at an interface. alone is the part that counts nowhere else, by the site of the source.
type countedAt struct {
	amount
	alone map[uint32]amount
}

// part is what a site sends that counts here and nowhere else, as a part of all that counts here.
func (c *countedAt) part(site uint32) float64 { return c.alone[site].seen / c.seen }

// severalTimes are the conversations that counted at the same few interfaces.
type severalTimes struct {
	at           []seat
	exact, other int64             // of those that show it: with the same amounts, and with others
	same         map[uint32]amount // by the site of the source
}

func newFinder(s *model.Settings, at int64, arrived map[seat]float64, whole map[uint32]bool) *finder {
	f := &finder{s: s, rules: counting.New(s), at: at, sites: map[uint32]*model.Site{}, routers: map[uint32]*model.Router{}, counters: counting.Counters(s), arrived: arrived, whole: whole,
		counted: map[seat]*countedAt{}, counts: map[uint32]bool{}, several: map[string]*severalTimes{}}
	for i := range s.Sites {
		f.sites[s.Sites[i].ID] = &s.Sites[i]
	}
	for i := range s.Routers {
		f.routers[s.Routers[i].ID] = &s.Routers[i]
	}
	return f
}

func (f *finder) take(g *onceGroup) {
	f.conversations += g.Number
	for _, x := range g.Counted {
		c := f.counted[x]
		if c == nil {
			c = &countedAt{alone: map[uint32]amount{}}
			f.counted[x] = c
		}
		f.counts[g.Site] = true
		if c.amount = c.plus(g.amount()); len(g.Counted) == 1 {
			c.alone[g.Site] = c.alone[g.Site].plus(g.amount())
		}
	}
	switch {
	case len(g.Counted) == 0 && len(g.Kept) > 0:
		f.lost = append(f.lost, g)
	case len(g.Counted) > 1:
		key := fmt.Sprint(g.Counted)
		p := f.several[key]
		if p == nil {
			p = &severalTimes{at: g.Counted, same: map[uint32]amount{}}
			f.several[key] = p
		}
		if g.Judged && g.Exact {
			p.exact += g.Number
		} else if g.Judged {
			p.other += g.Number
		}
		if g.Same {
			p.same[g.Site] = p.same[g.Site].plus(g.amount())
		}
	}
}

// twice says whether these interfaces counted the same packets. Two routers that share the load each count their own packets of a conversation, also
// nearly the same number of them. But no two of them are the same to the byte, unless a conversation is small.
func (p *severalTimes) twice() bool { return p.exact > 0 && p.exact >= p.other }

func (f *finder) interfaceOf(x seat) *model.Interface {
	return f.rules.Interface(uint32(x>>32), uint32(x), f.at)
}

func (f *finder) siteOf(x seat) uint32 {
	if r := f.routers[uint32(x>>32)]; r != nil {
		return r.Site
	}
	return 0
}

// ours is a site that people gave, and that can enter at an interface: one behind a firewall enters only there.
func (f *finder) ours(site uint32) *model.Site {
	if x := f.sites[site]; site >= model.FirstNumber && x != nil && !x.Deleted {
		return x
	}
	return nil
}

// again gives the interface where a packet counted once too often: where it came by on its way, and not at the site that sent it.
func (f *finder) again(source uint32, at []seat) seat {
	last := at[len(at)-1]
	for _, x := range at {
		if port := f.interfaceOf(x); port != nil && counting.Meets(port.Role) && f.siteOf(x) != source {
			last = x
		}
	}
	return last
}

// miscount is one interface with what is wrong there.
type miscount struct {
	kind  apitypes.CountedOnceFindingKind
	at    seat
	site  uint32 // the one that it is about, where its gateways matter
	from  map[uint32]amount
	pairs []*severalTimes
	why   lostWhy
	amount
	mend  []uint32 // the sites of the whole new list. nil: no setting mends it, or flo cannot say which one
	bare  float64  // the part of what counts here and nowhere else whose addresses no range covers: a list of sites would leave it out
	left  int      // the sites that count here and nowhere else, and that the new list lacks
	least float64  // their part
}

// add takes some more of what a site sent.
func (x *miscount) add(site uint32, a amount) {
	x.from[site], x.amount = x.from[site].plus(a), x.plus(a)
}

// share is the part of a miscount in what counts at its interface, or in what arrived there.
func (f *finder) share(x *miscount, of func(amount) float64) float64 {
	all := f.arrived[x.at]
	if x.kind == "twice" {
		all = of(f.counted[x.at].amount)
	} else if all == 0 {
		return 1
	}
	return min(1, of(x.amount)/all)
}

func (f *finder) findings(ref func(kind string, id uint32) apitypes.Ref) []apitypes.CountedOnceFinding {
	var all []*miscount
	double := map[seat]*miscount{}
	for _, key := range slices.Sorted(maps.Keys(f.several)) {
		p := f.several[key]
		if !p.twice() {
			continue
		}
		for site, a := range p.same {
			at := f.again(site, p.at)
			x := double[at]
			if x == nil {
				x = &miscount{kind: "twice", at: at, from: map[uint32]amount{}}
				double[at], all = x, append(all, x)
			}
			if x.add(site, a); !slices.Contains(x.pairs, p) {
				x.pairs = append(x.pairs, p)
			}
		}
	}
	all = slices.DeleteFunc(append(all, f.nowhere()...), func(x *miscount) bool { return f.interfaceOf(x.at) == nil || f.share(x, amount.times) < onceLeast })
	f.mends(all)
	out := []apitypes.CountedOnceFinding{}
	for _, x := range all {
		port := f.interfaceOf(x.at)
		y := apitypes.CountedOnceFinding{Kind: x.kind, Interface: ref("interface", port.ID), Router: ref("router", port.Router), Site: ref("site", f.siteOf(x.at)), Role: apitypes.InterfaceRole(port.Role.String()),
			Share: f.share(x, amount.all), Bytes: x.all(), Sources: []apitypes.Ref{}}
		if arrived := f.arrived[x.at]; arrived > 0 {
			y.Bytes = min(y.Bytes, y.Share*arrived)
		}
		var names []string
		for _, site := range byAmount(x.from) {
			r := ref("site", site)
			if names = append(names, r.Name); len(y.Sources) < onceSources {
				y.Sources = append(y.Sources, r)
			}
		}
		if x.kind == "twice" {
			f.sayTwice(&y, x, port, names, ref)
		} else {
			f.sayNowhere(&y, x, port, names, ref)
		}
		out = append(out, y)
	}
	slices.SortStableFunc(out, func(a, b apitypes.CountedOnceFinding) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Interface.Id, b.Interface.Id))
	})
	return out
}

// byAmount gives the sites with the most first.
func byAmount(of map[uint32]amount) []uint32 {
	return slices.SortedFunc(maps.Keys(of), func(a, b uint32) int { return cmp.Or(cmp.Compare(of[b].seen, of[a].seen), cmp.Compare(a, b)) })
}

func (f *finder) sayTwice(y *apitypes.CountedOnceFinding, x *miscount, port *model.Interface, names []string, ref func(string, uint32) apitypes.Ref) {
	y.Text = fmt.Sprintf("%s of what counts here has counted already. It comes from %s.", format.Percent(y.Share), format.Some(names, 3))
	if x.mend != nil {
		way := "a server network"
		if port.Role == model.RoleCloud {
			way = "a cloud"
		}
		y.Next = fmt.Sprintf("It crosses %s after it has counted. ", way)
		if x.bare >= onceLeast {
			y.Next += fmt.Sprintf("But %s of what counts here comes from addresses that no range covers. Give them ranges first, or they count nowhere.", format.Percent(x.bare))
			return
		}
		y.Mend = mendOf("only_sites", x.mend, ref)
		y.Next += fmt.Sprintf("Let this interface count only sources at %s.", format.Some(namesOf(y.Mend.Sites), 5))
		if x.left > 0 {
			y.Next += fmt.Sprintf(" But then %s of what counts here counts nowhere. It comes from %s that the list lacks.", format.Percent(x.least), format.Plural(int64(x.left), "site"))
		}
		return
	}
	same := func(p *severalTimes) bool {
		return !slices.ContainsFunc(p.at, func(a seat) bool { return f.siteOf(a) != f.siteOf(x.at) })
	}
	noAddress := func(p *severalTimes) bool { // of one that counts only some sites: the router before it needs them to know that this one counts the packet
		return slices.ContainsFunc(p.at, func(a seat) bool {
			port := f.interfaceOf(a)
			return port != nil && counting.Meets(port.Role) && len(port.Only) > 0 && len(port.Addresses) == 0
		})
	}
	switch {
	case port.Role == model.RoleFirewall:
		y.Next = "Another router got the same packets from a firewall. Two routers at one firewall need a link of their own between them."
	case slices.ContainsFunc(x.pairs, same):
		y.Next = "Another router of this site counts it too. Give each interface toward hosts all its addresses, so that flo knows who hands it on."
	case slices.ContainsFunc(x.pairs, noAddress):
		y.Next = "Another router counts it too, and flo has no address of one of the two interfaces. Give each interface toward hosts all its addresses, so that flo knows who hands it on."
	default:
		y.Next = "It leaves this server network and comes back onto it at another data center. No setting mends that: only a direct route does."
	}
}

// mends finds the change that mends each of these. One look can find several mistakes in one list: the gateways of a site, or the sites of an interface.
// Then each mend has the whole list that mends them all, so that the second one that an admin confirms takes nothing away from the first.
func (f *finder) mends(all []*miscount) {
	gateways, only := map[uint32][]uint32{}, map[seat]*miscount{}
	for _, x := range all {
		if port := f.interfaceOf(x.at); x.kind == "twice" {
			if x.mend = f.enter(x, port); x.mend != nil {
				only[x.at] = x
			}
		}
	}
	for _, x := range slices.SortedStableFunc(slices.Values(all), func(a, b *miscount) int { return cmp.Compare(b.seen, a.seen) }) {
		switch at := f.siteOf(x.at); {
		case x.why == notNamed:
			twice, list := only[x.at], f.interfaceOf(x.at).Only
			if twice != nil {
				list = twice.mend
			}
			if list = with(list, mostOnly, byAmount(x.from)...); list == nil {
				continue
			}
			if x.mend = list; twice != nil {
				twice.mend = list
			}
		case f.canMend(x, at):
			list := gateways[x.site]
			if list == nil {
				list = f.sites[x.site].Gateways
			}
			if more := with(list, mostBehind, at); more != nil {
				gateways[x.site] = more
			}
		}
	}
	for _, x := range all {
		if at, list := f.siteOf(x.at), gateways[x.site]; f.canMend(x, at) && slices.Contains(list, at) {
			x.mend = list
		}
	}
}

// with adds sites to a list that lacks them. nil: they are too many.
func with(list []uint32, most int, more ...uint32) []uint32 {
	list = slices.Clone(list)
	for _, id := range more {
		if !slices.Contains(list, id) {
			list = append(list, id)
		}
	}
	if len(list) > most {
		return nil
	}
	return list
}

// mendOf writes the change of a list of sites.
func mendOf(field apitypes.CountedOnceMendField, sites []uint32, ref func(string, uint32) apitypes.Ref) (out apitypes.CountedOnceMend) {
	out.Field = field
	for _, id := range sites {
		out.Sites = append(out.Sites, ref("site", id))
	}
	return out
}

func namesOf(list []apitypes.Ref) (names []string) {
	for _, r := range list {
		names = append(names, r.Name)
	}
	return names
}

// enter gives the sites whose traffic enters at an interface, so that it counts nothing twice: its own, and those that count nowhere else. nil: that would
// change nothing. A data center that people named at a server network stays: its servers are there, and only their way counts twice. The list takes away what every
// other site sends. So it has the small sites too while it has room, and x says what it lacks.
func (f *finder) enter(x *miscount, port *model.Interface) []uint32 {
	if !counting.Meets(port.Role) {
		return nil
	}
	c, list := f.counted[x.at], []uint32{}
	servers := func(site *model.Site) bool {
		return port.Role == model.RoleHosts && site != nil && site.Kind != model.FieldSite
	}
	enters := func(id uint32) bool { // a site can do both. Then the larger part says what it is, and a small one is what another router lost
		return x.from[id].seen == 0 || c.part(id) >= onceLeast && (servers(f.ours(id)) || x.from[id].seen <= c.alone[id].seen)
	}
	for _, id := range port.Only {
		if servers(f.ours(id)) || enters(id) {
			list = append(list, id)
		}
	}
	if own := f.ours(f.siteOf(x.at)); own != nil && !own.Walled() && port.Role == model.RoleHosts && !slices.Contains(list, own.ID) {
		list = append(list, own.ID)
	}
	for _, id := range byAmount(c.alone) {
		site, part := f.ours(id), c.part(id)
		switch is := enters(id); {
		case site == nil:
			x.bare += part
		case site.Walled() || slices.Contains(list, id) || len(port.Only) > 0 && !slices.Contains(port.Only, id):
		case is && len(list) < mostOnly:
			list = append(list, id)
		case is || part >= onceLeast:
			x.left, x.least = x.left+1, x.least+part
		}
	}
	slices.Sort(list)
	if len(list) == 0 || len(list) > mostOnly || slices.Equal(list, slices.Sorted(slices.Values(port.Only))) {
		return nil
	}
	return list
}
