package fake

import (
	"context"
	"math"
	"net/netip"
	"slices"
	"strconv"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Servers are the enterprise servers of the made-up network: Payroll stands at two data centers and is public through NAT, Partner portal is
// public at its own IPv6 address, and somebody on the Internet reached File server S27, which is not marked as public.
func Servers() []apitypes.EnterpriseServer {
	changed, since := Start.AddDate(0, 0, 19).Add(14*time.Hour), Start.AddDate(0, 0, 15)
	add := func(id int64, name, source string, bytes float64, reached int64, entries ...apitypes.ServerEntry) apitypes.EnterpriseServer {
		s := apitypes.EnterpriseServer{Id: id, Revision: 3, Name: name, Slug: model.Slug(name), Source: source, ChangedAt: changed, BytesDay: &bytes, CountedSince: &since, Reached: &reached, Entries: entries}
		if source == "flo" {
			s.UpdatedBy = "Example Operator"
		}
		for i := range entries {
			e := &entries[i]
			e.Source, e.Class, e.Function = source, "internal", "servers"
			e.Organization = ref("organization", 101, "Operations")
		}
		return s
	}
	dc1, dc2 := ref("site", firstCenter, "DC1"), ref("site", firstCenter+1, "DC2")
	prod := map[string]string{"env": "prod"}
	return []apitypes.EnterpriseServer{
		add(101, "Payroll", "flo", 812_345_678_901, 0,
			apitypes.ServerEntry{Range: "198.18.100.20", Protocol: 6, Ports: []apitypes.PortSpan{{From: 8443, To: 8443}}, Public: "other", PublicAddress: "203.0.113.80", PublicPort: 443, Site: dc1, Tags: prod, HostName: "payroll01.example.com"},
			apitypes.ServerEntry{Range: "198.18.101.20", Protocol: 6, Ports: []apitypes.PortSpan{{From: 443, To: 443}, {From: 8000, To: 8100}}, Public: "no", Site: dc2, Tags: prod, HostName: "payroll02.example.com"}),
		add(102, "Partner portal", "csv", 91_234_567_890, 0,
			apitypes.ServerEntry{Range: "2001:db8:d001:1::20", Protocol: 6, Ports: []apitypes.PortSpan{{From: 443, To: 443}}, Public: "same", Site: dc1, Tags: prod}),
		add(103, "File server S27", "flo", 4_123_456_789, 14,
			apitypes.ServerEntry{Range: "198.18.26.30", Public: "no", Site: ref("site", firstSite+26, "S27"), Tags: map[string]string{}, HostName: "s27-fs-001.example.com"}),
	}
}

// serverOf names the server that has an address, whatever the port. The zero Ref: none.
func serverOf(a netip.Addr) apitypes.Ref {
	for _, s := range Servers() {
		if slices.ContainsFunc(s.Entries, func(e apitypes.ServerEntry) bool { return e.Range == a.String() }) {
			return ref("server", s.Id, s.Name)
		}
	}
	return apitypes.Ref{}
}

// namesAnEnd says whether a selection chooses the near end of a flow, so that both_ends changes nothing (contract/query.md).
func (q Querier) namesAnEnd(ctx context.Context, v model.Viewer, terms []model.Term, search string) bool {
	if p, err := q.Parse(ctx, v, search); err == nil {
		terms = slices.Concat(terms, p.Terms)
	}
	return slices.ContainsFunc(terms, func(t model.Term) bool {
		end, f, _ := model.FindField(t.Field)
		return t.Op != apitypes.TermOpNot && (end == "near" || end == "far" || slices.Contains([]string{"site", "region", "site_kind", "host", "address", "server", "label", "organization", "range"}, f.Name))
	})
}

// TopTalkers makes eight lists with made-up numbers.
func (q Querier) TopTalkers(ctx context.Context, v model.Viewer, in apitypes.TopTalkersQuery) (*apitypes.TopTalkers, error) {
	by := map[apitypes.TopTalkersQueryBy]string{apitypes.TopTalkersQueryByHost: "near.host", apitypes.TopTalkersQueryBySite: "near.site", apitypes.TopTalkersQueryByApp: "app"}[in.By]
	if err := q.check(ctx, v, model.Question{View: apitypes.QueryViewCounted, Terms: in.Selection, GroupBy: []string{by}}, in.Search); err != nil {
		return nil, err
	}
	info, err := q.info(in.Time, model.Settled(q.Clock.Now()))
	if err != nil {
		return nil, err
	}
	length := info.To.Sub(info.From)
	out := &apitypes.TopTalkers{Info: info, Before: info, BothEnds: in.By != apitypes.TopTalkersQueryByApp && !q.namesAnEnd(ctx, v, in.Selection, in.Search)}
	out.Before.From, out.Before.To = info.From.Add(-length), info.From
	all, limit := q.values(by, in.Selection), int(in.Limit)
	if limit == 0 {
		limit = 10
	}
	// Each list begins at another row, so that they differ.
	list := func(shift int, top float64) apitypes.TalkerList {
		l := apitypes.TalkerList{Rows: []apitypes.TalkerRow{}, More: len(all) > limit}
		for i := range min(limit, len(all)) {
			row := apitypes.TalkerRow{Key: all[(i+shift)%len(all)], Value: math.Round(top * q.narrow(in.Selection, in.Search) / float64(i+2))}
			if a, err := netip.ParseAddr(row.Key.Id); err == nil {
				row.Server = serverOf(a)
			}
			l.Rows = append(l.Rows, row)
		}
		return l
	}
	out.Volume, out.Received, out.Sent, out.Packets = list(0, 2e12), list(1, 1.5e12), list(2, 5e11), list(0, 2e9)
	out.Connections, out.Clients, out.Destinations, out.Grew = list(3, 4e6), list(4, 4000), list(5, 900), list(6, 3e11)
	unstarted := 0.02
	out.Clients.Unstarted, out.Destinations.Unstarted = &unstarted, &unstarted
	for i := range out.Grew.Rows {
		before := math.Round(out.Grew.Rows[i].Value * float64(i) / 20) // the first row is new
		out.Grew.Rows[i].Before = &before
	}
	return out, nil
}

// serverKeys has a row for each server, and one for the traffic without any.
func serverKeys() []apitypes.Key {
	var out []apitypes.Key
	for _, s := range Servers() {
		out = append(out, apitypes.Key{Id: strconv.FormatInt(s.Id, 10), Name: s.Name})
	}
	return append(out, apitypes.Key{Id: "0", Name: "No server"})
}
