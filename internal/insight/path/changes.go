package path

import (
	"maps"
	"slices"
)

// Only are the routers that one way has and the other one surely does not.
type Only struct{ Out, In []uint32 }

// Differ says whether two ways used different routers, and which ones. nil: not known, because a way has no traffic, or because a
// router may have carried more than flo has: see Step.Silent. A router that one way has, and of which the other one saw next to nothing,
// is no difference that flo can be sure of, and does not make them the same.
func Differ(out, in []Step) (*bool, Only) {
	there, back := tally(out), tally(in)
	if len(there.on) == 0 || len(back.on) == 0 {
		return nil, Only{}
	}
	there.on, back.on = there.with(back), back.with(there)
	only := Only{Out: without(without(there.on, back.on), back.maybe), In: without(without(back.on, there.on), there.maybe)}
	switch {
	case len(only.Out)+len(only.In) > 0:
		return new(true), only
	case len(without(slices.Concat(there.on, there.maybe), back.on))+len(without(slices.Concat(back.on, back.maybe), there.on)) > 0, there.hardly(back), back.hardly(there):
		return nil, only
	}
	return new(false), only
}

// carriers are the routers that a way belongs to: each saw at least a twentieth of what the busiest one saw. So a few packets that
// went another way do not make it another route. maybe are those that can have seen so much while flo did not get their records: no
// more than the busiest one saw in those steps.
type carriers struct {
	on, maybe []uint32
	sum       map[uint32]uint64 // bytes of every router
	most      uint64
}

// with adds the routers of the other way that this one saw too, however little: a tunnel beside a large transfer passes them both ways.
func (c carriers) with(other carriers) []uint32 {
	return slices.Concat(c.on, slices.DeleteFunc(without(other.on, c.on), func(id uint32) bool { return c.sum[id] == 0 }))
}

// hardly says that a router of the ways saw so little here that this way need not pass it: neither a twentieth of what the busiest one
// saw, nor of what it saw of the other way.
func (c carriers) hardly(other carriers) bool {
	return slices.ContainsFunc(c.on, func(id uint32) bool { return c.sum[id] < min(c.most, other.sum[id])/Part })
}

func tally(steps []Step) (c carriers) {
	sum, hidden, most := map[uint32]uint64{}, map[uint32]uint64{}, uint64(0)
	for _, s := range steps {
		top := uint64(0)
		for id, x := range s.Seen {
			sum[id] += x.Bytes
			top, most = max(top, x.Bytes), max(most, sum[id])
		}
		for _, id := range s.Silent {
			hidden[id] += top
		}
	}
	for id, b := range hidden {
		if b > 0 && sum[id]+b >= most/Part {
			c.maybe = append(c.maybe, id)
		}
	}
	c.on, c.sum, c.most = worth(sum, Part), sum, most
	return c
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
	Silent []uint32        // routers that may have seen more than flo has. What is missing there is not known
}

func (s *Step) bytes() map[uint32]uint64 {
	sum := map[uint32]uint64{}
	for id, x := range s.Seen {
		sum[id] = x.Bytes
	}
	return sum
}

// Seen is the traffic of one router. First and Last are the times of its first and last byte in the step, in ms.
type Seen struct {
	Bytes       uint64
	First, Last int64
	Talks       []uint64 // its conversations, by any number that stands for one. Enough of them say it all
}

// Enough is how many different conversations make a route. Where two routers share the load, fewer than that take the same one by chance,
// for hours when there are few of them. One conversation that passed both routes says more: it moved.
const Enough = 12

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
	talks       map[uint64]bool
}

// proves says that chance does not explain the way from one route to the next.
func (r *route) proves(next *route) bool {
	for x := range r.talks {
		if next.talks[x] {
			return true
		}
	}
	return min(len(r.talks), len(next.talks)) >= Enough
}

// Changes finds the moments when a route changed. Steps without traffic say nothing. A router that is missing while it was silent
// may have carried the traffic all the same, so its silence alone is no change. The same holds for one of two that share the load. And chance must not explain the change: see Enough.
func Changes(steps []Step) []Change {
	steps = shared(steps)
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
		case held.other(now) && !held.proves(now):
		case held.other(now):
			out = append(out, Change{At: moment(steps, held, now), From: held.routers, To: now.routers})
			held = now
		default:
			held.join(now)
		}
	}
	for i, s := range steps {
		sum := s.bytes()
		routers := worth(sum, main)
		if len(routers) == 0 {
			continue
		}
		next := &route{routers: routers, silent: without(slices.Concat(s.Silent, worth(sum, Part)), routers), first: i, last: i, steps: 1, talks: map[uint64]bool{}}
		for _, x := range s.Seen {
			for _, talk := range x.Talks {
				next.talks[talk] = true
			}
		}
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

// stay is how long a router was on the route, or was not: its first and last step, and how many of them had traffic.
type stay struct {
	on                 bool
	first, last, steps int
}

// stays gives them one after the other. A step in which nobody can say belongs to the stay before it.
func stays(steps []Step, id uint32) (out []stay) {
	for i, s := range steps {
		sum := s.bytes()
		on := slices.Contains(worth(sum, main), id)
		known := on || !slices.Contains(worth(sum, Part), id) && !slices.Contains(s.Silent, id)
		switch n := len(out); {
		case len(sum) == 0 || n == 0 && !known:
		case n == 0 || known && out[n-1].on != on:
			out = append(out, stay{on, i, i, 1})
		default:
			out[n-1].last, out[n-1].steps = i, out[n-1].steps+1
		}
	}
	return out
}

// gone is how much longer than ever else a router that shares the load must be away to have left the route.
const gone = 3

// shared finds the routers that come and go all the time: each new conversation takes one of two. While such a router is away, it is
// one of which nobody can say that it left the route, as a silent one. When most of its stays are long, the route did change, and one or
// two short visits are no sharing.
func shared(steps []Step) []Step {
	out, done := slices.Clone(steps), map[uint32]bool{}
	for _, s := range steps {
		for id := range s.Seen {
			if done[id] {
				continue
			}
			done[id] = true
			list := stays(steps, id)
			short, longest, second := 0, 0, 0
			for i, x := range list {
				if i > 0 && i < len(list)-1 && x.steps < Settled { // the period can cut the first and the last one
					short++
				}
				if !x.on {
					longest, second = max(longest, x.steps), max(second, min(longest, x.steps))
				}
			}
			if short < Settled || 2*short < len(list)-1 {
				continue
			}
			for _, x := range list {
				for i := x.first; i <= x.last && !x.on && (x.steps < longest || longest <= gone*second); i++ {
					out[i].Silent = append(slices.Clip(out[i].Silent), id)
				}
			}
		}
	}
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
	maps.Copy(r.talks, next.talks)
}

// moment is when a new router got its first byte. When none is new, it is when the last byte passed one that is gone. The last step of
// the old route can hold the beginning of the new one. But a router that had a little traffic all along is not new there.
func moment(steps []Step, from, to *route) int64 {
	first, last := int64(0), int64(0)
	fresh, gone := without(to.routers, from.routers), without(from.routers, to.routers)
	for i := from.first; i <= to.first; i++ {
		for _, id := range fresh {
			known := i == from.last && i > 0 && steps[i-1].Seen[id].Bytes > 0
			if x := steps[i].Seen[id]; i >= from.last && !known && x.Bytes > 0 && (first == 0 || x.First < first) {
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
