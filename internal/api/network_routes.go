package api

import (
	"cmp"
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strconv"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

func init() { add((*Server).networkRoutes) }

func (s *Server) networkRoutes() handlers {
	st, h := s.Settings, handlers{}
	crud(h, "Region", "Regions", st.Regions, kind[apitypes.Region]{})
	crud(h, "Location", "Locations", st.Locations, kind[apitypes.Location]{by: numbers("site")})
	crud(h, "Site", "Sites", st.Sites, kind[apitypes.Site]{by: filters(numbers("region"), texts("kind")), fill: func(c *call, items []*apitypes.Site) error {
		if c.yes("busy") {
			s.busiest(c, items)
		}
		return nil
	}})
	crud(h, "Circuit", "Circuits", st.Circuits, kind[apitypes.Circuit]{by: numbers("site")})
	crud(h, "SnmpCredential", "SnmpCredentials", st.Credentials, kind[apitypes.SnmpCredential]{})
	crud(h, "Router", "Routers", st.Routers, kind[apitypes.Router]{by: numbers("site"), fill: s.fillRouters, list: func(c *call) (*listOf[apitypes.Router], error) {
		if !c.yes("trouble") {
			return nil, nil
		}
		routers, err := all(c, st.Routers, numbers("site"))
		if err != nil {
			return nil, err
		}
		if err := s.fillRouters(c, pointers(routers)); err != nil {
			return nil, err
		}
		return page(c, slices.DeleteFunc(routers, func(r apitypes.Router) bool { return r.Health.State == "reporting" && len(r.Health.Faults) == 0 }))
	}})
	crud(h, "Interface", "Interfaces", st.Interfaces, kind[apitypes.Interface]{skip: "create delete", by: filters(numbers("router", "site"), texts("role")), fill: s.fillInterfaces, list: s.busyInterfaces})
	s.networkActions(h)
	return h
}

// networkActions are the routes beside the usual five of each kind.
func (s *Server) networkActions(h handlers) {
	st := s.Settings
	h["setRoles"] = func(c *call) (any, error) {
		in, err := read[apitypes.RoleChange](c)
		if err != nil {
			return nil, err
		}
		p, err := st.SetRoles(c.ctx(), c.actor(), in, c.dry())
		if err != nil {
			return nil, err
		}
		e := c.effect(p)
		if c.dry() && !in.RebuildFrom.IsZero() {
			s.otherwise(c, e, in, s.Now())
		}
		return e, nil
	}
	h["updateSite"] = s.updateSite(h["updateSite"])
	h["discoverRouters"] = func(c *call) (any, error) {
		in, err := read[apitypes.Discover](c)
		if err != nil {
			return nil, err
		}
		in.Routers = slices.Compact(slices.Sorted(slices.Values(in.Routers)))
		if len(in.Routers) == 0 {
			return nil, apitypes.Invalid("The request names no router.", "Choose one or more.")
		}
		// The key is that of internal/discover: the same routers twice are one job.
		return s.enqueue(c, "discover", "Ask "+format.Plural(len(in.Routers), "router")+" for interfaces", in, fmt.Sprintf("%x", sha256.Sum256(fmt.Append(nil, in.Routers))))
	}
	h["listSenders"] = func(c *call) (any, error) {
		items, err := s.senders(c.ctx(), c.who.Viewer, c.yes("ignored"))
		if err != nil {
			return nil, err
		}
		return &listOf[apitypes.Sender]{Items: items, Total: int64(len(items))}, s.guess(c, items)
	}
	h["acceptSender"] = func(c *call) (any, error) {
		in, err := read[apitypes.AcceptSender](c)
		if err != nil {
			return nil, err
		}
		out, _, err := st.AcceptSender(c.ctx(), c.actor(), in)
		if err != nil {
			return nil, err
		}
		return out, s.fillRouters(c, []*apitypes.Router{out})
	}
	h["ignoreSender"] = func(c *call) (any, error) {
		in, err := read[apitypes.SenderAddress](c)
		if err != nil {
			return nil, err
		}
		return nil, st.IgnoreSender(c.ctx(), c.actor(), in)
	}
	h["getRouterReport"], h["listRouterEvents"] = s.routerReport, s.routerEvents
}

// updateSite counts the stored flows of the site again too, when the request says from when. plain is the route without that.
func (s *Server) updateSite(plain func(*call) (any, error)) func(*call) (any, error) {
	return func(c *call) (any, error) {
		from := c.moment("rebuild_from")
		if from.IsZero() {
			return plain(c)
		}
		in, err := read[apitypes.SiteInput](c)
		if err != nil {
			return nil, err
		}
		if !from.Before(s.Now()) {
			return nil, apitypes.Mistakes([]apitypes.FieldProblem{{Field: "rebuild_from", Message: "is in the future"}})
		}
		out, p, err := s.Settings.UpdateSite(c.ctx(), c.actor(), c.id(), c.number("revision"), in, from, c.dry())
		if err != nil || !c.dry() {
			return out, err
		}
		e := c.effect(p)
		e.Warnings = append(e.Warnings, knownLater)
		return e, nil
	}
}

// fillRouters adds the health of the past day. While the flow database is away, or has no row of a new
// router yet, the state is unknown.
func (s *Server) fillRouters(c *call, items []*apitypes.Router) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uint32, len(items))
	for i, r := range items {
		ids[i] = uint32(r.Id)
	}
	var health map[uint32]*apitypes.RouterHealth
	err := s.figures.answers(c.ctx())
	if err == nil {
		health, err = s.routerHealth(c.ctx(), c.who.Viewer, ids)
	}
	if err == nil && len(health) > 0 {
		err = s.trends(c.ctx(), c.who.Viewer, health)
	}
	state, why := apitypes.RouterHealthStateNever, "It has sent nothing in the past day."
	if err != nil {
		s.figures.failed(err)
		health, state, why = nil, apitypes.RouterHealthStateUnknown, "What it sends is not known now."
	} else if s.Settings.Current().Fresh(s.Now()) {
		state, why = apitypes.RouterHealthStateUnknown, "flo has not measured it yet. Look again in a minute."
	}
	for _, r := range items {
		if h := health[uint32(r.Id)]; h != nil {
			r.Health = *h
			continue
		}
		r.Health = apitypes.RouterHealth{State: state, Faults: []string{why}, Trend: []*float64{}}
		if !r.Enabled {
			r.Health.Faults = []string{}
		}
	}
	return nil
}

// fillInterfaces adds what arrived in the past day, and which part of it was counted.
func (s *Server) fillInterfaces(c *call, items []*apitypes.Interface) error {
	if len(items) == 0 || !s.figures.ready(c.ctx()) {
		return nil
	}
	counted, err := s.figures.counted.try(c.ctx(), s.Now(), s.countedShares)
	if err != nil {
		s.figures.failed(err)
	}
	heard, err := s.heard(c.ctx(), c.who.Viewer)
	if err != nil {
		s.figures.failed(err)
	}
	for some := range slices.Chunk(items, 500) {
		ids := make([]string, len(some))
		for i, x := range some {
			ids[i] = strconv.FormatInt(x.Id, 10)
			if part, ok := counted[uint32(x.Id)]; ok {
				x.CountedDay = &part
			}
		}
		a, err := s.Questions.Query(c.ctx(), c.who.Viewer, model.Query{View: apitypes.QueryViewInterface, Kind: apitypes.QueryKindRanking, GroupBy: []string{"interface"}, Limit: 500, Time: yesterday, Selection: []model.Term{{Field: "interface", Values: ids}}})
		if err != nil { // also when an interface is so new that the settings in force do not have it
			s.figures.failed(err)
			continue
		}
		arrived := map[string]*float64{}
		for _, r := range a.Rows {
			arrived[r.Key[0].Id] = r.In
		}
		for i, x := range some {
			router, _ := strconv.ParseUint(x.Router.Id, 10, 32)
			if x.BytesDay = arrived[ids[i]]; x.BytesDay == nil && heard[uint32(router)] {
				x.BytesDay = new(0.0) // its router reported, and nothing arrived
			}
		}
	}
	return nil
}

// heard gives the routers whose traffic of the past day flo knows, at least for a minute: contract/query.md, "Coverage".
func (s *Server) heard(ctx context.Context, v model.Viewer) (map[uint32]bool, error) {
	a, to := &query.Args{}, model.Settled(s.Now())
	rows, err := query.Rows[struct{ Router uint32 }](ctx, s.Questions, v, "SELECT DISTINCT router AS Router FROM (SELECT router, "+query.RouterShare+" AS share FROM router_1m FINAL WHERE time >= "+a.Moment(to.Add(-day))+" AND time < "+a.Moment(to)+" GROUP BY router, time) WHERE share > 0", a)
	out := map[uint32]bool{}
	for _, r := range rows {
		out[r.Router] = true
	}
	return out, err
}

// countedShares gives for each interface which part of the bytes of the past day that arrived on it was counted.
func (s *Server) countedShares(ctx context.Context) (map[uint32]float64, error) {
	a, to := &query.Args{}, model.Settled(s.Now())
	from := to.Add(-day)
	rows, err := query.Rows[struct {
		ID    uint32
		Share float64
	}](ctx, s.Questions, own, "SELECT "+s.Questions.InterfaceID(a, "in_if", from, to)+" AS ID, sumIf(bytes, mark = 1) / sum(bytes) AS Share FROM flow WHERE time >= "+a.Moment(from)+" AND time < "+a.Moment(to)+" AND mark != 4 GROUP BY ID HAVING sum(bytes) > 0", a)
	out := map[uint32]float64{}
	for _, r := range rows {
		out[r.ID] = r.Share // 0 is an index that no interface has: nobody asks for it
	}
	return out, err
}

// busyInterfaces lists the interfaces by traffic, the busiest first. The settings database cannot sort by it.
func (s *Server) busyInterfaces(c *call) (*listOf[apitypes.Interface], error) {
	if c.text("order") != "traffic" {
		return nil, nil
	}
	items, err := all(c, s.Settings.Interfaces, filters(numbers("router", "site"), texts("role")))
	if err != nil {
		return nil, err
	}
	if len(items) > maxSorted {
		return nil, apitypes.NotPossible("These are too many interfaces to sort by traffic.", "Choose a site, a router or a role first.")
	}
	if err := s.fillInterfaces(c, pointers(items)); err != nil {
		return nil, err
	}
	amount := func(x apitypes.Interface) float64 {
		if x.BytesDay == nil {
			return -1
		}
		return *x.BytesDay
	}
	slices.SortStableFunc(items, func(a, b apitypes.Interface) int { return cmp.Compare(amount(b), amount(a)) })
	return page(c, items)
}

const maxSorted = 5000

// busiest finds the circuit of each site that is nearest to its rate, by what the page Capacity says of the past day.
func (s *Server) busiest(c *call, items []*apitypes.Site) {
	if !s.figures.ready(c.ctx()) {
		return
	}
	uses, err := s.capacity().Circuits(c.ctx(), c.who.Viewer, model.Focus{Time: yesterday})
	if err != nil {
		s.figures.failed(err)
		return
	}
	best := map[string]apitypes.SiteBusy{}
	for _, u := range uses.Items {
		for _, way := range []struct {
			word apitypes.SiteBusyDirection
			apitypes.UseOneWay
		}{{"in", u.In}, {"out", u.Out}} {
			if way.P95 == nil || way.Rate == 0 {
				continue
			}
			share := *way.P95 / float64(way.Rate)
			if b, there := best[u.Site.Id]; !there || share > b.Share {
				best[u.Site.Id] = apitypes.SiteBusy{Circuit: apitypes.Ref{Kind: "circuit", Id: strconv.FormatInt(u.Circuit.Id, 10), Name: u.Circuit.Name}, Direction: way.word, Share: share}
			}
		}
	}
	for _, x := range items {
		x.Busiest = best[strconv.FormatInt(x.Id, 10)]
	}
}

// enqueue starts work of flo-worker. A job with the same key that waits is enough.
func (s *Server) enqueue(c *call, kind, name string, in any, key string) (any, error) {
	var id int64
	_, err := s.Settings.Change(c.ctx(), c.actor(), false, func(ctx context.Context, tx *settings.Tx) (err error) {
		if id, err = tx.Enqueue(ctx, kind, in, key); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{Who: c.actor(), Action: audit.Created, Kind: "job", ObjectID: strconv.FormatInt(id, 10), Name: name, After: map[string]any{"kind": kind, "input": in}})
	})
	return apitypes.JobRef{JobId: id}, err
}
