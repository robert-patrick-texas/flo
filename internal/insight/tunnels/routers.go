package tunnels

import (
	"context"
	"net/netip"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// day is how long a tunnel can be without a packet before flo names it: one at rest still says that it is there.
const day = 24 * time.Hour

// withRole gives the routers at some sites that have an interface with a role. nil: at every site.
func (r *report) withRole(role model.Role, sites []uint32) (out []uint32) {
	at := map[uint32]uint32{}
	for _, x := range r.now.Routers {
		if !x.Retired {
			at[x.ID] = x.Site
		}
	}
	for i := range r.now.Interfaces {
		x := &r.now.Interfaces[i]
		site, on := at[x.Router]
		if on && x.Role == role && (sites == nil || slices.Contains(sites, site)) && !slices.Contains(out, x.Router) {
			out = append(out, x.Router)
		}
	}
	return out
}

// endsOf are the sites where the tunnels of a connection end. nil: nobody has said it of each one, so it can be anywhere.
func endsOf(c *model.Connection) (out []uint32) {
	for _, t := range c.Tunnels {
		if t.EndsAt == 0 {
			return nil
		}
		out = append(out, t.EndsAt)
	}
	return out
}

// outsideOf are the routers outside the firewall that see the tunnels of a connection.
func (r *report) outsideOf(c *model.Connection) []uint32 {
	return r.withRole(model.RoleOutside, endsOf(c))
}

// blind gives the sites where a tunnel ends and no router outside the firewall sends. What such a tunnel carries is not known.
func (r *report) blind(c *model.Connection) (out []uint32) {
	for _, t := range c.Tunnels {
		if t.EndsAt != 0 && !slices.Contains(out, t.EndsAt) && len(r.withRole(model.RoleOutside, []uint32{t.EndsAt})) == 0 {
			out = append(out, t.EndsAt)
		}
	}
	return out
}

// insideRouters are those that count what comes out of the tunnels: inside the firewall, at the gateways of its site, or where a partner comes in.
func (r *report) insideRouters(c *model.Connection) []uint32 {
	sites := endsOf(c)
	if s := r.site(c.Site); s != nil {
		sites = s.Gateways
	}
	return r.withRole(model.RoleFirewall, sites)
}

func (r *report) site(id uint32) *model.Site {
	for i := range r.now.Sites {
		if r.now.Sites[i].ID == id {
			return &r.now.Sites[i]
		}
	}
	return nil
}

func (r *report) codeOf(id uint32) string {
	if s := r.site(id); s != nil {
		return s.Code
	}
	return ""
}

// readRouters says how much of the period, and of the day before its end, each of these routers measured.
func (r *report) readRouters(ctx context.Context) error {
	var all []uint32
	for i := range r.list {
		for _, id := range append(r.outsideOf(&r.list[i]), r.insideRouters(&r.list[i])...) {
			if !slices.Contains(all, id) {
				all = append(all, id)
			}
		}
	}
	yesterday := r.period.to.Add(-day)
	runs, _, err := r.Questions.Whole(ctx, r.v, all, earlier(r.period.from, yesterday), r.period.to)
	r.runs, r.seen, r.dayOf = runs, map[uint32]float64{}, map[uint32]float64{}
	for _, id := range all {
		r.seen[id], r.dayOf[id] = shareOf(runs[id], r.period.from, r.period.to), shareOf(runs[id], yesterday, r.period.to)
	}
	return err
}

// shareOf says how much of a time lies in the runs of a router.
func shareOf(runs []query.Run, from, to time.Time) float64 {
	sum := time.Duration(0)
	for _, x := range runs {
		a, z := x.From, earlier(x.To, to)
		if a.Before(from) {
			a = from
		}
		sum += max(0, z.Sub(a))
	}
	return sum.Seconds() / to.Sub(from).Seconds()
}

// silent gives the routers of a list that did not measure enough of the time.
func silent(routers []uint32, share map[uint32]float64) (out []uint32) {
	for _, id := range routers {
		if share[id] < enough {
			out = append(out, id)
		}
	}
	return out
}

// newest is how much of the period flo looks at in the flow records. They are many, and older ones can be gone.
const newest = time.Hour

func (r *report) newestHour() (from, to time.Time) {
	from = r.period.to.Add(-newest)
	if from.Before(r.period.from) {
		from = r.period.from
	}
	return from, r.period.to
}

// arrival is a site at which a pool comes in too, and where it does not count.
type arrival struct {
	site  uint32
	bytes float64
}

// readElsewhere looks in the newest records for a pool that comes in at the firewall of a site that its own site does not name. flo keeps those records and does
// not count them, so without this nobody would know.
func (r *report) readElsewhere(ctx context.Context) error {
	var sites []uint32
	for _, c := range r.list {
		if s := r.site(c.Site); s != nil && len(s.Gateways) > 0 && !slices.Contains(sites, c.Site) {
			sites = append(sites, c.Site)
		}
	}
	r.elsewhere = map[uint32][]arrival{}
	if len(sites) == 0 {
		return nil
	}
	type row struct {
		Pool, Router uint32
		Bytes        float64
	}
	a := new(query.Args)
	from, to := r.newestHour()
	rows, err := query.Rows[row](ctx, r.Questions, r.v, "SELECT src_site AS pool, router, toFloat64(sum(bytes)) AS bytes FROM flow WHERE time >= "+a.Moment(from)+" AND time < "+a.Moment(to)+" AND mark = "+a.Number(int64(model.Kept))+
		" AND src_site IN "+a.Numbers(sites)+" AND in_role = "+a.Number(int64(model.RoleFirewall))+" GROUP BY pool, router", a)
	if query.Unavailable(ctx, err) != "" {
		return nil // too many records: this finding is missing, and the rest of the page stands
	}
	at := map[uint32]uint32{}
	for _, x := range r.now.Routers {
		at[x.ID] = x.Site
	}
	for _, x := range rows {
		gateway := at[x.Router]
		if s := r.site(x.Pool); gateway == 0 || slices.Contains(s.Gateways, gateway) || gateway == x.Pool {
			continue
		}
		list := r.elsewhere[x.Pool]
		i := slices.IndexFunc(list, func(o arrival) bool { return o.site == gateway })
		if i < 0 {
			i, list = len(list), append(list, arrival{site: gateway})
		}
		list[i].bytes += x.Bytes
		r.elsewhere[x.Pool] = list
	}
	return err
}

// hidden is for a tunnel that the gateway opens from any port, as a connector does: people on a VPN come to a port that flo knows. It says whether the part that is missing outside can be in the other traffic of the gateways: those take anybody, and what went over a port that flo
// does not know for a tunnel is none. missing is in bytes of the whole period. The tables have no such traffic, so flo looks in the newest records.
func (r *report) hidden(ctx context.Context, c *model.Connection, missing float64) (bool, error) {
	var gateways []netip.Addr
	for _, t := range c.Tunnels {
		if len(t.Other) == 0 && t.Provider == 0 {
			gateways = append(gateways, t.Outside...)
		}
	}
	if len(gateways) == 0 {
		return false, nil
	}
	from, to := r.newestHour()
	type row struct {
		S, D     string
		Protocol uint8
		SP, DP   uint16
		Bytes    float64
	}
	a := new(query.Args)
	rows, err := query.Rows[row](ctx, r.Questions, r.v, "SELECT toString(src_addr) AS s, toString(dst_addr) AS d, protocol, src_port AS sp, dst_port AS dp, toFloat64(sum(bytes)) AS bytes FROM flow WHERE time >= "+a.Moment(from)+" AND time < "+a.Moment(to)+
		" AND "+outsideAt(a, gateways)+" GROUP BY s, d, protocol, sp, dp ORDER BY bytes DESC LIMIT "+a.Number(mostOthers), a)
	if query.Unavailable(ctx, err) != "" {
		return false, nil
	}
	other := 0.0
	for _, x := range rows {
		src, err1 := netip.ParseAddr(x.S)
		dst, err2 := netip.ParseAddr(x.D)
		if tunnel, _, _ := r.table.Find(src, dst, x.Protocol, x.SP, x.DP); err1 == nil && err2 == nil && tunnel == 0 {
			other += x.Bytes
		}
	}
	return other/to.Sub(from).Seconds() >= missing/r.period.seconds()/2, err
}

// outsideAt is the condition for the records outside the firewall with one of these addresses.
func outsideAt(a *query.Args, gateways []netip.Addr) string {
	texts := make([]string, len(gateways))
	for i, g := range gateways {
		texts[i] = g.String()
	}
	list := "arrayMap(x -> toIPv6(x), " + a.Texts(texts) + ")"
	return "mark = " + a.Number(int64(model.Outside)) + " AND (has(" + list + ", src_addr) OR has(" + list + ", dst_addr))"
}

// mostOthers is how many lines of other traffic flo adds up, the largest first.
const mostOthers = 10_000
