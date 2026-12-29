package query

import (
	"cmp"
	"math"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// entry says that an index of a router meant an interface for a time. from and to are in ms.
type entry struct {
	key      uint64 // router and index: keyOf
	id       uint32
	router   uint32
	from, to int64
}

func keyOf(router, index uint32) uint64 { return uint64(router)<<32 | uint64(index) }

// entriesOf lists all index periods, those of one key together and the newest first.
func entriesOf(s *model.Settings) []entry {
	var out []entry
	for i := range s.Interfaces {
		x := &s.Interfaces[i]
		for _, p := range x.Indexes {
			e := entry{key: keyOf(x.Router, p.Index), id: x.ID, router: x.Router, from: p.From.UnixMilli(), to: math.MaxInt64}
			if p.To != nil {
				e.to = p.To.UnixMilli()
			}
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b entry) int { return cmp.Or(cmp.Compare(a.key, b.key), cmp.Compare(b.from, a.from)) })
	return out
}

// interfaceAt names the interface that an index meant at a moment, or nil.
func (ix *index) interfaceAt(router, index uint32, at int64) *model.Interface {
	key := keyOf(router, index)
	i, _ := slices.BinarySearchFunc(ix.entries, key, func(e entry, k uint64) int { return cmp.Compare(e.key, k) })
	for ; i < len(ix.entries) && ix.entries[i].key == key; i++ {
		if e := ix.entries[i]; at >= e.from && at < e.to {
			return ix.interfaces[e.id]
		}
	}
	return nil
}

// chosen is what the view interface is about.
type chosen struct {
	interfaces map[uint32]bool
	routers    map[uint32]bool // all that the question reads
	whole      []uint32        // routers of which every interface counts, because no role says which
}

// has says that an entry belongs to the choice. Without a choice every one does.
func (c *chosen) has(e entry) bool {
	return c == nil || c.interfaces[e.id] || slices.Contains(c.whole, e.router)
}

// choose finds the interfaces that the terms name. A router stands for its lines: contract/query.md, "Near, far, in and
// out". The terms are used up here: the other terms narrow what the interfaces saw.
func (q *question) choose() error {
	c := &chosen{interfaces: map[uint32]bool{}, routers: map[uint32]bool{}}
	q.chosen = c
	var mine, rest []term
	exact := false
	for _, t := range q.terms {
		switch t.field {
		case "router", "interface", "circuit", "role", "carrier":
			mine = append(mine, t)
			exact = exact || (t.field != "router" && !t.not)
		default:
			rest = append(rest, t)
		}
	}
	q.terms = rest
	named := map[uint32]bool{}
	for i := range q.ix.s.Interfaces {
		x := &q.ix.s.Interfaces[i]
		if q.centers && (x.Role != model.RoleWAN && x.Role != model.RoleTunnel || !slices.Contains(q.ix.centers, q.ix.siteOfRouter(x.Router))) {
			continue
		}
		if q.ix.matches(x, mine) {
			if q.centers && x.Role == model.RoleTunnel {
				q.tunnels = append(q.tunnels, x.Router)
			}
			c.interfaces[x.ID] = true
			named[x.Router] = true
		}
	}
	for _, t := range mine {
		if t.field == "router" && !t.not {
			for _, id := range t.ids {
				named[id] = true
			}
		}
	}
	if !exact && !q.centers {
		q.lines(named)
	}
	for id := range c.interfaces {
		c.routers[q.ix.interfaces[id].Router] = true
	}
	for _, id := range c.whole {
		c.routers[id] = true
	}
	if len(c.routers) == 0 {
		return apitypes.NotPossible("No interface fits this selection.", "Take away the router, the circuit or the role.")
	}
	q.join()
	return nil
}

func (ix *index) siteOfRouter(id uint32) uint32 {
	if r := ix.routers[id]; r != nil {
		return r.Site
	}
	return 0
}

func (ix *index) matches(x *model.Interface, terms []term) bool {
	c := ix.circuitOf[x.ID]
	for _, t := range terms {
		var v uint32
		switch t.field {
		case "router":
			v = x.Router
		case "interface":
			v = x.ID
		case "role":
			v = uint32(x.Role)
		case "circuit":
			if c != nil {
				v = c.ID
			}
		case "carrier":
			if c != nil {
				v = ix.carrier(c.Carrier)
			}
		}
		if slices.Contains(t.ids, v) == t.not {
			return false
		}
	}
	return true
}

// packed is the condition that a record is the outer packet of a tunnel that ends at this router. What is in it arrives by the interface of the
// tunnel, and says whose traffic it is. The protocols are IP in IP, GRE, ESP, and ESP in UDP.
func (b *builder) packed() string {
	return in("router", b.a.ids(b.q.tunnels)) + " AND (in_if = 0 OR out_if = 0) AND (protocol IN (4, 41, 47, 50) OR protocol = 17 AND 4500 IN (src_port, dst_port))"
}

// lines keeps of each router only the interfaces that it stands for: wan and firewall, else outside, else router. A
// router without any of them stands for all of its interfaces. A tunnel is there as its outer packets, in the line. But where every line is
// measured on the LANs (D-66), no record has those, and the tunnel stands for itself.
func (q *question) lines(named map[uint32]bool) {
	outer := map[uint32]bool{} // the routers with a line that shows outer packets
	for i := range q.ix.s.Interfaces {
		if x := &q.ix.s.Interfaces[i]; (x.Role == model.RoleWAN || x.Role == model.RoleFirewall) && !x.Leaving() {
			outer[x.Router] = true
		}
	}
	level := func(x *model.Interface) int {
		switch x.Role {
		case model.RoleTunnel:
			if x.Leaving() && !outer[x.Router] {
				return 3
			}
		case model.RoleWAN, model.RoleFirewall:
			return 3
		case model.RoleOutside:
			return 2
		case model.RoleRouter:
			return 1
		}
		return 0
	}
	best := map[uint32]int{}
	for id := range q.chosen.interfaces {
		x := q.ix.interfaces[id]
		best[x.Router] = max(best[x.Router], level(x))
	}
	for id := range q.chosen.interfaces {
		x := q.ix.interfaces[id]
		if l := level(x); l == 0 || l < best[x.Router] {
			delete(q.chosen.interfaces, id)
		}
	}
	for id := range named {
		if best[id] == 0 {
			q.chosen.whole = append(q.chosen.whole, id)
			q.notes = append(q.notes, "No interface of "+q.ix.routers[id].Name+" has the role wan, firewall, outside or router. So this counts all of its interfaces, and what passes through it stands in both directions.")
		}
	}
	slices.Sort(q.chosen.whole)
}

// join says whether the routers stand in a row. Those of one site stand side by side, and their lines add up. Those of
// several sites saw the same traffic, unless each row of the answer is about one router.
func (q *question) join() {
	sites := map[uint32]bool{}
	for id := range q.chosen.routers {
		sites[q.ix.siteOfRouter(id)] = true
	}
	if len(sites) < 2 || q.centers {
		return
	}
	for _, field := range []string{"router", "interface", "role", "circuit", "carrier"} {
		if q.has(field) {
			q.notes = append(q.notes, "Traffic that crosses two of these routers stands in the row of each. So the total is the sum of the rows.")
			return
		}
	}
	q.joined = true
}

// maxLayers is how many meanings one index may have in one period.
const maxLayers = 32

// interfaceID is the interface behind an index at a time, as SQL. 0: none that the settings or the selection name. step
// is the length of a row of a summary in ms, or 0 for a record.
func (b *builder) interfaceID(router, index, at string, step int64) string {
	from, to := b.p.from-hour, b.p.to+hour
	var layers [][]entry
	n := 0
	for i, e := range b.q.ix.entries {
		if i > 0 && e.key != b.q.ix.entries[i-1].key {
			n = 0
		}
		if e.to <= from || e.from >= to || !b.q.chosen.has(e) {
			continue
		}
		if n == len(layers) {
			layers = append(layers, nil)
		}
		if n < maxLayers {
			layers[n] = append(layers[n], e)
		}
		n = min(n+1, maxLayers)
	}
	key := "bitOr(bitShiftLeft(toUInt64(" + router + "), 32), toUInt64(" + index + "))"
	out := ""
	for i := len(layers) - 1; i >= 0; i-- {
		var keys []uint64
		var ids []uint32
		var froms, tos []uint64
		whole := true
		for _, e := range layers[i] {
			keys, ids = append(keys, e.key), append(ids, e.id)
			froms, tos = append(froms, uint64(max(e.from, 0))), append(tos, uint64(e.to))
			whole = whole && e.from <= from && e.to >= to
		}
		look := func(values, none string) string {
			return "transform(" + key + ", " + b.a.keys(keys) + ", " + values + ", " + none + ")"
		}
		id := look(b.a.ids(ids), "toUInt32(0)")
		if whole && i == 0 && len(layers) == 1 {
			return id
		}
		if out == "" {
			out = "toUInt32(0)"
		}
		out = "if(" + at + " + " + itoa(step) + " > " + look(b.a.keys(froms), "toUInt64(0)") + minusOne(step) + " AND " + at + " < " + look(b.a.keys(tos), "toUInt64(0)") + ", " + id + ", " + out + ")"
	}
	return cmp.Or(out, "toUInt32(0)")
}

// minusOne makes ">" of a record's time mean "at or after".
func minusOne(step int64) string {
	if step == 0 {
		return " - 1"
	}
	return ""
}

// cuts gives the moments, in ms, at which an index of the chosen interfaces began to mean another one.
func (q *question) cuts(from, to int64) []int64 {
	var out []int64
	list := q.ix.entries
	for i := 0; i+1 < len(list); i++ {
		e, older := list[i], list[i+1]
		at := e.from
		if e.key == older.key && at > from && at < to && (q.chosen.has(e) || q.chosen.has(older)) {
			out = append(out, at)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
