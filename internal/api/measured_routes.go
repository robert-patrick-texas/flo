package api

import (
	"context"
	"strconv"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

func init() { add((*Server).measuredRoutes) }

const (
	recordsToPropose = 100     // of one interface in the past hour. With fewer, flo waits
	maxMetered       = 200_000 // pairs of a router and an index: more than any network has
)

// measuredRoutes propose where the traffic of an interface is measured (docs/DECISIONS.md, D-78).
func (s *Server) measuredRoutes() handlers {
	return handlers{
		"listMeasuredProposals": func(c *call) (any, error) {
			learned, err := s.learned(c)
			if err != nil {
				return nil, err
			}
			m, err := s.metered(c.ctx(), c.who.Viewer, uint32(c.number("router")))
			if err != nil {
				return nil, err
			}
			items, err := s.proposals(c.ctx(), m, learned)
			return &listOf[apitypes.MeasuredProposal]{Items: items, Total: int64(len(items))}, err
		},
		"setMeasured": func(c *call) (any, error) {
			in, err := read[apitypes.MeasuredChange](c)
			if err != nil {
				return nil, err
			}
			var from time.Time
			if in.Rebuild && !in.Dismiss {
				from = s.Now().Add(-time.Duration(s.Config().Int("retention.flow_days")) * day)
			}
			p, err := s.Settings.SetMeasured(c.ctx(), c.actor(), in, from, c.dry())
			if err != nil {
				return nil, err
			}
			e := c.effect(p)
			if c.dry() && !from.IsZero() {
				s.otherwise(c, e, apitypes.RoleChange{Interfaces: in.Interfaces, Measured: in.Measured, RebuildFrom: from}, s.Now())
			}
			return e, nil
		},
	}
}

// metered says how a router made its flow records of the past hour: what came in by each interface, as it arrived or as it left.
type metered struct {
	on   map[uint32]*meteredBy // by the ID of the interface
	busy map[uint32]bool       // the routers with a record
	bare map[uint32]int        // of a router: the interfaces with traffic and without a role, also those that flo does not know
	deaf map[uint32]bool       // the routers that report nothing as it arrives on a LAN, or from a cloud, with traffic
}

type meteredBy struct{ Arriving, Leaving int64 }

// metered reads the records of one router, or of all with 0.
func (s *Server) metered(ctx context.Context, v model.Viewer, router uint32) (*metered, error) {
	a, to := &query.Args{}, model.Settled(s.Now()) // as the other checks. And equal questions within a minute are asked once
	from := to.Add(-time.Hour)
	where := "time >= " + a.Moment(from) + " AND time < " + a.Moment(to) + " AND in_if != 0"
	if router != 0 {
		where += " AND router = " + a.Number(int64(router))
	}
	rows, err := query.Rows[struct {
		Router, Index     uint32
		Arriving, Leaving int64
	}](ctx, s.Questions, v, "SELECT router AS Router, in_if AS Index, toInt64(countIf(leaving = 0)) AS Arriving, toInt64(countIf(leaving != 0)) AS Leaving FROM flow WHERE "+where+" GROUP BY router, in_if LIMIT "+a.Number(maxMetered), a)
	if err != nil {
		return nil, err
	}
	now := s.Settings.Current()
	of := holders(now, from, to)
	m := &metered{map[uint32]*meteredBy{}, map[uint32]bool{}, map[uint32]int{}, map[uint32]bool{}}
	for _, r := range rows {
		m.busy[r.Router] = true
		x, there := of[port{r.Router, r.Index}]
		switch {
		case !there:
			m.bare[r.Router]++
		case x == nil: // two interfaces had the index in this hour, so nobody knows whose records these are
		case m.on[x.ID] == nil:
			m.on[x.ID] = &meteredBy{r.Arriving, r.Leaving}
		default: // it had two indexes
			m.on[x.ID].Arriving += r.Arriving
			m.on[x.ID].Leaving += r.Leaving
		}
	}
	for i := range now.Interfaces {
		x := &now.Interfaces[i]
		switch by := m.on[x.ID]; {
		case by == nil:
		case x.Role == model.RoleNotSet:
			m.bare[x.Router]++
		case (x.Role == model.RoleHosts || x.Role == model.RoleCloud && !x.Leaving()) && by.Arriving == 0:
			m.deaf[x.Router] = true
		}
	}
	return m, nil
}

// port is an interface as a router names it in its records.
type port struct{ router, index uint32 }

// holders gives the interface that had each index in a period. nil: there were several.
func holders(now *model.Settings, from, to time.Time) map[port]*model.Interface {
	out := map[port]*model.Interface{}
	for i := range now.Interfaces {
		x := &now.Interfaces[i]
		for _, p := range x.Indexes {
			if !p.From.Before(to) || p.To != nil && !p.To.After(from) {
				continue
			}
			at := port{x.Router, p.Index}
			if had, there := out[at]; there && had != x {
				out[at] = nil
			} else {
				out[at] = x
			}
		}
	}
	return out
}

// proposal says how an interface should be measured by what its router does, and why. "": flo proposes nothing. undirected: the records of the
// router do not say their direction, so each one looks like one of an arrival.
func proposal(x *model.Interface, m *meteredBy, undirected bool) (how apitypes.Measured, why string) {
	switch {
	case x.Role == model.RoleNotSet || x.Role == model.RoleUnused || x.Role == model.RoleHosts: // the first two count in no total either way. A LAN is measured as traffic arrives
	case !x.Leaving() && x.Role != model.RoleCloud && m.Arriving == 0 && m.Leaving >= recordsToPropose: // a cloud interface neither: settings.warnLeaving says why
		return model.MeasuredLeaving, "The router reports this traffic only as it leaves. So nothing of it counts yet."
	case x.Leaving() && m.Leaving == 0 && m.Arriving >= recordsToPropose && !undirected:
		return "arriving", "The router reports this traffic only as it arrives. So nothing of it counts now."
	}
	return "", ""
}

// proposals gives those that are open, by router and interface.
func (s *Server) proposals(ctx context.Context, m *metered, learned map[uint32]learned) ([]apitypes.MeasuredProposal, error) {
	now := s.Settings.Current()
	site := map[uint32]uint32{} // of each router that is there
	for _, r := range now.Routers {
		if !r.Retired {
			site[r.ID] = r.Site
		}
	}
	open, ids := map[uint32]apitypes.MeasuredProposal{}, []uint32{}
	for i := range now.Interfaces {
		x := &now.Interfaces[i]
		by := m.on[x.ID]
		if by == nil || site[x.Router] == 0 {
			continue
		}
		if how, why := proposal(x, by, learned[x.Router].Undirected); how != "" {
			measured := apitypes.Measured("arriving")
			if x.Leaving() {
				measured = model.MeasuredLeaving
			}
			open[x.ID] = apitypes.MeasuredProposal{Interface: apitypes.Ref{Kind: "interface", Id: strconv.FormatUint(uint64(x.ID), 10), Name: x.Name}, Router: s.Questions.Ref("router", x.Router), Site: s.Questions.Ref("site", site[x.Router]), Role: apitypes.InterfaceRole(x.Role.String()),
				Measured: measured, Propose: how, Arriving: by.Arriving, Leaving: by.Leaving, Why: why}
			ids = append(ids, x.ID)
		}
	}
	out := []apitypes.MeasuredProposal{}
	if len(ids) == 0 {
		return out, nil
	}
	asked, err := s.Settings.Asked(ctx, ids)
	for _, x := range asked {
		if p := open[x.ID]; string(p.Propose) != x.Refused {
			out = append(out, p)
		}
	}
	return out, err
}
