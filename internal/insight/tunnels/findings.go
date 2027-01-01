package tunnels

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	// most is the share of a direction that one tunnel carries when flo says that this direction goes by it. Two tunnels that share the load have less.
	most = 2.0 / 3
	// worth is the share of the outside of a connection from which on a change of its way is a finding. Tunnels at rest send next to nothing, and sometimes
	// the one and sometimes the other sends more of it.
	worth = 0.01
)

// moment is a step in which some tunnel of a connection carried something, with what each one carried.
type moment struct {
	at time.Time
	of map[uint32][3]float64
}

// moments gives them in their order.
func (r *report) moments(c *model.Connection) (out []moment) {
	at := map[time.Time]map[uint32][3]float64{}
	for _, t := range c.Tunnels {
		for _, s := range r.steps[t.ID] {
			if at[s.at] == nil {
				at[s.at] = map[uint32][3]float64{}
			}
			at[s.at][t.ID] = s.bytes
		}
	}
	for _, when := range slices.SortedFunc(maps.Keys(at), time.Time.Compare) {
		out = append(out, moment{when, at[when]})
	}
	return out
}

// sumOf adds up what each tunnel carried in some steps.
func sumOf(list []moment) map[uint32][3]float64 {
	out := map[uint32][3]float64{}
	for _, m := range list {
		for id, b := range m.of {
			sum := out[id]
			for d := range sum {
				sum[d] += b[d]
			}
			out[id] = sum
		}
	}
	return out
}

// lately finds from when on something holds without a break up to now. It must hold for the last hour as a whole, so one odd step says nothing, and for the
// last step, or it is over. The steps from first on are those times.
func lately(list []moment, end time.Time, holds func(map[uint32][3]float64) bool) (first int, ok bool) {
	hour := slices.IndexFunc(list, func(m moment) bool { return !m.at.Before(end.Add(-newest)) })
	if hour < 0 || !holds(sumOf(list[hour:])) {
		return 0, false
	}
	first = len(list)
	for first > 0 && holds(list[first-1].of) {
		first--
	}
	return first, first < len(list)
}

// findings says what flo sees in the tunnels of a connection. Its outside is known.
func (r *report) findings(c *model.Connection) (out []apitypes.TunnelFinding) {
	list := r.moments(c)
	all := 0.0
	for _, b := range sumOf(list) {
		all += b[model.In] + b[model.Out]
	}
	backup := r.backupCarries(c, list, all)
	out = append(out, backup...)
	out = append(out, r.silentOnes(c)...)
	if len(backup) == 0 {
		out = append(out, r.twoWays(c, list, all)...)
	}
	return append(out, r.elsewhereOf(c)...)
}

// sinceOf gives the start of a run of steps. nil: it is as old as the period.
func sinceOf(list []moment, first int) *time.Time {
	if first == 0 {
		return nil
	}
	return &list[first].at
}

func (r *report) backupCarries(c *model.Connection, list []moment, all float64) []apitypes.TunnelFinding {
	use := map[uint32]string{}
	for _, t := range c.Tunnels {
		use[t.ID] = t.Use
	}
	by := func(of map[uint32][3]float64, word string) (sum float64) {
		for id, b := range of {
			if use[id] == word {
				sum += b[model.In] + b[model.Out]
			}
		}
		return sum
	}
	if !slices.ContainsFunc(c.Tunnels, func(t model.Tunnel) bool { return t.Use == model.TunnelMain }) {
		return nil
	}
	first, ok := lately(list, r.period.to, func(of map[uint32][3]float64) bool { return by(of, model.TunnelBackup) > by(of, model.TunnelMain) })
	if !ok {
		return nil
	}
	of := sumOf(list[first:])
	bytes := by(of, model.TunnelBackup)
	if bytes < worth*all {
		return nil
	}
	largest := slices.MaxFunc(c.Tunnels, func(a, b model.Tunnel) int {
		size := func(t model.Tunnel) float64 {
			if t.Use != model.TunnelBackup {
				return -1
			}
			return of[t.ID][model.In] + of[t.ID][model.Out]
		}
		return cmp.Compare(size(a), size(b))
	})
	since := sinceOf(list, first)
	return []apitypes.TunnelFinding{{Kind: "backup-carries", Tunnel: int64(largest.ID), Since: since, Bytes: &bytes, Text: "The backup carries the traffic" + r.sinceText(since) + ".", Next: "Look at the main tunnel."}}
}

// leader is the tunnel that carries most of one direction. 0: none does.
func leader(of map[uint32][3]float64, d model.Direction) uint32 {
	sum, best := 0.0, uint32(0)
	for id, b := range of {
		if sum += b[d]; best == 0 || b[d] > of[best][d] {
			best = id
		}
	}
	if sum == 0 || of[best][d] < most*sum {
		return 0
	}
	return best
}

func (r *report) twoWays(c *model.Connection, list []moment, all float64) []apitypes.TunnelFinding {
	hour := slices.IndexFunc(list, func(m moment) bool { return !m.at.Before(r.period.to.Add(-newest)) })
	if hour < 0 {
		return nil
	}
	of := sumOf(list[hour:])
	in, out := leader(of, model.In), leader(of, model.Out)
	if in == 0 || out == 0 || in == out {
		return nil
	}
	first, ok := lately(list, r.period.to, func(of map[uint32][3]float64) bool { return leader(of, model.In) == in && leader(of, model.Out) == out })
	if !ok {
		return nil
	}
	of = sumOf(list[first:])
	bytes := of[in][model.In] + of[out][model.Out]
	if bytes < worth*all {
		return nil
	}
	since := sinceOf(list, first)
	return []apitypes.TunnelFinding{{Kind: "two-ways", Since: since, Bytes: &bytes, Text: "In by " + r.nameOf(c, in) + ", out by " + r.nameOf(c, out) + r.sinceText(since) + ".",
		Next: "This can be meant so. But a firewall that watches connections can drop such traffic."}}
}

// silentOnes are the tunnels without a packet for a day, while the routers outside sent all the time. A new one, and one that never worked, are among them.
func (r *report) silentOnes(c *model.Connection) (out []apitypes.TunnelFinding) {
	for _, t := range c.Tunnels {
		at := []uint32{t.EndsAt}
		if t.EndsAt == 0 {
			at = nil
		}
		last, ever := r.last[t.ID]
		if routers := r.withRole(model.RoleOutside, at); len(routers) == 0 || len(silent(routers, r.dayOf)) > 0 || ever && last.After(r.period.to.Add(-day)) {
			continue
		}
		x := apitypes.TunnelFinding{Kind: "silent", Tunnel: int64(t.ID), Text: r.nameOf(c, t.ID) + ": flo never saw a packet of this tunnel. Would it work?", Next: "Look at both of its ends, and at the addresses here."}
		if ever {
			x.Since = &last
			x.Text = r.nameOf(c, t.ID) + ": silent since " + r.day(last) + ". Would it work?"
			x.Next = "Look at both of its ends. A tunnel at rest still sends a sign of life."
		}
		out = append(out, x)
	}
	return out
}

func (r *report) elsewhereOf(c *model.Connection) (out []apitypes.TunnelFinding) {
	from, to := r.newestHour()
	for _, x := range r.elsewhere[c.Site] {
		code := r.codeOf(x.site)
		out = append(out, apitypes.TunnelFinding{Kind: "other-gateway", Site: r.Questions.Ref("site", x.site), Bytes: &x.bytes,
			Text: "Also comes in at " + code + ": " + format.Amount(x.bytes*8/to.Sub(from).Seconds(), apitypes.MeasureBitsPerSecond) + " that flo does not count there.",
			Next: "Add " + code + " to the gateways of the site " + r.codeOf(c.Site) + "."})
	}
	return out
}

// nameOf is how people call a tunnel: the place where it ends, or its address here where nobody has said that, or where two end at one place.
func (r *report) nameOf(c *model.Connection, id uint32) string {
	i := slices.IndexFunc(c.Tunnels, func(t model.Tunnel) bool { return t.ID == id })
	t := c.Tunnels[i]
	if code := r.codeOf(t.EndsAt); code != "" && !slices.ContainsFunc(c.Tunnels, func(o model.Tunnel) bool { return o.ID != id && o.EndsAt == t.EndsAt }) {
		return code
	}
	return t.Outside[0].String()
}
