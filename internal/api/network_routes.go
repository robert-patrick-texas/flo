package api

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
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
		return page(c, slices.DeleteFunc(routers, func(r apitypes.Router) bool { return r.Health.State == "reporting" && len(r.Health.Faults) == 0 })), nil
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
			s.otherwise(c, e, in.Interfaces, string(in.Role), in.RebuildFrom, s.Now())
		}
		return e, nil
	}
	h["discoverRouters"] = func(c *call) (any, error) {
		in, err := read[apitypes.Discover](c)
		if err != nil {
			return nil, err
		}
		in.Routers = slices.Compact(slices.Sorted(slices.Values(in.Routers)))
		if len(in.Routers) == 0 {
			return nil, apitypes.Invalid("The request names no router.", "Choose one or more.")
		}
		return s.enqueue(c, "discover", in, "")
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

// fillRouters adds the health of the past day. While the flow database is away, the state is not known: never, and a fault says why.
func (s *Server) fillRouters(c *call, items []*apitypes.Router) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uint32, len(items))
	for i, r := range items {
		ids[i] = uint32(r.Id)
	}
	health, err := s.routerHealth(c.ctx(), c.who.Viewer, ids)
	if err == nil && len(health) > 0 {
		err = s.trends(c.ctx(), c.who.Viewer, health)
	}
	why := "It has sent nothing in the past day."
	if err != nil {
		s.figures.failed(err)
		health, why = nil, "What it sends is not known now: the flow database does not answer."
	}
	for _, r := range items {
		if h := health[uint32(r.Id)]; h != nil {
			r.Health = *h
			continue
		}
		r.Health = apitypes.RouterHealth{State: "never", Faults: []string{why}, Trend: []*float64{}}
		if !r.Enabled {
			r.Health.Faults = []string{}
		}
	}
	return nil
}

// fillInterfaces adds what arrived in the past day, and which part of it was counted.
func (s *Server) fillInterfaces(c *call, items []*apitypes.Interface) error {
	from, to := model.Settled(s.Now()).Add(-day), model.Settled(s.Now())
	for some := range slices.Chunk(items, 500) {
		ids, routers := make([]string, len(some)), map[uint32]bool{}
		for i, x := range some {
			ids[i] = strconv.FormatInt(x.Id, 10)
			r, _ := strconv.ParseUint(x.Router.Id, 10, 32)
			routers[uint32(r)] = true
		}
		a, err := s.Questions.Query(c.ctx(), c.who.Viewer, model.Query{View: apitypes.QueryViewInterface, Kind: apitypes.QueryKindRanking, GroupBy: []string{"interface"}, Limit: 500, Time: yesterday, Selection: []model.Term{{Field: "interface", Values: ids}}})
		var counted map[uint32]float64
		if err == nil {
			counted, err = s.countedShares(c, routers, from, to)
		}
		if err != nil { // also when an interface is so new that the settings in force do not have it
			s.figures.failed(err)
			continue
		}
		arrived := map[string]*float64{}
		for _, r := range a.Rows {
			arrived[r.Key[0].Id] = r.In
		}
		for i, x := range some {
			if x.BytesDay = arrived[ids[i]]; x.BytesDay == nil && a.Rest.Count == 0 && a.Info.Coverage.Status != "none" {
				x.BytesDay = new(0.0)
			}
			if part, ok := counted[uint32(x.Id)]; ok {
				x.CountedDay = &part
			}
		}
	}
	return nil
}

// countedShares gives for each interface which part of the bytes that arrived on it was counted.
func (s *Server) countedShares(c *call, routers map[uint32]bool, from, to time.Time) (map[uint32]float64, error) {
	a, list := &query.Args{}, []uint32{}
	for r := range routers {
		list = append(list, r)
	}
	slices.Sort(list)
	rows, err := rowsOf[struct {
		Router, Index    uint32
		Hour             int64
		Counted, Arrived float64
	}](c.ctx(), s, c.who.Viewer, `SELECT router AS Router, in_if AS Index, intDiv(toUnixTimestamp(time), 3600) * 3600 AS Hour, sumIf(bytes, mark = 1) AS Counted, sum(bytes) AS Arrived
		FROM flow WHERE time >= `+a.Moment(from)+" AND time < "+a.Moment(to)+" AND mark != 4 AND router IN "+a.Numbers(list)+" GROUP BY Router, Index, Hour", a)
	if err != nil {
		return nil, err
	}
	sums := map[uint32][2]float64{}
	for _, r := range rows {
		if x := s.Questions.InterfaceAt(r.Router, r.Index, r.Hour*1000); x != nil {
			n := sums[x.ID]
			sums[x.ID] = [2]float64{n[0] + r.Counted, n[1] + r.Arrived}
		}
	}
	out := map[uint32]float64{}
	for id, n := range sums {
		if n[1] > 0 {
			out[id] = n[0] / n[1]
		}
	}
	return out, nil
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
	return page(c, items), nil
}

const maxSorted = 5000

// busiest finds the circuit of each site that is nearest to its rate: the 95th percentile of the past day, by 15 minutes.
func (s *Server) busiest(c *call, items []*apitypes.Site) {
	now := s.Settings.Current()
	site, line := map[uint32]uint32{}, map[string]*model.Circuit{}
	for _, r := range now.Routers {
		site[r.ID] = r.Site
	}
	of := map[uint32]uint32{}
	for _, x := range now.Interfaces {
		of[x.ID] = site[x.Router]
	}
	ids := []string{}
	for i := range now.Circuits {
		x := &now.Circuits[i]
		ids = append(ids, strconv.FormatUint(uint64(x.ID), 10))
		line[ids[len(ids)-1]] = x
	}
	best := map[uint32]*apitypes.SiteBusy{}
	for some := range slices.Chunk(ids, 500) {
		a, err := s.Questions.Query(c.ctx(), c.who.Viewer, model.Query{View: apitypes.QueryViewInterface, Kind: apitypes.QueryKindSeries, Measure: apitypes.MeasureBitsPerSecond, GroupBy: []string{"circuit"}, Step: 900, Limit: 500,
			Time: yesterday, Selection: []model.Term{{Field: "circuit", Values: some}}})
		if err != nil {
			s.figures.failed(err)
			return
		}
		for _, r := range a.Rows {
			x := line[r.Key[0].Id]
			if x == nil {
				continue
			}
			for _, way := range []struct {
				word   apitypes.SiteBusyDirection
				points []*float64
				rate   uint64
			}{{"in", r.PointsIn, x.RateIn}, {"out", r.PointsOut, x.RateOut}} {
				p := percentile95(way.points)
				if p == nil || way.rate == 0 {
					continue
				}
				part := *p / float64(way.rate)
				if at := of[x.Interface]; best[at] == nil || part > best[at].Share {
					best[at] = &apitypes.SiteBusy{Circuit: s.Questions.Ref("circuit", x.ID), Direction: way.word, Share: part}
				}
			}
		}
	}
	for _, x := range items {
		if b := best[uint32(x.Id)]; b != nil {
			x.Busiest = *b
		}
	}
}

// percentile95 leaves out the points that are not known. nil: none is.
func percentile95(points []*float64) *float64 {
	var have []float64
	for _, p := range points {
		if p != nil {
			have = append(have, *p)
		}
	}
	if len(have) == 0 {
		return nil
	}
	slices.Sort(have)
	return &have[max(0, int(math.Ceil(0.95*float64(len(have))))-1)]
}

// enqueue starts work of flo-worker. A job with the same key that waits is enough.
func (s *Server) enqueue(c *call, kind string, in any, key string) (any, error) {
	var id int64
	_, err := s.Settings.Change(c.ctx(), c.actor(), false, func(ctx context.Context, tx *settings.Tx) (err error) {
		id, err = tx.Enqueue(ctx, kind, in, key)
		return err
	})
	return apitypes.JobRef{JobId: id}, err
}
