package api

import (
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

// learned is what the collector learned of a router, over all of its parts: model.RouterState has the meaning.
type learned struct {
	Router                 uint32
	Missing                []string
	ArrivesToo, NotLeaving []uint32
}

// besides leaves out one of the missing fields.
func (l learned) besides(field string) []string {
	return slices.DeleteFunc(slices.Clone(l.Missing), func(x string) bool { return x == field })
}

func (s *Server) learned(c *call) (map[uint32]learned, error) {
	all := func(field, kind string) string {
		return "arrayDistinct(arrayFlatten(groupArray(JSONExtract(state, '" + field + "', 'Array(" + kind + ")'))))"
	}
	rows, err := query.Rows[learned](c.ctx(), s.Questions, c.who.Viewer, "SELECT router AS Router, "+all("missing", "String")+" AS Missing, "+all("arrives_too", "UInt32")+" AS ArrivesToo, "+all("not_leaving", "UInt32")+
		" AS NotLeaving FROM router_state FINAL GROUP BY router HAVING notEmpty(Missing) OR notEmpty(ArrivesToo) OR notEmpty(NotLeaving)", &query.Args{})
	out := map[uint32]learned{}
	for _, x := range rows {
		out[x.Router] = x
	}
	return out, err
}

// unlike names the interfaces that a router does not measure as the settings say. The collector says it every few minutes: what somebody has
// corrected in the settings since is no fault.
func unlike(now *model.Settings, tooMany, missing []uint32, since time.Time) (out []fault) {
	names := func(ids []uint32, still func(*model.Interface) bool) (names []string) {
		for i := range now.Interfaces {
			if x := &now.Interfaces[i]; slices.Contains(ids, x.ID) && still(x) {
				names = append(names, x.Name)
			}
		}
		return names
	}
	if list := names(missing, func(x *model.Interface) bool {
		return x.Role == model.RoleHosts && slices.ContainsFunc(now.Interfaces, func(y model.Interface) bool { return y.Router == x.Router && y.Leaving() })
	}); len(list) > 0 {
		out = append(out, fault{"leaving-not-metered", "It reports what arrives on " + format.Some(list, 3) + ", and nothing that leaves there. What comes in by its interfaces that are measured where traffic leaves, and goes there, counts nowhere.", "Give each LAN a monitor with output too.", since})
	}
	if list := names(tooMany, (*model.Interface).Leaving); len(list) > 0 {
		out = append(out, fault{"arrival-metered-too", "What arrives on " + format.Some(list, 3) + " is measured where it leaves, and the router also reports it as it arrives. flo leaves those records out of totals.", "Take the monitor with input off the interface, or say in flo that it is measured as traffic arrives.", since})
	}
	return out
}
