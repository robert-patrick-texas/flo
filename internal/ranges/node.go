package ranges

import (
	"cmp"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// fact is a value and the row that gave it.
type fact struct {
	value string
	row   *model.SourceRange
}

// loss is a value that another row replaced. The winner's value is "" when that row cleared the field or left it blank.
type loss struct {
	field  string
	loser  fact
	winner fact
	why    reason
}

type reason uint8

const (
	higherSource   reason = iota + 1 // for the same range
	cleared                          // the same, for the class watched or threat
	overruled                        // by a larger range
	masked                           // the same, by a row that overrules every field
	notInFlo                         // a site or an organization that flo does not have
	smallerRange                     // no conflict: that is how ranges nest. So are the next two
	privateAddress                   // the scope of a range around private address space
	noSite                           // the site of an address that is outside, or that no site can hold
)

// flo stands for a row where flo itself decides.
var flo = &model.SourceRange{Source: "flo"}

// node is one prefix with every fact settled, its own and those that it takes from the ranges around it.
type node struct {
	prefix     netip.Prefix
	facts      map[string]fact
	watch      []fact                        // threat and watched, each with its row
	over       map[string]*model.SourceRange // the row that overrules a field in every range inside
	overAll    *model.SourceRange            // the same for all fields. nil: none
	enterprise bool                          // a source says that it is a range of the enterprise
}

// outermost is what holds the ranges that no other one holds.
var outermost = new(node)

// walk settles every prefix, the larger ones first, and gives each one with what lost there.
func (k *known) walk(rows []model.SourceRange, yield func(*node, []loss)) error {
	sorted := make([]*model.SourceRange, len(rows))
	for i := range rows {
		if sorted[i] = &rows[i]; !rows[i].Prefix.IsValid() {
			return fmt.Errorf("a range from %s has no valid prefix", rows[i].Source)
		}
	}
	slices.SortStableFunc(sorted, func(a, b *model.SourceRange) int {
		return cmp.Or(comparePrefix(a.Prefix.Masked(), b.Prefix.Masked()), cmp.Compare(a.Rank, b.Rank))
	})
	around := []*node{outermost}
	for len(sorted) > 0 {
		p := sorted[0].Prefix.Masked()
		n := slices.IndexFunc(sorted, func(r *model.SourceRange) bool { return r.Prefix.Masked() != p })
		if n < 0 {
			n = len(sorted)
		}
		for len(around) > 1 && !Holds(around[len(around)-1].prefix, p) {
			around = around[:len(around)-1]
		}
		settled, lost := k.settle(around[len(around)-1], p, sorted[:n])
		yield(settled, lost)
		around = append(around, settled)
		sorted = sorted[n:]
	}
	return nil
}

// comparePrefix sorts a range before the ranges inside it.
func comparePrefix(a, b netip.Prefix) int {
	return cmp.Or(a.Addr().Compare(b.Addr()), cmp.Compare(a.Bits(), b.Bits()))
}

// settle makes one node from the range around it and the rows for its own prefix, the highest source first.
func (k *known) settle(parent *node, p netip.Prefix, rows []*model.SourceRange) (*node, []loss) {
	n := &node{prefix: p, facts: maps.Clone(parent.facts), over: parent.over, overAll: parent.overAll, enterprise: parent.enterprise}
	if n.facts == nil {
		n.facts = map[string]fact{}
	}
	lost := append(n.enterPrivate(parent), n.overrule(rows)...)
	own := map[string]bool{}
	var tagsClosed *model.SourceRange // the row that says that there are no other tags
	var site *model.SourceRange       // the row that names a site here, also one that flo does not have
	for _, r := range rows {
		for _, s := range fields(r) {
			isTag := strings.HasPrefix(s.field, fieldTag)
			before := n.facts[s.field]
			l := loss{field: s.field, loser: fact{s.value, r}, winner: before}
			switch {
			case beats(n.overAll, r):
				l.winner.row = cmp.Or(before.row, n.overAll)
				l.why = masked
			case beats(n.over[s.field], r):
				l.winner.row = cmp.Or(before.row, n.over[s.field])
				l.why = overruled
			case own[s.field] || isTag && tagsClosed != nil:
				l.winner.row = cmp.Or(before.row, tagsClosed)
				l.why = higherSource
			case !k.has(s):
				l.winner, l.why = fact{row: flo}, notInFlo
				if s.field == fieldSite {
					site = cmp.Or(site, r)
				}
			default:
				if before.row != nil {
					lost = append(lost, loss{s.field, before, fact{s.value, r}, smallerRange})
				}
				n.facts[s.field], own[s.field] = fact{s.value, r}, true
				if s.field == fieldSite && s.value != "" {
					site = cmp.Or(site, r)
				}
				continue
			}
			lost = append(lost, l)
		}
		if clearsTags(r) && tagsClosed == nil && !beats(n.overAll, r) {
			lost = append(lost, n.clearTags(r, own)...)
			tagsClosed = r
		}
	}
	lost = append(lost, n.enterSite(site, own)...)
	n.enterprise = n.enterprise || n.saysEnterprise(site, own)
	return n, append(lost, n.settleWatch(parent.watch, rows)...)
}

func (n *node) outside() bool { return n.facts[fieldScope].value == model.ScopeInternet.String() }

// enterPrivate drops the scope internet where private address space begins, as NewTable does: a range for all of the Internet
// around it does not speak of private addresses. A row for private space itself may say internet.
func (n *node) enterPrivate(parent *node) []loss {
	if !n.outside() || !within(privateSpace, n.prefix) || within(privateSpace, parent.prefix) {
		return nil
	}
	l := loss{fieldScope, n.facts[fieldScope], fact{row: flo}, privateAddress}
	delete(n.facts, fieldScope)
	return []loss{l}
}

// enterSite drops the scope internet of a range around this one when a row names a site here and no scope: it speaks of the
// enterprise. A row that overrules the scope stays in force, such as one for a partner behind a VPN.
func (n *node) enterSite(site *model.SourceRange, own map[string]bool) []loss {
	if site == nil || own[fieldScope] || !n.outside() || beats(n.over[fieldScope], site) {
		return nil
	}
	l := loss{fieldScope, n.facts[fieldScope], fact{row: site}, smallerRange}
	delete(n.facts, fieldScope)
	return []loss{l}
}

// saysEnterprise says that what won for this prefix makes it a range of the enterprise: a scope, a site or the class internal.
// An organization, a function or a tag does not: a partner outside has those too.
func (n *node) saysEnterprise(site *model.SourceRange, own map[string]bool) bool {
	if own[fieldScope] && n.facts[fieldScope].value != "" {
		return !n.outside()
	}
	return site != nil || own[fieldClass] && *n.facts[fieldClass].row.Class&model.ClassInternal != 0
}

// overrule notes which of the rows overrule smaller ranges. One that overrules every field begins with blank facts:
// what it leaves blank stays blank. Only the scope of the range around it stays, because it decides what counts.
func (n *node) overrule(rows []*model.SourceRange) (lost []loss) {
	for _, r := range rows {
		switch r.Overrule {
		case "all":
			if beats(n.overAll, r) {
				continue
			}
			n.overAll = r
			for f, before := range n.facts {
				if f != fieldScope && !beats(n.over[f], r) {
					lost = append(lost, loss{f, before, fact{"", r}, smallerRange})
					delete(n.facts, f)
				}
			}
		case "fields":
			n.over = maps.Clone(n.over)
			if n.over == nil {
				n.over = map[string]*model.SourceRange{}
			}
			for _, s := range fields(r) {
				if !beats(n.over[s.field], r) {
					n.over[s.field] = r
				}
			}
		}
	}
	return lost
}

// beats says that a row which overrules is of a higher source than r. A row of the same source is an exception.
func beats(by, r *model.SourceRange) bool { return by != nil && by.Rank < r.Rank }

// clearTags takes away the tags of the ranges around, and keeps those that higher rows gave here.
func (n *node) clearTags(r *model.SourceRange, own map[string]bool) (lost []loss) {
	for f, before := range n.facts {
		if strings.HasPrefix(f, fieldTag) && !own[f] {
			lost = append(lost, loss{f, before, fact{"", r}, smallerRange})
			delete(n.facts, f)
		}
	}
	return lost
}

// settleWatch adds up the classes watched and threat. No overrule and no smaller range hides them. Only the word
// none takes one away, in a row whose source is as high as the one that gave it. For the same prefix it must be higher.
func (n *node) settleWatch(around []fact, rows []*model.SourceRange) (lost []loss) {
	var clearing *model.SourceRange
	for _, r := range rows {
		if r.Class == nil {
			continue
		}
		if *r.Class == 0 {
			clearing = cmp.Or(clearing, r)
			continue
		}
		bits := *r.Class & watchClasses
		switch {
		case bits == 0:
		case clearing != nil && clearing.Rank < r.Rank:
			lost = append(lost, loss{fieldClass, fact{bits.String(), r}, fact{"", clearing}, cleared})
		default:
			n.watch = append(n.watch, fact{bits.String(), r})
		}
	}
	for _, w := range around {
		if clearing != nil && clearing.Rank <= w.row.Rank {
			lost = append(lost, loss{fieldClass, w, fact{"", clearing}, smallerRange})
			continue
		}
		n.watch = append(n.watch, w)
	}
	return lost
}

// watched gives the classes that settleWatch found.
func (n *node) watched() (c model.Class) {
	for _, w := range n.watch {
		c |= *w.row.Class & watchClasses
	}
	return c
}
