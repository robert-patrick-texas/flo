package api

import (
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// Here stands the check of the bytes that flo has against the counters of the router.

const (
	bytesBack    = day     // so far back flo looks for a whole hour that both have
	leastCounted = 1e6     // bytes in that hour. With fewer, a part of them says nothing
	hourCovered  = 0.95    // so much of the hour the readings must cover. The clocks of the router and of flo differ a little
	hourMost     = 1 / .95 // and no more: readings that overlap by more are of two counters
)

// hourCounted is what an interface counted in one hour, and what flo has of it, with the framing of each packet added: the page of the interface does so too.
// bare is the same without it, for a counter that leaves it out.
type hourCounted struct {
	name               string
	flo, bare, counter float64
}

// lines are what flo can hold against the counters of a router.
type lines struct {
	hours   []hourCounted // one for each interface with a whole hour
	circuit bool          // an interface that flo can compare has a circuit. flo reads the counters of no other
	read    bool          // and there is a reading of it
	tunnel  bool          // the only lines with a circuit carry the packets of a tunnel too
}

// carriesTunnels names the routers where a tunnel ends. Its packets fill the WAN line too, and no flow record has them.
func carriesTunnels(now *model.Settings) map[uint32]bool {
	out := map[uint32]bool{}
	for _, x := range now.Interfaces {
		if x.Role == model.RoleTunnel {
			out[x.Router] = true
		}
	}
	return out
}

// againstCounters compares the newest whole hour of each interface with the role hosts, cloud or wan that is measured as traffic arrives. only is a
// router, or 0 for all.
func (s *Server) againstCounters(ctx context.Context, v model.Viewer, only uint32) (map[uint32]*lines, error) {
	now, to := s.Settings.Current(), model.Settled(s.Now()).Truncate(time.Hour)
	circuit, tunnels := map[uint32]bool{}, carriesTunnels(now)
	for _, c := range now.Circuits {
		circuit[c.Interface] = true
	}
	out, compare := map[uint32]*lines{}, []*model.Interface{}
	for i := range now.Interfaces {
		x := &now.Interfaces[i]
		if only != 0 && x.Router != only || !circuit[x.ID] || x.Leaving() || x.Role != model.RoleHosts && x.Role != model.RoleCloud && x.Role != model.RoleWAN {
			continue
		}
		if out[x.Router] == nil {
			out[x.Router] = &lines{}
		}
		if x.Role == model.RoleWAN && tunnels[x.Router] {
			out[x.Router].tunnel = true
			continue
		}
		out[x.Router].circuit = true
		compare = append(compare, x)
	}
	if len(compare) == 0 {
		return out, nil
	}
	var ids []uint32
	for _, x := range compare {
		ids = append(ids, x.ID)
	}
	counters, flows, err := s.hours(ctx, v, ids, to.Add(-bytesBack), to)
	if err != nil {
		return nil, err
	}
	for _, x := range compare {
		l := out[x.Router]
		for at := to.Add(-time.Hour); !at.Before(to.Add(-bytesBack)); at = at.Add(-time.Hour) {
			if !steady(x, at) {
				continue
			}
			c, there := counters[hourOf{x.ID, at.Unix()}]
			n, heard := flows[hourOf{x.ID, at.Unix()}]
			if l.read = l.read || there; !heard || c.covered < hourCovered || c.covered > hourMost {
				continue
			}
			l.hours = append(l.hours, hourCounted{x.Name, n.framed, n.bare, c.bytes / c.covered})
			break
		}
	}
	return out, nil
}

// steady says that an interface had one index for the whole of an hour. Else the summary of that hour has the bytes of two interfaces under one index.
func steady(x *model.Interface, from time.Time) bool {
	return slices.ContainsFunc(x.Indexes, func(p model.IndexPeriod) bool {
		return !p.From.After(from) && (p.To == nil || !p.To.Before(from.Add(time.Hour)))
	})
}

type hourOf struct {
	id uint32 // of the interface
	at int64
}

// hourRead is what the readings of an hour say. covered is the part of the hour that they are of.
type hourRead struct{ bytes, covered float64 }

// hourHeard is what the flows of an hour hold, with the framing of each packet and without it.
type hourHeard struct{ framed, bare float64 }

// hours reads what arrived on some interfaces in each whole hour. A reading that covers a part of two hours gives each one its part. One is missing
// where the counter began again or is not known (internal/snmp), so that hour is not whole. flows has the hours in which the router always reported.
func (s *Server) hours(ctx context.Context, v model.Viewer, interfaces []uint32, from, to time.Time) (counters map[hourOf]hourRead, flows map[hourOf]hourHeard, err error) {
	const hour = 3600
	counters, flows = map[hourOf]hourRead{}, map[hourOf]hourHeard{}
	return counters, flows, query.Together(ctx, func(ctx context.Context) error {
		return s.Questions.CapacityCounters(ctx, v, interfaces, from, to, 0, func(c query.CapacityStep) {
			for h, end := c.From/hour*hour, c.From+int64(c.Seconds); c.Direction == model.In && h < end; h += hour {
				x, part := counters[hourOf{c.Interface, h}], float64(min(end, h+hour)-max(c.From, h))
				counters[hourOf{c.Interface, h}] = hourRead{x.bytes + c.Bytes*part/c.Seconds, x.covered + part/hour}
			}
		})
	}, func(ctx context.Context) error {
		_, _, err := s.Questions.CapacityFlows(ctx, v, interfaces, from, to, time.Hour, func(c query.CapacityStep) {
			if c.Direction == model.In && c.Seconds == hour {
				flows[hourOf{c.Interface, c.From}] = hourHeard{c.Bytes + c.Packets*model.Framing, c.Bytes}
			}
		})
		return err
	})
}

// judge is the check of the bytes. low and high are parts of the counter.
func (l *lines) judge(low, high int64) apitypes.RouterCheck {
	unknown := func(text, next string) apitypes.RouterCheck {
		return apitypes.RouterCheck{Id: "bytes", State: "unknown", Text: text, Next: next}
	}
	switch {
	case l == nil || !l.circuit && !l.tunnel:
		return unknown("No circuit to compare", "flo reads the counters of an interface with a circuit. Add one with the role Users and servers (hosts), cloud or WAN that is measured as traffic arrives.")
	case !l.circuit:
		return unknown("A tunnel fills the line too", "No flow record has the encrypted packets of a tunnel, so the counter of its line is always higher.")
	case !l.read:
		return unknown("No counters yet", "Give the router an SNMP credential. Or let vakr supply its counters.")
	case len(l.hours) == 0:
		return unknown("No whole hour yet", "flo needs an hour in which the counter and the flows are whole. Look again later.")
	}
	var all hourCounted
	var worst *hourCounted
	good := fmt.Sprintf("Good: %d to %d%%", low, high)
	off := func(c *hourCounted) float64 { // as the page writes it, in whole percent
		p := math.Round(100 * c.share())
		return max(float64(low)-p, p-float64(high))
	}
	for _, c := range l.hours {
		if c.counter < leastCounted {
			continue
		}
		// Some routers count without framing, as Junos does by default. Then flo has too much with it, and the right part without it.
		if bare := (hourCounted{flo: c.bare, counter: c.counter}); c.share() > 1 && off(&c) > 0 && off(&bare) <= 0 {
			c.flo = c.bare
		}
		all.flo, all.counter = all.flo+c.flo, all.counter+c.counter
		if off(&c) > 0 && (worst == nil || off(&c) > off(worst)) {
			worst = &c
		}
	}
	switch {
	case all.counter == 0:
		return unknown("Under 1 MB in the hour", "That is too little to compare. Look again when there is more traffic.")
	case worst == nil:
		return apitypes.RouterCheck{Id: "bytes", State: "good", Text: format.Percent(all.share()) + " of what its interfaces counted. " + good}
	}
	text, look, input := format.Percent(worst.share())+" of what "+worst.name+" counted. "+good, typed["look"], typed["input"]
	if worst.share() > 1 {
		return check("bytes", "", nil, []finding{{text, "flo has more than the interface counted. Look for a second monitor on it, with other timeouts.", look}})
	}
	return check("bytes", "", nil, []finding{{text, "Look for a monitor that is missing for IPv4 or IPv6, and for a flow table that is full. The last lines put both monitors on the interface.",
		apitypes.RouterLines{IosXe: look.IosXe + "\n" + input.IosXe, Junos: look.Junos + "\n" + input.Junos}}})
}

func (c *hourCounted) share() float64 { return c.flo / c.counter }
