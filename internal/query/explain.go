package query

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/counting"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// ExplainAddress says what an address is, which source says so, and when it was seen in the stored records. It works
// while the flow database is away: then first_seen and last_seen are missing.
func (q *Querier) ExplainAddress(ctx context.Context, v model.Viewer, a netip.Addr) (*model.AddressExplained, error) {
	if !a.IsValid() || a.Zone() != "" {
		return nil, apitypes.Invalid("This is not an address.", "Write one such as 192.0.2.77.")
	}
	a = a.Unmap()
	ix := q.current()
	reader := !v.Role.Allows(model.Operator)
	f, provider := ix.factsOf(a)
	if reader {
		f.Range, f.Class = ix.shown(f.Range), f.Class.ForReader()
	}
	out := &model.AddressExplained{Address: a.String(), Site: ix.ref("site", f.Site), Range: ix.ref("range", f.Range), Scope: f.Scope.String(), Class: f.Class.First().String(), Groups: []apitypes.Ref{}, Facts: []apitypes.Fact{}, Ranges: []string{}, Notes: []string{}}
	if r := ix.ranges[f.Range]; r != nil {
		out.Organization = ix.ref("organization", r.Organization)
		if r.Label != 0 {
			out.Label = ix.ref("label", r.Label)
		}
	}
	if provider != nil {
		out.Provider = ix.ref("provider", provider.Number)
	}
	for _, g := range ix.ordered(reader) {
		if ix.memberOf(g, f, 0) {
			out.Groups = append(out.Groups, ix.ref("group", g.ID))
		}
	}
	for i := range ix.s.Ranges {
		if r := &ix.s.Ranges[i]; r.Ended == nil && r.Prefix.Contains(a) && !(reader && r.WatchOnly) {
			out.Ranges = append(out.Ranges, r.Prefix.String())
		}
	}
	slices.SortFunc(out.Ranges, func(x, y string) int { return netip.MustParsePrefix(y).Bits() - netip.MustParsePrefix(x).Bits() })
	out.Ranges = out.Ranges[:min(len(out.Ranges), 50)]
	if err := q.sources(ctx, a, v.Role, out); err != nil {
		return nil, err
	}
	known, err := q.roster(ctx)
	if err != nil {
		return nil, err
	}
	out.Server = known.serverAt(a, q.o.Clock.Now())
	err = q.gated(ctx, v, 0, func(ctx context.Context) error { return q.sighted(ctx, a, out) })
	var p apitypes.Problem
	if errors.As(err, &p) {
		slog.WarnContext(ctx, "an address is explained without the times when it was seen", "reason", p.Title)
		out.Notes = append(out.Notes, "When it was seen is not known now: "+p.Title)
		err = nil // the database is away, busy or too slow: what the settings say is still right
	}
	return out, err
}

// sources adds what each source says of the address, its host name and the owner of its AS number.
func (q *Querier) sources(ctx context.Context, a netip.Addr, role model.AccountRole, out *model.AddressExplained) error {
	if q.o.Directory == nil {
		return nil
	}
	hosts, _ := q.names(ctx, []netip.Addr{a}, nil)
	out.Name = hosts[a]
	var err error
	if out.NameGiven, err = q.o.Directory.NameGiven(ctx, a); err != nil {
		return err
	}
	if out.Name != "" {
		found, err := q.hostsNamed(ctx, out.Name)
		if err != nil {
			return err
		}
		names, _ := q.names(ctx, found, nil)
		for _, x := range found { // a longer name begins with this one too
			if x != a && names[x] == out.Name {
				out.Also = append(out.Also, x.String())
			}
		}
	}
	rows, err := q.o.Directory.Covering(ctx, a)
	if err != nil {
		return err
	}
	if role != model.Admin {
		rows = ranges.Unmasked(rows)
	}
	if !role.Allows(model.Operator) {
		rows = ranges.Unwatched(rows)
	}
	out.Facts = append(out.Facts, ranges.Explain(rows, q.current().s, a)...)
	return nil
}

// sighted finds the first and the last record of an address, and its AS number. The records lie in the order of their five minutes. So
// flo looks from both ends for the five minutes that have one, and reads only those.
func (q *Querier) sighted(ctx context.Context, a netip.Addr, out *model.AddressExplained) error {
	p := &args{}
	at := p.address(a)
	his := "(src_addr = " + at + " OR dst_addr = " + at + ")"
	end := "SELECT toStartOfFiveMinutes(time) AS s FROM flow WHERE " + his + " ORDER BY s"
	var first, last proto.ColUInt32
	var n proto.ColUInt64
	var as proto.ColUInt32
	err := q.ask(ctx, "WITH ("+end+" LIMIT 1) AS f, ("+end+" DESC LIMIT 1) AS l SELECT toUnixTimestamp(min(time)) AS a, toUnixTimestamp(max(time)) AS z, count() AS n, argMax(if(src_addr = "+at+", src_as, dst_as), time) AS asn FROM flow WHERE "+
		his+" AND (time >= f AND time < f + 300 OR time >= l AND time < l + 300)", p,
		proto.Results{{Name: "a", Data: &first}, {Name: "z", Data: &last}, {Name: "n", Data: &n}, {Name: "asn", Data: &as}}, func(int) error {
			if n.Row(0) > 0 {
				out.FirstSeen, out.LastSeen = time.Unix(int64(first.Row(0)), 0).UTC(), time.Unix(int64(last.Row(0)), 0).UTC()
				out.AsNumber = int64(as.Row(0))
			}
			return nil
		})
	if err == nil && out.AsNumber > 0 {
		_, names := q.names(ctx, nil, []uint32{uint32(out.AsNumber)})
		out.AsName = names[uint32(out.AsNumber)]
	}
	return err
}

var countsWords = map[model.Role]string{
	model.RoleNotSet:   "Nobody has set its role. So nothing that arrives here is counted, and Data quality lists it.",
	model.RoleHosts:    "Every record that arrives here counts, with two exceptions. One is a record whose next hop faces the hosts at another router of this site. The other is a record from a site behind a firewall.",
	model.RoleCloud:    "Every record that arrives here counts, with two exceptions. One is a record whose next hop faces the hosts at another router of this site. The other is a record from a site behind a firewall.",
	model.RoleFirewall: "A record that arrives here counts when its source is outside the enterprise, or at a site behind this firewall. One whose next hop faces the hosts at another router of this site does not.",
	model.RoleWAN:      "Nothing that arrives here is counted. The router where it entered the network counts it.",
	model.RoleRouter:   "Nothing that arrives here is counted. The router where it entered the network counts it.",
	model.RoleTunnel:   "Nothing that arrives here is counted. The router where it entered the network counts it.",
	model.RoleOutside:  "What arrives here is seen outside the firewall. It adds to the outside totals only.",
	model.RoleUnused:   "This interface should carry nothing. What arrives here is kept, not counted, and reported.",
}

// aboutFirewall names the sites behind the firewall that an interface leads to. On hosts at such a site it says what does not count there.
func (ix *index) aboutFirewall(x *model.Interface) string {
	at := ix.siteOfRouter(x.Router)
	if len(x.Only) > 0 && counting.Meets(x.Role) {
		var codes []string
		for _, id := range x.Only {
			if s := ix.sites[id]; s != nil {
				codes = append(codes, s.Code)
			}
		}
		return " Only what comes from " + format.Some(codes, few) + " enters here. The rest is kept."
	}
	if site, gateways := ix.gatewaysOf(at); len(gateways) > 0 && counting.Meets(x.Role) {
		return " " + counting.OnlyFrom(site.Code, gateways...)
	}
	if x.Role != model.RoleFirewall {
		return ""
	}
	var codes []string
	for i := range ix.s.Sites {
		if s := &ix.s.Sites[i]; slices.Contains(s.Gateways, at) && !s.Deleted {
			codes = append(codes, s.Code)
		}
	}
	if len(codes) == 0 {
		return " No site says that it lies there."
	}
	slices.Sort(codes)
	return " Behind it: " + format.Some(codes, few) + "."
}

// ExplainInterface says how flo treats what arrives on an interface, and which part of it was counted in that hour.
func (q *Querier) ExplainInterface(ctx context.Context, v model.Viewer, id int64, at time.Time) (*model.InterfaceExplained, error) {
	ix := q.current()
	x := ix.interfaces[uint32(max(0, min(id, 1<<32-1)))]
	if x == nil {
		return nil, apitypes.Problem{Code: "not_found", Status: http.StatusNotFound, Title: "There is no such interface.", Next: "Look in the list of interfaces."}
	}
	if at.IsZero() {
		at = q.o.Clock.Now()
	}
	out := &model.InterfaceExplained{Interface: ix.ref("interface", x.ID), Router: ix.ref("router", x.Router), At: at.UTC(), Role: x.Role.String(), Source: x.Source, Counts: countsWords[x.Role]}
	if out.Counts += ix.aboutFirewall(x); x.Leaving() {
		out.Counts += " It is measured where the traffic leaves the router. The records of that count so, and those of its arrival do not."
	}
	i := slices.IndexFunc(x.Indexes, func(p model.IndexPeriod) bool { return !at.Before(p.From) && (p.To == nil || at.Before(*p.To)) })
	if i < 0 {
		out.Counts += " The settings know no index of it at this time."
		return out, nil
	}
	out.Index = int64(x.Indexes[i].Index)
	from := at.Truncate(time.Hour).Unix()
	return out, q.gated(ctx, v, 0, func(ctx context.Context) error {
		a := &args{}
		var share proto.ColFloat64
		var n proto.ColUInt64
		return q.ask(ctx, "SELECT if(count() = 0, 0., countIf(mark = 1) / count()) AS share, count() AS n FROM flow WHERE time >= "+a.seconds(from)+" AND time < "+a.seconds(from+3600)+" AND router = "+a.number(int64(x.Router))+" AND in_if = "+a.number(out.Index), a,
			proto.Results{{Name: "share", Data: &share}, {Name: "n", Data: &n}}, func(int) error {
				if n.Row(0) == 0 {
					out.Counts += " Nothing arrived here in this hour, so the share that was counted is not known."
				} else {
					out.CountedShare = new(share.Row(0))
				}
				return nil
			})
	})
}
