package mockapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Example makes a value of a schema from the examples of its fields. A field that need not be there and
// has no example is left out.
func Example(ref *openapi3.SchemaRef) any {
	s := ref.Value
	switch {
	case s.Example != nil:
		return clone(s.Example)
	case len(s.AllOf) > 0:
		out := map[string]any{}
		for _, part := range s.AllOf {
			v := Example(part)
			fields, ok := v.(map[string]any)
			if !ok {
				return v
			}
			maps.Copy(out, fields)
		}
		return out
	case len(s.Enum) > 0:
		return s.Enum[0]
	case s.Nullable && !s.Type.Is("array"):
		return nil
	}
	switch {
	case s.Type.Is("array"):
		return []any{Example(s.Items)}
	case s.Type.Is("integer"), s.Type.Is("number"):
		return max(0, model.OrZero(s.Min))
	case s.Type.Is("boolean"):
		return false
	case s.Type.Is("string"):
		if s.Format == "date-time" {
			return Now.Format(time.RFC3339)
		}
		return ""
	}
	out := map[string]any{}
	for name, field := range s.Properties {
		if slices.Contains(s.Required, name) || hasExample(field) {
			out[name] = Example(field)
		}
	}
	return out
}

func hasExample(ref *openapi3.SchemaRef) bool {
	return ref.Value.Example != nil
}

func clone(v any) any {
	data := new(bytes.Buffer)
	if err := apitypes.Write(data, v); err != nil {
		return v
	}
	var out any
	_ = json.Unmarshal(data.Bytes(), &out) // it was JSON a line above
	return out
}

// list fills a page of a list: with the made-up network where it has such things, else with the example.
func (m *mock) list(page map[string]any, operation string, r *http.Request, s scene) map[string]any {
	items := page["items"].([]any)
	if s.state == "empty" {
		items = []any{}
	} else if rows := m.rows(operation); rows != nil {
		first := items[0].(map[string]any)
		items = items[:0]
		for _, row := range rows {
			thing := maps.Clone(first)
			maps.Copy(thing, row)
			items = append(items, thing)
		}
	}
	query := r.URL.Query()
	if operation == "listEnterpriseServers" {
		items = slices.DeleteFunc(items, func(v any) bool { return !chosen(v.(map[string]any), query) })
	}
	if find := strings.ToLower(query.Get("find")); find != "" {
		items = slices.DeleteFunc(items, func(v any) bool {
			text, _ := json.Marshal(v)
			return !strings.Contains(strings.ToLower(string(text)), find)
		})
	}
	delete(page, "next")
	total := len(items)
	from, _ := strconv.Atoi(query.Get("cursor")) // no cursor: from the start
	limit, _ := strconv.Atoi(query.Get("limit"))
	if limit == 0 {
		limit = 200
	}
	from = min(from, total)
	if from+limit < total {
		page["next"] = strconv.Itoa(from + limit)
	}
	page["items"] = items[from:min(from+limit, total)]
	if page["total"] != nil {
		page["total"] = total
	}
	return page
}

// find gives the thing of the network with this ID, or the example.
func (m *mock) find(list, id string, example map[string]any) map[string]any {
	for _, row := range m.rows(list) {
		if fmt.Sprint(row["id"]) == id {
			maps.Copy(example, row)
		}
	}
	return example
}

func ref(kind string, id uint32, name string) map[string]any {
	return map[string]any{"kind": kind, "id": strconv.Itoa(int(id)), "name": name}
}

// rows gives the fields of each thing of the made-up network that differ from the example.
func (m *mock) rows(operation string) []map[string]any {
	n := m.net
	siteOf := func(id uint32) map[string]any { return ref("site", id, n.Sites[id-n.Sites[0].ID].Code) }
	routerOf := func(id uint32) model.Router { return n.Routers[id-n.Routers[0].ID] }
	var out []map[string]any
	add := func(row map[string]any) { out = append(out, row) }
	switch operation {
	case "listRegions":
		for _, x := range n.Regions {
			add(map[string]any{"id": x.ID, "name": x.Name, "code": strings.ToLower(x.Name)})
		}
	case "listSites":
		for i, x := range n.Sites {
			// A grid over the lower 48 states: no site stands where a real one is.
			add(map[string]any{"id": x.ID, "code": x.Code, "name": x.Name, "kind": x.Kind.String(), "region_id": x.Region, "region": ref("region", x.Region, n.Regions[x.Region-n.Regions[0].ID].Name),
				"latitude": 31 + float64(i*7%17), "longitude": -118 + float64(i*11%46)})
		}
	case "listRouters":
		for _, x := range n.Routers {
			add(map[string]any{"id": x.ID, "name": x.Name, "address": x.Address.String(), "site_id": x.Site, "site": siteOf(x.Site)})
		}
	case "listInterfaces":
		for _, x := range n.Interfaces {
			router := routerOf(x.Router)
			add(map[string]any{"id": x.ID, "name": x.Name, "description": x.Description, "role": x.Role.String(), "index": x.Indexes[0].Index, "router": ref("router", x.Router, router.Name), "site": siteOf(router.Site)})
		}
	case "listCircuits":
		for i, x := range n.Circuits {
			router := n.Routers[i]
			add(map[string]any{"id": x.ID, "name": x.Name, "carrier": x.Carrier, "interface_id": x.Interface, "rate_in": x.RateIn, "rate_out": x.RateOut, "router": ref("router", router.ID, router.Name), "site": siteOf(router.Site)})
		}
	case "listCategories":
		for i, x := range n.Categories {
			add(map[string]any{"id": x.ID, "name": x.Name, "slug": x.Slug, "slot": x.Slot, "place": i + 1})
		}
	case "listGroups":
		for _, x := range n.Groups {
			add(map[string]any{"id": x.ID, "name": x.Name, "slug": x.Slug, "rest": x.Rest, "builtin": true})
		}
	case "listOrganizations":
		for _, x := range n.Organizations {
			row := map[string]any{"id": x.ID, "code": x.Code, "name": x.Name, "parent_id": nil}
			if x.Parent != 0 {
				row["parent_id"] = x.Parent
			}
			add(row)
		}
	case "listDashboards", "listTemplates":
		return m.dashboards(operation)
	case "listEnterpriseServers", "listServerSites", "listConnections", "listMeasuredProposals":
		return things(operation)
	case "listLabels":
		for _, x := range n.Labels {
			add(map[string]any{"id": x.ID, "name": x.Name, "slug": x.Slug})
		}
	}
	return out
}

func cloned[T any](list []T) (out []map[string]any) {
	for _, x := range list {
		out = append(out, clone(x).(map[string]any))
	}
	return out
}

func (m *mock) dashboards(operation string) []map[string]any {
	var out []map[string]any
	if operation == "listTemplates" {
		return cloned(m.boards.Templates)
	}
	for i, x := range m.boards.BuiltIn {
		out = append(out, map[string]any{"id": 100 + i, "name": x.Name, "shared": true, "builtin": true, "key": x.Key, "owner": "flo", "mine": false, "content": clone(x.Content)})
	}
	return out
}
