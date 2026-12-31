package api

import (
	"cmp"

	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

func init() { add((*Server).serverRoutes) }

// serverRoutes answers for the enterprise servers. All of them are in memory (settings.Store.EveryServer), and what flo knows of their addresses
// too: so a list looks in both, and sorts by both.
func (s *Server) serverRoutes() handlers {
	h := handlers{
		"listEnterpriseServers": s.listServers,
		"listServerSites":       s.listServerSites,
		"getEnterpriseServer":   func(c *call) (any, error) { return s.enterpriseServer(c) },
	}
	changes(h, "EnterpriseServer", s.Settings.EnterpriseServers, func(c *call, out *apitypes.EnterpriseServer, err error) (any, error) {
		if err != nil {
			return nil, err
		}
		return out, s.dressServer(c, out)
	})
	return h
}

// enterpriseServer gives the server that a request names, with its figures. Its page (entities_routes.go) begins with it too.
func (s *Server) enterpriseServer(c *call) (*apitypes.EnterpriseServer, error) {
	x, err := s.Settings.EnterpriseServers.Get(c.ctx(), c.actor(), c.id())
	if err != nil {
		return nil, err
	}
	return x, s.dressServer(c, x)
}

func (s *Server) dressServer(c *call, x *apitypes.EnterpriseServer) error {
	one := []apitypes.EnterpriseServer{*x}
	s.facts(c.reader()).tell(one)
	if err := s.serverFigures(c.ctx(), one); err != nil {
		return err
	}
	err := s.shownServers(c, one)
	*x = one[0]
	return err
}

// chosenServers gives the servers that the filters of a request leave, with what flo knows of them, in the order of their names.
func (s *Server) chosenServers(c *call) ([]apitypes.EnterpriseServer, error) {
	all, inForce, err := s.Settings.EveryServer(c.ctx())
	if err != nil {
		return nil, err
	}
	all = slices.Clone(all)
	facts := s.facts(c.reader())
	facts.tell(all)
	if err := s.serverFigures(c.ctx(), all); err != nil {
		return nil, err
	}
	find := strings.ToLower(c.text("find"))
	near, isRange := ranges.Typed(find)
	now := s.Now()
	return slices.DeleteFunc(all, func(x apitypes.EnterpriseServer) bool {
		has := func(is func(*apitypes.ServerEntry) bool) bool {
			for i := range x.Entries {
				if is(&x.Entries[i]) {
					return true
				}
			}
			return false
		}
		if ended := !x.To.IsZero() && !x.To.After(now) && !inForce(x.Id, now); ended != c.yes("ended") {
			return true
		}
		public := has(func(e *apitypes.ServerEntry) bool { return e.Public != "no" })
		switch c.text("public") {
		case "no":
			if public {
				return true
			}
		case "yes":
			if !public {
				return true
			}
		case "finding":
			if x.Reached == nil || *x.Reached == 0 {
				return true
			}
		}
		if id := c.text("site"); id != "" && !has(func(e *apitypes.ServerEntry) bool { return e.Site.Id == id }) && !(id == "0" && len(x.Entries) == 0) {
			return true
		}
		if id := c.text("organization"); id != "" && !has(func(e *apitypes.ServerEntry) bool { return cmp.Or(e.Organization.Id, "0") == id }) {
			return true
		}
		return find != "" && !strings.Contains(strings.ToLower(x.Name+"\n"+x.Slug+"\n"+x.Note), find) && !has(func(e *apitypes.ServerEntry) bool {
			return isRange && (overlaps(near, e.Range) || overlaps(near, e.PublicAddress)) || strings.Contains(strings.ToLower(entryText(e)), find)
		})
	}), nil
}

func overlaps(p netip.Prefix, text string) bool {
	q, ok := ranges.Typed(text)
	return ok && p.Overlaps(q)
}

// entryText is where a search looks beside the name of a server.
func entryText(e *apitypes.ServerEntry) string {
	text := strings.Join([]string{e.Range, e.PublicAddress, e.Organization.Name, e.Organization.Detail, e.Label.Name, e.Function}, "\n")
	for k, v := range e.Tags {
		text += "\n" + k + "=" + v
	}
	return text
}

func (s *Server) listServers(c *call) (any, error) {
	list, err := s.chosenServers(c)
	if err != nil {
		return nil, err
	}
	if err := s.sortServers(c, list); err != nil {
		return nil, err
	}
	out, err := page(c, list)
	if err != nil {
		return nil, err
	}
	return out, s.shownServers(c, out.Items)
}

func (s *Server) sortServers(c *call, list []apitypes.EnterpriseServer) error {
	column, down := strings.CutPrefix(c.text("order"), "-")
	var by func(*apitypes.EnterpriseServer) *float64
	number := func(n int64) *float64 { return new(float64(n)) }
	switch column {
	case "":
		return nil
	case "name":
		places := make(map[int64]int64, len(list)) // they come in this order
		for i, x := range list {
			places[x.Id] = int64(i)
		}
		by = func(x *apitypes.EnterpriseServer) *float64 { return number(places[x.Id]) }
	case "bytes_day":
		by = func(x *apitypes.EnterpriseServer) *float64 { return x.BytesDay }
	case "changed_at":
		by = func(x *apitypes.EnterpriseServer) *float64 { return number(x.ChangedAt.UnixMicro()) }
	case "source", "organization":
		text := func(x *apitypes.EnterpriseServer) string { return x.Source }
		if column == "organization" {
			text = func(x *apitypes.EnterpriseServer) string {
				if len(x.Entries) == 0 {
					return ""
				}
				return x.Entries[0].Organization.Name
			}
		}
		texts := map[string]bool{}
		for i := range list {
			texts[text(&list[i])] = true
		}
		places, err := s.places(c.ctx(), texts)
		if err != nil {
			return err
		}
		by = func(x *apitypes.EnterpriseServer) *float64 { return places[text(x)] }
	}
	sortBy(list, func(x apitypes.EnterpriseServer) *float64 { return by(&x) }, down)
	return nil
}

// shownServers adds the names of the hosts to the servers that a person sees, and notes the watched and threat ranges among them.
func (s *Server) shownServers(c *call, list []apitypes.EnterpriseServer) error {
	at := map[netip.Addr][]*apitypes.ServerEntry{}
	watched := 0
	for i := range list {
		for j := range list[i].Entries {
			e := &list[i].Entries[j]
			if a, err := netip.ParseAddr(e.Range); err == nil {
				at[a] = append(at[a], e)
			}
			var class model.Class
			if class.UnmarshalText([]byte(e.Class)) == nil && class.Restricted() {
				watched++
			}
		}
	}
	addresses := make([]netip.Addr, 0, len(at))
	for a := range at {
		addresses = append(addresses, a)
	}
	names, err := s.Settings.HostNames(c.ctx(), addresses)
	if err != nil {
		return err
	}
	for a, name := range names {
		for _, e := range at[a] {
			e.HostName = name
		}
	}
	if watched == 0 {
		return nil
	}
	return s.sawWatched(c.ctx(), c.actor(), "the enterprise servers", watched)
}

// listServerSites gives a line for each site with a server, and last one for those in no known site.
func (s *Server) listServerSites(c *call) (any, error) {
	list, err := s.chosenServers(c)
	if err != nil {
		return nil, err
	}
	at, refs := map[uint32][]*apitypes.EnterpriseServer{}, map[uint32]apitypes.Ref{}
	for i := range list {
		x := &list[i]
		entries := x.Entries
		if len(entries) == 0 {
			entries = []apitypes.ServerEntry{{Site: noKnownSite}}
		}
		for _, e := range entries {
			id := siteOf(e)
			if refs[id] = e.Site; len(at[id]) == 0 || at[id][len(at[id])-1] != x {
				at[id] = append(at[id], x)
			}
		}
	}
	out := &apitypes.ServerSiteList{Items: []apitypes.ServerSiteLine{}, Total: int64(len(at))}
	sums := s.serverDay(c.ctx()).bySite(at)
	names := map[string]bool{}
	for id, servers := range at {
		out.Items = append(out.Items, apitypes.ServerSiteLine{Site: refs[id], Servers: int64(len(servers)), BytesDay: sums[id]})
		if id != 0 {
			names[refs[id].Name] = true
		}
	}
	places, err := s.places(c.ctx(), names)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(out.Items, func(a, b apitypes.ServerSiteLine) int { return cmp.Compare(a.Site.Id, b.Site.Id) })
	sortBy(out.Items, func(x apitypes.ServerSiteLine) *float64 { return places[x.Site.Name] }, false)
	out.Items = out.Items[:min(len(out.Items), maxServerSites)]
	return out, nil
}

// maxServerSites is ServerSiteList in the contract.
const maxServerSites = 1000

// noKnownSite is where an address stands of which flo does not know the site, and a server without an address.
var noKnownSite = apitypes.Ref{Kind: "site", Id: "0", Name: "No known site"}

func siteOf(e apitypes.ServerEntry) uint32 {
	id, _ := strconv.ParseUint(e.Site.Id, 10, 32)
	return uint32(id)
}

// entryFacts tells what the merged ranges say of the addresses of servers. The names come from the settings in force, each once.
type entryFacts struct {
	s      *Server
	of     *rangeTree
	reader bool
	refs   map[string]map[uint32]apitypes.Ref
}

func (s *Server) facts(reader bool) *entryFacts {
	return &entryFacts{s: s, of: s.servers.ranges(s.Settings.Current()), reader: reader, refs: map[string]map[uint32]apitypes.Ref{"site": {}, "organization": {}, "label": {}}}
}

func (f *entryFacts) ref(kind string, id uint32) apitypes.Ref {
	x, ok := f.refs[kind][id]
	if !ok {
		x = f.s.Questions.Ref(kind, id)
		f.refs[kind][id] = x
	}
	return x
}

// tell fills the entries of servers. They become entries of their own: those of the store stay as they are.
func (f *entryFacts) tell(list []apitypes.EnterpriseServer) {
	for i := range list {
		list[i].Entries = slices.Clone(list[i].Entries)
		for j := range list[i].Entries {
			e := &list[i].Entries[j]
			e.Site, e.Class, e.Tags = noKnownSite, model.ClassInternal.String(), map[string]string{}
			in, _ := ranges.Typed(e.Range)
			r := f.of.around(in)
			if r == nil {
				continue
			}
			if r.Site >= model.FirstNumber {
				e.Site = f.ref("site", r.Site)
			}
			if r.Organization != 0 {
				e.Organization = f.ref("organization", r.Organization)
			}
			if r.Label != 0 {
				e.Label = f.ref("label", r.Label)
			}
			if r.Tags != nil {
				e.Tags = r.Tags // nobody changes it
			}
			e.Function, e.Class = r.Function, shownClass(r, f.reader)
		}
	}
}
