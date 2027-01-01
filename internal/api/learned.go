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
	Undirected             bool // its records do not say which direction they are of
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
		" AS NotLeaving, toBool(has(Missing, 'DIRECTION') OR max(JSONExtractBool(state, 'undirected'))) AS Undirected FROM "+query.RouterStates+" WHERE live GROUP BY router HAVING notEmpty(Missing) OR notEmpty(ArrivesToo) OR notEmpty(NotLeaving) OR Undirected", &query.Args{})
	out := map[uint32]learned{}
	for _, x := range rows {
		out[x.Router] = x
	}
	return out, err
}

// portsOf gives the interfaces of each router, in their order.
func portsOf(now *model.Settings) map[uint32][]*model.Interface {
	out := make(map[uint32][]*model.Interface, len(now.Routers))
	for i := range now.Interfaces {
		x := &now.Interfaces[i]
		out[x.Router] = append(out[x.Router], x)
	}
	return out
}

// unlike names the interfaces that a router does not measure as the settings say. ports are all of its own. The collector says it every few minutes: what
// somebody has corrected in the settings since is no fault.
func unlike(ports []*model.Interface, tooMany, missing []uint32, since time.Time) (out []fault) {
	names := func(ids []uint32, still func(*model.Interface) bool) (names []string) {
		for _, x := range ports {
			if slices.Contains(ids, x.ID) && still(x) {
				names = append(names, x.Name)
			}
		}
		return names
	}
	leaves := slices.ContainsFunc(ports, (*model.Interface).Leaving)
	if list := names(missing, func(x *model.Interface) bool { return leaves && x.Role == model.RoleHosts }); len(list) > 0 {
		out = append(out, fault{"leaving-not-metered", "It reports what arrives on " + format.Some(list, 3) + ", and nothing that leaves there. What comes in by its interfaces that are measured where traffic leaves, and goes there, counts nowhere.", "Give each LAN a monitor with output too.", since})
	}
	if list := names(tooMany, (*model.Interface).Leaving); len(list) > 0 {
		out = append(out, fault{"arrival-metered-too", "What arrives on " + format.Some(list, 3) + " is measured where it leaves, and the router also reports it as it arrives. flo leaves those records out of totals.", "Take the monitor with input off the interface, or say in flo that it is measured as traffic arrives.", since})
	}
	return out
}
