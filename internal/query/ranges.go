package query

import (
	"cmp"
	"maps"
	"net/netip"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// renumber finds the new ranges that change the answer, and the moment up to which records carry the number of a larger
// range. from is the start of the oldest period, or of the oldest data.
func (q *question) renumber(from int64) {
	q.fresh, q.until = nil, 0 // a question can read more than one period
	if q.family[0] == hosts5m[0] && q.hostTerm() {
		q.sinceHost(from)
		return
	}
	if !q.need["range"] {
		return
	}
	for i := range q.ix.s.Ranges {
		r := &q.ix.s.Ranges[i]
		if r.Since.UnixMilli() <= from || r.Ended != nil || q.reader && r.WatchOnly || !q.matters(r) {
			continue
		}
		q.fresh = append(q.fresh, r)
		q.until = max(q.until, r.Since.UnixMilli())
	}
	if q.until > 0 {
		q.until = settledIn(q.until)
	}
}

// settledIn is when the summaries surely have what a new range changed. The collector takes new settings within seconds.
// Whole hours let the summary go on without an edge.
func settledIn(ms int64) int64 { return (ms + 5*minute + hour - 1) / hour * hour }

// sinceHost finds up to when host_5m has nothing of the host that is named, because it was no address of the enterprise.
func (q *question) sinceHost(from int64) {
	for _, t := range q.terms {
		if t.field != "host" {
			continue
		}
		if since := q.ix.enterpriseSince(t.addrs[0]); since > from {
			q.until = settledIn(since)
		}
	}
}

// matters says that a new range gives another answer to this question than the range around it.
func (q *question) matters(r *model.Range) bool {
	around := q.around(r)
	if q.has("range") {
		return true
	}
	if q.has("label") && r.Label != around.Label || q.has("organization") && r.Organization != around.Organization {
		return true
	}
	for _, t := range q.terms {
		switch t.field {
		case "label":
			if r.Label != around.Label && (slices.Contains(t.ids, r.Label) != slices.Contains(t.ids, around.Label)) {
				return true
			}
		case "organization":
			if r.Organization != around.Organization {
				return true
			}
		case "range":
			selected := func(number uint32, p netip.Prefix) bool {
				return slices.Contains(t.ids, number) || q.ix.named(t.ids, p)
			}
			if selected(r.Number, r.Prefix) != selected(q.before(r), around.Prefix) {
				return true
			}
		case "provider":
			if q.ix.table().Listed(r.Prefix) {
				return true
			}
		case "group":
			if slices.ContainsFunc(t.ids, func(id uint32) bool { return q.ix.regrouped(id, r, around, 0) }) {
				return true
			}
		}
	}
	if q.has("provider") && q.ix.table().Listed(r.Prefix) {
		return true
	}
	return q.has("group") && slices.ContainsFunc(q.ix.s.Groups, func(g model.Group) bool { return q.ix.regrouped(g.ID, r, around, 0) })
}

// regrouped says that a group holds a range and not the one around it, or the other way, by what a range number tells.
func (ix *index) regrouped(id uint32, r, around *model.Range, depth int) bool {
	g := ix.groups[id]
	if g == nil || depth > maxGroupDepth {
		return false
	}
	for _, m := range []*model.Members{&g.Includes, &g.Excludes} {
		held := func(x *model.Range) bool {
			return slices.Contains(m.Labels, x.Label) || slices.ContainsFunc(m.Prefixes, func(p netip.Prefix) bool { return x.Prefix.IsValid() && ranges.Holds(p.Masked(), x.Prefix) })
		}
		if held(r) != held(around) || (len(m.Providers) > 0 && ix.table().Listed(r.Prefix)) {
			return true
		}
		if slices.ContainsFunc(m.Groups, func(id uint32) bool { return ix.regrouped(id, r, around, depth+1) }) {
			return true
		}
	}
	return false
}

// around gives the range around one, or a row without facts.
func (q *question) around(r *model.Range) *model.Range {
	if p := q.ix.ranges[r.Parent]; p != nil {
		return p
	}
	return &model.Range{}
}

// before gives the number that a flow of a new range carries from the time before it: a published list has its own.
func (q *question) before(r *model.Range) uint32 {
	n := r.Parent
	if q.reader {
		n = q.ix.shown(n)
	}
	return q.ix.listed(n, r.Prefix)
}

func (ix *index) listed(number uint32, p netip.Prefix) uint32 {
	if number == model.RangeInternet {
		return cmp.Or(ix.table().ListOf(p), number)
	}
	return number
}

// named says that a prefix is in one of the ranges that a term names.
func (ix *index) named(ids []uint32, p netip.Prefix) bool {
	return p.IsValid() && slices.ContainsFunc(ids, func(id uint32) bool { return ix.ranges[id] != nil && ranges.Holds(ix.ranges[id].Prefix, p) })
}

// ranged says that the range numbers of a row are worked out, and not used as they are stored.
func (b *builder) ranged() bool { return b.t.hosts() && len(b.q.fresh) > 0 }

// number gives the range number of one side of a record. One from before a new range carries the number of a larger range. Its
// address says that it belongs to the new one, unless its number is of a range inside that. There is one lookup for each
// length of a prefix: on the first day of flo every range is new, and one for each range makes a statement that ClickHouse
// refuses.
func (b *builder) number(side string) string {
	stored := side + "_range"
	var known pairs // the length of each range
	for i := range b.q.ix.s.Ranges {
		known.add(b.q.ix.s.Ranges[i].Number, uint32(bits6(b.q.ix.s.Ranges[i].Prefix)))
	}
	nets, numbers := map[int][]netip.Addr{}, map[int][]uint32{}
	for _, r := range b.q.fresh {
		n := bits6(r.Prefix)
		nets[n], numbers[n] = append(nets[n], r.Prefix.Masked().Addr()), append(numbers[n], r.Number)
	}
	size, out := b.lead(stored, known), "multiIf("
	for _, n := range slices.Backward(slices.Sorted(maps.Keys(nets))) {
		network, list := "tupleElement(IPv6CIDRToRange("+side+"_addr, "+itoa(n)+"), 1)", b.a.addresses(nets[n])
		out += size + " < " + itoa(n) + " AND " + in(network, list) + ", transform(" + network + ", " + list + ", " + b.a.ids(numbers[n]) + ", toUInt32(0)), "
	}
	return out + stored + ")"
}

// bits6 is the length of a prefix in the table, which has IPv4 as ::ffff:a.b.c.d.
func bits6(p netip.Prefix) int { return p.Bits() + 128 - p.Addr().BitLen() }

// visible gives for each range that a reader does not see (Range.WatchOnly) the one that shows in its place. Every other one
// shows to it as any range does, without the class watched or threat: to hide it would tell (D-32).
func (ix *index) visible() pairs {
	var p pairs
	for i := range ix.s.Ranges {
		if r := &ix.s.Ranges[i]; r.WatchOnly {
			p.add(r.Number, ix.shown(r.Number))
		}
	}
	return p
}

// shown gives the number that a reader sees for a range: its own, or that of the first range or list around it that he sees.
func (ix *index) shown(number uint32) uint32 {
	inside := ix.ranges[number]
	for range 128 {
		r := ix.ranges[number]
		if r == nil || !r.WatchOnly {
			break
		}
		number = cmp.Or(r.Parent, model.RangeUnassigned)
	}
	if inside == nil {
		return number
	}
	return ix.listed(number, inside.Prefix)
}
