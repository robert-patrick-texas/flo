package path

import (
	"slices"
)

// Differ says whether two ways used different routers. blind are routers that do not report all that arrives: when one of those is
// in one way only, that proves nothing. nil: not known, because a way has no traffic, or only blind routers differ.
func Differ(a, b Way, blind []uint32) *bool {
	if len(a.Routers) == 0 || len(b.Routers) == 0 {
		return nil
	}
	doubt := false
	for _, pair := range [][2][]uint32{{a.Routers, b.Routers}, {b.Routers, a.Routers}} {
		for _, id := range without(pair[0], pair[1]) {
			if !slices.Contains(blind, id) {
				return new(true)
			}
			doubt = true
		}
	}
	if doubt {
		return nil
	}
	return new(false)
}

func without(list, gone []uint32) (out []uint32) {
	for _, id := range list {
		if !slices.Contains(gone, id) {
			out = append(out, id)
		}
	}
	return out
}

// Step is what the routers saw of one direction in one step of time.
type Step struct {
	Seen   map[uint32]Seen // by router
	Silent []uint32        // routers that reported nothing for a part of it: what is missing there is not known
}

// Seen is the traffic of one router. First and Last are the times of its first and last byte in the step, in ms.
type Seen struct {
	Bytes       uint64
	First, Last int64
}

// Change is a moment, in ms, when the traffic began to take another route.
type Change struct {
	At       int64
	From, To []uint32
}

// Settled is how many steps with traffic in a row a route must last to count as one. Two conversations that take two ways by
// turns are no change of a route.
const Settled = 3

// main is the share of the busiest router with which a router is on the route in one step: one of so many. Below Part it is not on it.
// Between the two nobody can say: one long conversation more or less by a second router is no change of a route.
const main = 4

// route is what stayed the same for some steps.
type route struct {
	routers     []uint32
	silent      []uint32 // not known in every step, and on the route in none: silent, or with little traffic
	first, last int      // steps
	steps       int      // those with traffic
}

// Changes finds the moments when a route changed. Steps without traffic say nothing. A router that is missing while it was silent
// may have carried the traffic all the same, so its silence alone is no change.
func Changes(steps []Step) []Change {
	var out []Change
	var held *route // the last route that lasted
	var now *route
	settle := func() {
		if now == nil || now.steps < Settled {
			return
		}
		switch {
		case held == nil:
			held = now
		case held.other(now):
			out = append(out, Change{At: moment(steps, held, now), From: held.routers, To: now.routers})
			held = now
		default:
			held.join(now)
		}
	}
	for i, s := range steps {
		sum := map[uint32]uint64{}
		for id, x := range s.Seen {
			sum[id] = x.Bytes
		}
		routers := worth(sum, main)
		if len(routers) == 0 {
			continue
		}
		next := &route{routers: routers, silent: without(slices.Concat(s.Silent, worth(sum, Part)), routers), first: i, last: i, steps: 1}
		if now != nil && !now.other(next) {
			now.join(next)
			continue
		}
		settle()
		now = next
	}
	settle()
	return out
}

// other says that two routes differ in more than routers that were silent.
func (r *route) other(next *route) bool {
	return len(without(without(next.routers, r.routers), r.silent)) > 0 || len(without(without(r.routers, next.routers), next.silent)) > 0
}

// join goes on with the same route. Both know of routers for which the other one has only a silence.
func (r *route) join(next *route) {
	r.routers = append(slices.Clone(r.routers), without(next.routers, r.routers)...)
	slices.Sort(r.routers)
	r.silent = slices.DeleteFunc(slices.Clone(r.silent), func(id uint32) bool {
		return slices.Contains(r.routers, id) || !slices.Contains(next.silent, id)
	})
	r.last, r.steps = next.last, r.steps+next.steps
}

// moment is when a new router got its first byte. When none is new, it is when the last byte passed one that is gone.
func moment(steps []Step, from, to *route) int64 {
	first, last := int64(0), int64(0)
	fresh, gone := without(to.routers, from.routers), without(from.routers, to.routers)
	for i := from.first; i <= to.first; i++ {
		for _, id := range fresh {
			if x := steps[i].Seen[id]; i >= from.last && x.Bytes > 0 && (first == 0 || x.First < first) {
				first = x.First
			}
		}
		for _, id := range gone { // it can have been silent since
			last = max(last, steps[i].Seen[id].Last)
		}
	}
	if len(fresh) > 0 {
		return first
	}
	return last
}
