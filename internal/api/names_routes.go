package api

import (
	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

func init() { add((*Server).nameRoutes) }

// nameRoutes answers for the names of hosts. The list has the looked-up ones too, and only a given one can change.
func (s *Server) nameRoutes() handlers {
	h := handlers{"clearHostNames": func(c *call) (any, error) {
		in, err := read[apitypes.HostNameClearing](c)
		if err != nil {
			return nil, err
		}
		return s.Settings.ClearHostNames(c.ctx(), c.actor(), in, c.dry())
	}}
	crud(h, "HostName", "HostNames", s.Settings.GivenNames, kind[apitypes.HostName]{skip: "get", list: func(c *call) (*listOf[apitypes.HostName], error) {
		return listKind(c, s.Settings.Names, kind[apitypes.HostName]{}, filterOf(c, flags("given")))
	}})
	return h
}
