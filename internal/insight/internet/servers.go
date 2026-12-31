package internet

import (
	"cmp"
	"context"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/ranges"
	"github.com/robert-patrick-texas/flo/internal/servers"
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
	same, askedSame, err := p.atOwnAddress(ctx, terms, list)
	if err != nil {
		return nil, err
	}
	chosen, asked = append(chosen, same...), append(asked, askedSame...)
	reached, info, err := p.Questions.Reached(ctx, v, f.Time, asked)
	if err != nil {
		return nil, err
	}
	measured, err := p.Questions.MeasuredSites(ctx, v, info.From, info.To, []time.Time{info.From}, int64(info.To.Sub(info.From).Seconds()))
	if err != nil {
		return nil, err
	}
	out := &apitypes.ServersJoined{Items: []apitypes.ServerJoined{}, Info: *info}
	outside := info.Coverage.Status == apitypes.CoverageStatusComplete
	short := map[string]bool{}
	for i, s := range chosen {
		if !during(s.PublishedServer, info) {
			continue
		}
		unseen := gap{}
		if s.site < model.FirstNumber {
			unseen = noSite
		} else {
			if s.Site.Id == "" {
				s.Site = p.Questions.Ref("site", s.site)
			}
			if !measured[query.SiteDirection{Site: s.site, Direction: model.In}].Whole || !measured[query.SiteDirection{Site: s.site, Direction: model.Out}].Whole {
				unseen = silent
				short[p.Questions.Ref("site", s.site).Name] = true
			}
		}
		var also []string
		for _, o := range s.also {
			if during(o, info) {
				also = append(also, o.Name)
			}
		}
		out.Items = append(out.Items, joined(s.PublishedServer, reached[i], outside, unseen, also))
	}
	if len(short) > 0 && outside {
		out.Info.Coverage.Status = apitypes.CoverageStatusIncomplete
	}
	for _, name := range slices.Sorted(maps.Keys(short)) {
		out.Info.Coverage.Notes = append(slices.Clone(out.Info.Coverage.Notes), "The routers inside "+name+" did not report all of this period.")
	}
	slices.SortStableFunc(out.Items, byTraffic)
	out.Total = int64(len(out.Items))
	out.Items = out.Items[:min(len(out.Items), maxServers)]
	return out, nil
}

func byTraffic(a, b apitypes.ServerJoined) int {
	return cmp.Or(-cmp.Compare(model.OrZero(a.OutsideBytes)+model.OrZero(a.InsideBytes), model.OrZero(b.OutsideBytes)+model.OrZero(b.InsideBytes)), strings.Compare(a.Server.Name, b.Server.Name))
}

// during says whether a server was published in the period of an answer.
func during(s apitypes.PublishedServer, info *model.Info) bool {
	return s.From.Before(info.To) && (s.To.IsZero() || s.To.After(info.From))
}

// placed is a published server with the site that it stands at, and the other entries that lead to it.
type placed struct {
	apitypes.PublishedServer
	site uint32
	also []apitypes.PublishedServer
}

// innerPort is the one at the server. 0: all of them.
func innerPort(s apitypes.PublishedServer) int64 { return cmp.Or(s.ServerPort, s.PublicPort) }

// alsoAs finds the other entries for the same server among those with its address.
func alsoAs(s apitypes.PublishedServer, there []apitypes.PublishedServer) (out []apitypes.PublishedServer) {
	for _, o := range there {
		if a, b := innerPort(s), innerPort(o); o.Id != s.Id && o.DisabledAt.IsZero() && o.Protocol == s.Protocol && (a == b || a == 0 || b == 0) {
			out = append(out, o)
		}
	}
	return out
}

// choose gives the servers that the selection is about, and the question for each one.
func (p *Page) choose(terms []model.Term, list []apitypes.PublishedServer) ([]placed, []query.Published, error) {
	if err := only(terms, "The list of published servers takes only a site or an address", "site", "host", "address"); err != nil {
		return nil, nil, err
	}
	if _, err := matches(terms, 0); err != nil {
		return nil, nil, err // also without a server
	}
	table, at := ranges.TableOf(p.Settings.Current()), byInside(list)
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
		chosen = append(chosen, placed{s, site, alsoAs(s, at[s.ServerAddress])})
		asked = append(asked, query.Published{Protocol: uint8(s.Protocol), Public: netip.AddrPortFrom(public, uint16(s.PublicPort)), Server: netip.AddrPortFrom(server, uint16(innerPort(s))), From: s.From, To: s.To})
	}
	return chosen, asked, nil
}

// atOwnAddress gives the entries of enterprise servers that are public without NAT, in the form of the others: the same address outside and inside.
// They are in no list of published servers, so each has a number below 0 here.
func (p *Page) atOwnAddress(ctx context.Context, terms []model.Term, list []apitypes.PublishedServer) (chosen []placed, asked []query.Published, err error) {
	pieces, names, err := p.Questions.ServerPieces(ctx)
	if err != nil {
		return nil, nil, err
	}
	table, there := ranges.TableOf(p.Settings.Current()), byInside(list)
	at := func(ms int64) time.Time {
		if ms == 0 {
			return time.Time{}
		}
		return time.UnixMilli(ms).UTC()
	}
	id := int64(0)
	for _, s := range names {
		for _, e := range pieces[s.Number] {
			if !e.Public {
				continue
			}
			address, port := e.Range.String(), int64(0)
			if e.Range.IsSingleIP() {
				address = e.Range.Addr().String()
			}
			if slices.ContainsFunc(there[address], func(o apitypes.PublishedServer) bool { return publishes(o, &e.Entry) }) {
				continue
			}
			site := table.Find(e.Range.Addr()).Site
			fits, err := matches(terms, site, e.Range.Addr())
			if err != nil {
				return nil, nil, err
			}
			if !fits {
				continue
			}
			if len(e.Ports) == 1 && e.Ports[0].From == e.Ports[0].To {
				port = int64(e.Ports[0].From)
			}
			id--
			chosen = append(chosen, placed{site: site, PublishedServer: apitypes.PublishedServer{Id: id, Name: s.Name, Protocol: int64(e.Protocol), PublicAddress: address, PublicPort: port, ServerAddress: address, ServerPort: port,
				From: at(e.From), To: at(e.To), Server: apitypes.Ref{Kind: "server", Id: strconv.FormatUint(uint64(s.Number), 10), Name: s.Name}, Source: "flo"}})
			asked = append(asked, query.Published{Same: &e})
		}
	}
	return chosen, asked, nil
}

// byInside finds the published servers of an address inside.
func byInside(list []apitypes.PublishedServer) map[string][]apitypes.PublishedServer {
	out := map[string][]apitypes.PublishedServer{}
	for _, s := range list {
		out[s.ServerAddress] = append(out[s.ServerAddress], s)
	}
	return out
}

// publishes says that an entry is there because the firewall publishes its address, the one of o inside, at another one. Such an entry holds no longer
// than o: with a time of its own, the server is public at its own address too. An entry has whole milliseconds, rounded up.
func publishes(o apitypes.PublishedServer, e *servers.Entry) bool {
	port := innerPort(o)
	return o.DisabledAt.IsZero() && o.Protocol == int64(e.Protocol) && o.From.UnixMilli() <= e.From && (o.To.IsZero() || e.To != 0 && e.To <= o.To.Add(time.Millisecond-1).UnixMilli()) &&
		(port == 0 && len(e.Ports) == 0 || len(e.Ports) == 1 && int64(e.Ports[0].From) == port && int64(e.Ports[0].To) == port)
}

// matches says that every part of the selection fits a server. only() let through nothing but a site or an address.
func matches(terms []model.Term, site uint32, addrs ...netip.Addr) (bool, error) {
	for _, t := range terms {
		_, f, _ := model.FindField(t.Field)
		fits := false
		for _, value := range t.Values {
			if f.Name == "site" {
				fits = fits || value == strconv.Itoa(int(site))
				continue
			}
			of, err := prefixOf(value)
			if err != nil {
				return false, err
			}
			fits = fits || slices.ContainsFunc(addrs, of.Contains)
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

// gap is why flo did not see all that came to a server inside, and what helps. Empty: it did.
type gap struct{ why, next string }

var (
	silent = gap{why: "The routers inside did not report all the time"}
	noSite = gap{why: "flo does not know at which site this server is", next: " Give the entry a site, or add a range for the address of the server."}
)

// joined puts the two sides of one server side by side. Nothing seen is 0 only where the routers of that side reported all the
// time. Else nobody knows, and flo gives no verdict. also names the other entries for the server: a client that came by one of them
// is seen inside too.
func joined(s apitypes.PublishedServer, r query.Reached, outside bool, unseen gap, also []string) apitypes.ServerJoined {
	j, inside := apitypes.ServerJoined{Server: s}, unseen == gap{}
	if outside || r.OutsideBytes > 0 {
		j.OutsideBytes, j.OutsideClients = new(float64(r.OutsideBytes)), new(int64(r.OutsideClients))
	}
	if inside || r.InsideBytes > 0 {
		j.InsideBytes, j.InsideClients = new(float64(r.InsideBytes)), new(int64(r.InsideClients))
	}
	clients := func(n uint64) string { return format.Plural(int64(n), "client") }
	came := clients(r.OutsideClients) + " came to the public address"
	switch {
	case r.OutsideBytes > 0 && r.InsideBytes > 0:
		j.State, j.Detail = both(r, outside, unseen)
		if n := r.InsideClients - r.BothClients; n > 0 {
			j.Detail += " " + clients(n) + " came another way" + alsoWords(also) + "."
		}
	case r.OutsideBytes > 0 && inside:
		j.State, j.Detail = apitypes.ServerJoinedStateOutsideOnly, came+", and none reached the server. The firewall stopped or answered them, or this entry is wrong."
	case r.InsideBytes > 0 && outside:
		j.State, j.Detail = apitypes.ServerJoinedStateInsideOnly, clients(r.InsideClients)+" reached the server, and none by this public address. There is another way in, or this entry is wrong."
		if len(also) > 0 {
			j.Detail = clients(r.InsideClients) + " reached the server, and none by this public address" + alsoWords(also) + "."
		}
	case r.OutsideBytes > 0:
		j.State, j.Detail = apitypes.ServerJoinedStateUnknown, came+". "+unseen.why+", so nobody knows whether they reached the server."+unseen.next
	case r.InsideBytes > 0:
		j.State, j.Detail = apitypes.ServerJoinedStateUnknown, clients(r.InsideClients)+" reached the server. The routers outside did not report all the time, so nobody knows how they came."
	case outside && inside:
		j.State, j.Detail = apitypes.ServerJoinedStateNone, "No traffic with the Internet."
	default:
		why := cmp.Or(unseen.why, "The routers outside did not report all the time")
		j.State, j.Detail = apitypes.ServerJoinedStateUnknown, "flo saw no traffic. "+why+", so nobody knows whether there was any."+unseen.next
	}
	return j
}

func alsoWords(also []string) string {
	if len(also) == 0 {
		return ""
	}
	return ": the server is also published as " + strings.Join(also[:min(3, len(also))], ", ")
}

// both compares the clients of the two sides, and not only their numbers: others can have come by another address or a tunnel.
func both(r query.Reached, outside bool, unseen gap) (apitypes.ServerJoinedState, string) {
	came, through := format.Plural(int64(r.OutsideClients), "client"), format.Count(float64(r.BothClients))
	switch {
	case !outside || unseen != gap{}:
		state, why := apitypes.ServerJoinedStateBoth, cmp.Or(unseen.why, "The routers outside did not report all the time")
		if r.BothClients == 0 {
			state = apitypes.ServerJoinedStateUnknown
		}
		return state, came + " came to the public address, and flo saw " + through + " of them at the server. " + why + ", so there may be more." + unseen.next
	case r.BothClients == 0:
		return apitypes.ServerJoinedStateOutsideOnly, came + " came to the public address, and none of them reached the server. The firewall stopped or answered them, or this entry is wrong."
	case r.BothClients < r.OutsideClients:
		return apitypes.ServerJoinedStateBoth, through + " of " + came + " reached the server. The firewall stopped or answered the others."
	}
	return apitypes.ServerJoinedStateBoth, "All clients reached the server: " + through + "."
}
