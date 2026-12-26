package query

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// ExplainAddress says what an address is, which source says so, and when it was seen in the stored records. It works
// while the flow database is away: then first_seen and last_seen are missing.
func (q *Querier) ExplainAddress(ctx context.Context, v model.Viewer, a netip.Addr) (*model.AddressExplained, error) {
	if !a.IsValid() || a.Zone() != "" {
		return nil, invalid("This is not an address.", "Write one such as 192.0.2.77.")
	}
	a = a.Unmap()
	ix := q.current()
	reader := !v.Role.Allows(model.Operator)
	f := ix.factsOf(a)
	n, class := f.Range, f.Class
	if reader {
		n, class = ix.shown(n), class.ForReader()
	}
	out := &model.AddressExplained{Address: a.String(), Site: ix.ref("site", f.Site), Range: ix.ref("range", n), Scope: f.Scope.String(), Class: class.First().String(), Groups: []apitypes.Ref{}, Facts: []apitypes.Fact{}, Ranges: []string{}}
	if r := ix.lookup(a); r != nil {
		out.Organization = ix.ref("organization", r.Organization)
		if r.Label != 0 {
			out.Label = ix.ref("label", r.Label)
		}
	}
	provider := ix.providerOf(a)
	if provider != nil {
		out.Provider = ix.ref("provider", provider.Number)
	}
	for _, g := range ix.ordered(reader) {
		if ix.memberOf(g, f, provider, 0) {
			out.Groups = append(out.Groups, ix.ref("group", g.ID))
		}
	}
	for i := range ix.s.Ranges {
		if r := &ix.s.Ranges[i]; r.Ended == nil && r.Prefix.Contains(a) && (!reader || !r.Class.Restricted()) {
			out.Ranges = append(out.Ranges, r.Prefix.String())
		}
	}
	slices.SortFunc(out.Ranges, func(x, y string) int { return netip.MustParsePrefix(y).Bits() - netip.MustParsePrefix(x).Bits() })
	out.Ranges = out.Ranges[:min(len(out.Ranges), 50)]
	if err := q.sources(ctx, a, reader, out); err != nil {
		return nil, err
	}
	err := q.Gate(ctx, v, func(ctx context.Context) error { return q.sighted(ctx, a, out) })
	var p apitypes.Problem
	if errors.As(err, &p) {
		err = nil // the database is away, busy or too slow: what the settings say is still right
	}
	return out, err
}

// sources adds what each source says of the address, its host name and the owner of its AS number.
func (q *Querier) sources(ctx context.Context, a netip.Addr, reader bool, out *model.AddressExplained) error {
	if q.o.Directory == nil {
		return nil
	}
	hosts, _ := q.names(ctx, []netip.Addr{a}, nil)
	out.Name = hosts[a]
	rows, err := q.o.Directory.Covering(ctx, a)
	if err != nil || q.o.Explain == nil {
		return err
	}
	if reader {
		for i := range rows {
			if rows[i].Class != nil && rows[i].Class.Restricted() {
				rows[i].Class = nil // not said, for a person who may not know
			}
		}
		rows = slices.DeleteFunc(rows, func(r model.SourceRange) bool {
			return r.Class == nil && r.Site == nil && r.Scope == nil && r.Organization == nil && r.Function == nil
		})
	}
	facts := q.o.Explain(rows, a)
	out.Facts = append(out.Facts, facts[:min(len(facts), 100)]...)
	return nil
}

// sighted finds the first and the last record of an address, and its AS number.
func (q *Querier) sighted(ctx context.Context, a netip.Addr, out *model.AddressExplained) error {
	p := &args{}
	at := p.address(a)
	var first, last proto.ColUInt32
	var n proto.ColUInt64
	var as proto.ColUInt32
	err := q.ask(ctx, "SELECT toUnixTimestamp(min(time)) AS a, toUnixTimestamp(max(time)) AS z, count() AS n, argMax(if(src_addr = "+at+", src_as, dst_as), time) AS asn FROM flow WHERE src_addr = "+at+" OR dst_addr = "+at, p,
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

// factsOf says what an address is by the settings in force.
func (ix *index) factsOf(a netip.Addr) model.Facts {
	if r := ix.lookup(a); r != nil {
		return model.Facts{Range: r.Number, Site: r.Site, Scope: r.Scope, Class: r.Class}
	}
	switch {
	case a.IsMulticast() || a.IsLinkLocalUnicast() || a.IsUnspecified() || a == netip.AddrFrom4([4]byte{255, 255, 255, 255}):
		return model.Facts{Range: model.RangeNone, Site: model.SiteNone, Scope: model.ScopeNone, Class: model.ClassInternal}
	case a.IsPrivate():
		return model.Facts{Range: model.RangeUnassigned, Site: model.SiteUnknown, Scope: model.ScopePrivate, Class: model.ClassInternal}
	}
	f := model.Facts{Range: model.RangeInternet, Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet}
	if p := ix.providerOf(a); p != nil {
		f.Range = p.Number
	}
	return f
}

// providerOf gives the list with the smallest prefix that holds an address. For the same size, the order of the lists.
func (ix *index) providerOf(a netip.Addr) *model.Provider {
	var best *model.Provider
	bits := -1
	for i := range ix.s.Providers {
		x := &ix.s.Providers[i]
		for _, p := range x.Prefixes {
			if p.Contains(a) && (p.Bits() > bits || p.Bits() == bits && x.Order < best.Order) {
				best, bits = x, p.Bits()
			}
		}
	}
	return best
}

// memberOf is builder.member for one address and not for a table.
func (ix *index) memberOf(g *model.Group, f model.Facts, p *model.Provider, depth int) bool {
	if g == nil || depth > maxGroupDepth {
		return false
	}
	r := ix.ranges[f.Range]
	any := func(m *model.Members) bool {
		return m.Enterprise && !f.Scope.Outside() || slices.Contains(m.Sites, f.Site) || m.Classes&f.Class != 0 ||
			r == nil && p != nil && slices.Contains(m.Providers, p.Number) ||
			r != nil && r.Label != 0 && slices.Contains(m.Labels, r.Label) ||
			r != nil && slices.ContainsFunc(m.Prefixes, func(x netip.Prefix) bool { return holds(x.Masked(), r.Prefix) }) ||
			slices.ContainsFunc(m.Groups, func(id uint32) bool { return ix.memberOf(ix.groups[id], f, p, depth+1) })
	}
	return (g.Rest || any(&g.Includes)) && !any(&g.Excludes)
}

var countsWords = map[model.Role]string{
	model.RoleNotSet:   "Nobody has set its role. So nothing that arrives here is counted, and Data quality lists it.",
	model.RoleHosts:    "Every record that arrives here is counted, but those whose next hop faces the hosts at another router of this site.",
	model.RoleCloud:    "Every record that arrives here is counted, but those whose next hop faces the hosts at another router of this site.",
	model.RoleFirewall: "A record that arrives here is counted when its source is outside the enterprise.",
	model.RoleWAN:      "Nothing that arrives here is counted. The router where it entered the network counts it.",
	model.RoleRouter:   "Nothing that arrives here is counted. The router where it entered the network counts it.",
	model.RoleTunnel:   "Nothing that arrives here is counted. The router where it entered the network counts it.",
	model.RoleOutside:  "What arrives here is seen outside the firewall. It adds to the outside totals only.",
	model.RoleUnused:   "This interface should carry nothing. What arrives here is kept, not counted, and reported.",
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
	out := &model.InterfaceExplained{Interface: ix.ref("interface", x.ID), Router: ix.ref("router", x.Router), At: at.UTC(), Role: x.Role.String(), Counts: countsWords[x.Role]}
	i := slices.IndexFunc(x.Indexes, func(p model.IndexPeriod) bool { return !at.Before(p.From) && (p.To == nil || at.Before(*p.To)) })
	if i < 0 {
		out.Counts += " The settings know no index of it at this time."
		return out, nil
	}
	out.Index = int64(x.Indexes[i].Index)
	from := at.Truncate(time.Hour).Unix()
	return out, q.Gate(ctx, v, func(ctx context.Context) error {
		a := &args{}
		var share proto.ColFloat64
		return q.ask(ctx, "SELECT if(count() = 0, 0., countIf(mark = 1) / count()) AS share FROM flow WHERE time >= "+a.seconds(from)+" AND time < "+a.seconds(from+3600)+" AND router = "+a.number(int64(x.Router))+" AND in_if = "+a.number(out.Index), a,
			proto.Results{{Name: "share", Data: &share}}, func(int) error { out.CountedShare = share.Row(0); return nil })
	})
}
