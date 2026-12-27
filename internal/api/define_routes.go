package api

import (
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

func init() { add((*Server).defineRoutes) }

func (s *Server) defineRoutes() handlers {
	st, h := s.Settings, handlers{}
	crud(h, "Label", "Labels", st.Labels, kind[apitypes.Label]{fill: func(c *call, items []*apitypes.Label) error {
		day, _ := s.amounts(c.ctx(), c.who.Viewer, "label")
		for _, x := range items {
			x.BytesDay = known(day, x.Id)
		}
		return nil
	}})
	crud(h, "Group", "Groups", st.Groups, kind[apitypes.Group]{fill: func(c *call, items []*apitypes.Group) error {
		ids := make([]int64, len(items))
		for i, x := range items {
			ids[i] = x.Id
		}
		shares := s.groupShares(c.ctx(), c.who.Viewer, ids)
		for _, x := range items {
			x.ShareDay = shares[uint32(x.Id)]
		}
		return nil
	}})
	crud(h, "Category", "Categories", st.Categories, kind[apitypes.Category]{fill: func(c *call, items []*apitypes.Category) error {
		shares := s.categoryShares(c.ctx(), c.who.Viewer)
		for _, x := range items {
			x.ShareDay = known(shares, x.Id)
		}
		return nil
	}})
	crud(h, "Tag", "Tags", st.Tags, kind[apitypes.Tag]{fill: func(c *call, items []*apitypes.Tag) error {
		flows := s.taggedFlows(c.ctx(), c.who.Viewer)
		for _, x := range items {
			if n, ok := flows[uint32(x.Id)]; ok {
				x.FlowsDay = &n
			}
		}
		return nil
	}})
	crud(h, "Organization", "Organizations", st.Organizations, kind[apitypes.Organization]{fill: func(c *call, items []*apitypes.Organization) error {
		day, p := s.amounts(c.ctx(), c.who.Viewer, "organization")
		for _, x := range items {
			if x.BytesDay = known(day, x.Id); p != nil {
				x.ShareDay = share(x.BytesDay, p.total)
			}
		}
		return nil
	}})
	crud(h, "Provider", "Providers", st.Providers, kind[apitypes.Provider]{skip: "get create delete", fill: func(c *call, items []*apitypes.Provider) error {
		day, _ := s.amounts(c.ctx(), c.who.Viewer, "provider")
		for _, x := range items {
			x.BytesDay = known(day, x.Number)
		}
		return nil
	}})
	s.definitionActions(h)
	return h
}

// definitionActions are the routes beside the usual five of each kind.
func (s *Server) definitionActions(h handlers) {
	st := s.Settings
	h["resetCategory"] = func(c *call) (any, error) {
		out, _, err := st.ResetCategory(c.ctx(), c.actor(), c.id())
		return out, err
	}
	h["orderCategories"] = func(c *call) (any, error) {
		in, err := read[apitypes.Order](c)
		if err != nil {
			return nil, err
		}
		return c.changed(st.OrderCategories(c.ctx(), c.actor(), in.Ids, c.dry()))
	}
	h["assignRanges"] = func(c *call) (any, error) {
		in, err := read[apitypes.Assign](c)
		if err != nil {
			return nil, err
		}
		return c.changed(st.Assign(c.ctx(), c.actor(), in, c.dry()))
	}
	h["listHistory"] = func(c *call) (any, error) {
		items, err := st.History(c.ctx(), c.actor(), c.r.PathValue("kind"), c.id())
		return &listOf[apitypes.Saved]{Items: orEmpty(items), Total: int64(len(items))}, err
	}
	h["createRebuild"] = s.createRebuild
}

// changed answers a change that has only its effect to tell, done or tried.
func (c *call) changed(p *settings.Preview, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return c.effect(p), nil
}

func orEmpty[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}
