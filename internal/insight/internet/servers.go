package internet

import (
	"cmp"
	"context"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// maxServers is how many the page shows (contract/openapi/internet.yaml). The total says how many there are.
const maxServers = 1000

// Servers joins each published server across the firewall: what outside addresses sent to its public address and got from it,
// beside the same at the server. list has the published servers, also those that ended. The selection may name sites and
// addresses, which choose servers. Any other part would leave out traffic on one side only, so it is refused.
func (p *Page) Servers(ctx context.Context, v model.Viewer, f apitypes.Focus, list []apitypes.PublishedServer) (*apitypes.ServersJoined, error) {
	terms, err := p.Questions.Terms(ctx, v, f)
	if err != nil {
		return nil, err
	}
	chosen, asked, err := p.choose(terms, list)
	if err != nil {
		return nil, err
	}
	reached, info, err := p.Questions.Reached(ctx, v, f.Time, asked)
	if err != nil {
		return nil, err
	}
	measured, err := p.Questions.MeasuredSites(ctx, v, info.From, info.To, info.From, int64(info.To.Sub(info.From).Seconds()))
	if err != nil {
		return nil, err
	}
	out := &apitypes.ServersJoined{Items: []apitypes.ServerJoined{}, Info: *info}
	outside := info.Coverage.Status == apitypes.CoverageStatusComplete
	short := map[string]bool{}
	for i, s := range chosen {
		if !s.From.Before(info.To) || !s.To.IsZero() && !s.To.After(info.From) {
			continue // it was not published in this period
		}
		at := s.site
		inside := measured[query.SiteDirection{Site: at, Direction: model.In}].Whole && measured[query.SiteDirection{Site: at, Direction: model.Out}].Whole
		if !inside {
			short[p.Questions.Ref("site", at).Name] = true
		}
		if s.Site.Id == "" && at >= model.FirstNumber {
			s.Site = p.Questions.Ref("site", at)
		}
		out.Items = append(out.Items, joined(s.PublishedServer, reached[i], outside, inside))
	}
	if len(short) > 0 && outside {
		out.Info.Coverage.Status = apitypes.CoverageStatusIncomplete
	}
	for _, name := range slices.Sorted(maps.Keys(short)) {
		out.Info.Coverage.Notes = append(slices.Clone(out.Info.Coverage.Notes), "The routers inside "+name+" did not report all of this period.")
	}
	slices.SortStableFunc(out.Items, func(a, b apitypes.ServerJoined) int {
		return cmp.Or(-cmp.Compare(known(a.OutsideBytes)+known(a.InsideBytes), known(b.OutsideBytes)+known(b.InsideBytes)), strings.Compare(a.Server.Name, b.Server.Name))
	})
	out.Total = int64(len(out.Items))
	out.Items = out.Items[:min(len(out.Items), maxServers)]
	return out, nil
}

// placed is a published server with the site that it stands at.
type placed struct {
	apitypes.PublishedServer
	site uint32
}

// choose gives the servers that the selection is about, and the question for each one.
func (p *Page) choose(terms []model.Term, list []apitypes.PublishedServer) ([]placed, []query.Published, error) {
	if _, err := matches(terms, 0); err != nil {
		return nil, nil, err // also without a server
	}
	table := ranges.TableOf(p.Settings.Current())
	var chosen []placed
	var asked []query.Published
	for _, s := range list {
		public, err1 := netip.ParseAddr(s.PublicAddress)
		server, err2 := netip.ParseAddr(s.ServerAddress)
		if err1 != nil || err2 != nil || !s.DisabledAt.IsZero() {
			continue
		}
		site := table.Find(server).Site
		if s.SiteId != nil {
			site = uint32(*s.SiteId)
		}
		fits, err := matches(terms, site, public, server)
		if err != nil {
			return nil, nil, err
		}
		if !fits {
			continue
		}
		inner := cmp.Or(s.ServerPort, s.PublicPort) // 0: the firewall keeps the port
		chosen = append(chosen, placed{s, site})
		asked = append(asked, query.Published{Protocol: uint8(s.Protocol), Public: netip.AddrPortFrom(public, uint16(s.PublicPort)), Server: netip.AddrPortFrom(server, uint16(inner)), From: s.From, To: s.To})
	}
	return chosen, asked, nil
}

// matches says that every part of the selection fits a server.
func matches(terms []model.Term, site uint32, addrs ...netip.Addr) (bool, error) {
	for _, t := range terms {
		_, f, _ := model.FindField(t.Field)
		fits := false
		for _, value := range t.Values {
			switch f.Name {
			case "site":
				fits = fits || value == strconv.Itoa(int(site))
			case "host", "address":
				of, err := prefixOf(value)
				if err != nil {
					return false, err
				}
				fits = fits || slices.ContainsFunc(addrs, of.Contains)
			default:
				return false, apitypes.NotPossible("The list of published servers takes only a site or an address, and the selection has "+f.Name+".", "Take the "+f.Name+" out of the selection.")
			}
		}
		if fits == (t.Op == apitypes.TermOpNot) {
			return false, nil
		}
	}
	return true, nil
}

func prefixOf(value string) (netip.Prefix, error) {
	if a, err := netip.ParseAddr(value); err == nil {
		return netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()), nil
	}
	if p, err := netip.ParsePrefix(value); err == nil {
		return p.Masked(), nil
	}
	return netip.Prefix{}, apitypes.NotPossible("The list of published servers does not know host names.", "Select the host by its address.")
}

// joined puts the two sides of one server side by side. Nothing seen is 0 only where the routers of that side reported all the
// time. Else nobody knows, and flo gives no verdict.
func joined(s apitypes.PublishedServer, r query.Reached, outside, inside bool) apitypes.ServerJoined {
	j := apitypes.ServerJoined{Server: s}
	if outside || r.OutsideBytes > 0 {
		j.OutsideBytes, j.OutsideClients = new(float64(r.OutsideBytes)), new(int64(r.OutsideClients))
	}
	if inside || r.InsideBytes > 0 {
		j.InsideBytes, j.InsideClients = new(float64(r.InsideBytes)), new(int64(r.InsideClients))
	}
	clients := func(n uint64) string { return format.Plural(int64(n), "client") }
	out, in := r.OutsideClients, r.InsideClients
	switch {
	case r.OutsideBytes > 0 && r.InsideBytes > 0:
		j.State = apitypes.ServerJoinedStateBoth
		switch {
		case !outside || !inside:
			j.Detail = clients(out) + " came to the public address, and flo saw " + format.Count(float64(in)) + " at the server. Data is missing, so more may have reached it."
		case in < out:
			j.Detail = format.Count(float64(in)) + " of " + clients(out) + " reached the server. The firewall stopped or answered the others."
		default:
			j.Detail = "All clients reached the server: " + format.Count(float64(in)) + "."
		}
	case r.OutsideBytes > 0 && inside:
		j.State, j.Detail = apitypes.ServerJoinedStateOutsideOnly, clients(out)+" came to the public address, and none reached the server. The firewall stopped or answered them, or this entry is wrong."
	case r.InsideBytes > 0 && outside:
		j.State, j.Detail = apitypes.ServerJoinedStateInsideOnly, clients(in)+" reached the server, and none by its public address. There is another way in, or this entry is wrong."
	case r.OutsideBytes > 0:
		j.State, j.Detail = apitypes.ServerJoinedStateUnknown, clients(out)+" came to the public address. The routers inside did not report all the time, so nobody knows whether they reached the server."
	case r.InsideBytes > 0:
		j.State, j.Detail = apitypes.ServerJoinedStateUnknown, clients(in)+" reached the server. The routers outside did not report all the time, so nobody knows how they came."
	case outside && inside:
		j.State, j.Detail = apitypes.ServerJoinedStateNone, "No traffic with the Internet."
	default:
		j.State, j.Detail = apitypes.ServerJoinedStateUnknown, "flo saw no traffic, but some routers did not report all the time."
	}
	return j
}
