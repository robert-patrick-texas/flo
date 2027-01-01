package mockapi

import (
	"fmt"
	"maps"
	"net/url"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model/fake"
)

// things gives the lists of the stand-ins that are whole things of the API: the enterprise servers, or the lines of their list by site, the
// connections, and the proposals.
func things(operation string) (out []map[string]any) {
	switch operation {
	case "listEnterpriseServers":
		return cloned(fake.Servers())
	case "listConnections":
		return cloned(fake.Connections())
	case "listMeasuredProposals":
		return cloned(fake.Proposals())
	}
	for _, x := range fake.Servers() {
		for _, e := range x.Entries {
			i := slices.IndexFunc(out, func(line map[string]any) bool { return line["site"] == e.Site })
			if i < 0 {
				i, out = len(out), append(out, map[string]any{"site": e.Site, "servers": 0, "bytes_day": 0.0})
			}
			out[i]["servers"] = out[i]["servers"].(int) + 1 // no server has two entries at one site
			out[i]["bytes_day"] = out[i]["bytes_day"].(float64) + *x.BytesDay/float64(len(x.Entries))
		}
	}
	return out
}

// chosen says whether a server stays in the list with the filters of a request.
func chosen(server map[string]any, query url.Values) bool {
	is := func(what func(entry map[string]any) bool) bool {
		return slices.ContainsFunc(server["entries"].([]any), func(e any) bool { return what(e.(map[string]any)) })
	}
	public := is(func(e map[string]any) bool { return e["public"] != "no" })
	found, _ := server["reached"].(float64)
	switch query.Get("public") {
	case "no":
		public = !public
	case "finding":
		public = found > 0
	case "":
		public = true
	}
	at := func(field string) bool {
		id := query.Get(field)
		return id == "" || is(func(e map[string]any) bool {
			thing, _ := e[field].(map[string]any)
			return fmt.Sprint(thing["id"]) == id
		})
	}
	return public && at("site") && at("organization") && query.Get("ended") != "true" // none of them has ended
}

// beside adds to each thing of a list what the first one of the example has more.
func beside(sent, example any) any {
	list, _ := sent.([]any)
	usual, _ := example.([]any)
	for i, x := range list {
		if x, ok := x.(map[string]any); ok && len(usual) > 0 {
			whole := maps.Clone(usual[0].(map[string]any))
			maps.Copy(whole, x)
			list[i] = whole
		}
	}
	return sent
}
