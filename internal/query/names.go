package query

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// ref names a thing of the settings. One that the settings no longer have shows its number.
func (ix *index) ref(kind string, id uint32) apitypes.Ref {
	name, detail := ix.name(kind, id)
	return apitypes.Ref{Kind: kind, Id: itoa(id), Name: name, Detail: detail}
}

// name gives the name of a value of a field, and a short second line.
func (ix *index) name(field string, id uint32) (name, detail string) {
	switch field {
	case "site", "data_center":
		if s := ix.sites[id]; s != nil {
			return s.Code, s.Name
		}
		return fixed(id, map[uint32]string{model.SiteOutside: "Outside", model.SiteUnknown: "Not known", model.SiteNone: "Multicast or local"}, "Site"), ""
	case "gateway":
		if s := ix.sites[id]; s != nil && s.Kind == model.FieldSite {
			return s.Code, "Its own line"
		} else if s != nil {
			return s.Code, s.Name
		}
		return fixed(id, map[uint32]string{0: "Not seen"}, "Site"), ""
	case "region":
		if r := ix.regions[id]; r != nil {
			return r.Name, ""
		}
		return fixed(id, map[uint32]string{0: "No region"}, "Region"), ""
	case "label":
		if l := ix.labels[id]; l != nil {
			return l.Name, ""
		}
		return fixed(id, map[uint32]string{0: "No label"}, "Label"), ""
	case "organization":
		if o := ix.orgs[id]; o != nil {
			return o.Name, o.Code
		}
		return fixed(id, map[uint32]string{0: "No organization"}, "Organization"), ""
	case "group":
		if g := ix.groups[id]; g != nil {
			return g.Name, ""
		}
		return fixed(id, map[uint32]string{0: "Not grouped"}, "Group"), ""
	case "range":
		return ix.rangeName(id)
	case "provider":
		if p := ix.providers[id]; p != nil {
			return p.Name, ""
		}
		return fixed(id, map[uint32]string{0: "No provider"}, "Provider"), ""
	case "app", "category":
		if c := ix.categories[id]; c != nil {
			return c.Name, ""
		}
		return fixed(id, map[uint32]string{uint32(model.Unclassified): "Unclassified"}, "Application"), ""
	case "tag":
		if t := ix.tags[id]; t != nil {
			return t.Name, ""
		}
		return fixed(id, map[uint32]string{0: "No tag"}, "Tag"), ""
	case "server":
		if s := ix.server(id); s != nil {
			return s.Name, ""
		}
		return fixed(id, map[uint32]string{0: "No server"}, "Server"), ""
	}
	return ix.lineName(field, id)
}

// lineName names what belongs to a router.
func (ix *index) lineName(field string, id uint32) (name, detail string) {
	switch field {
	case "router":
		if r := ix.routers[id]; r != nil {
			return r.Name, ix.ref("site", r.Site).Name
		}
		return fixed(id, nil, "Router"), ""
	case "interface":
		if x := ix.interfaces[id]; x != nil {
			return ix.ref("router", x.Router).Name + ":" + x.Name, x.Description
		}
		return fixed(id, map[uint32]string{0: "Not known"}, "Interface"), ""
	case "circuit":
		if c := ix.circuits[id]; c != nil {
			return c.Name, c.Carrier
		}
		return fixed(id, map[uint32]string{0: "No circuit"}, "Circuit"), ""
	case "carrier":
		if id >= 1 && int(id) <= len(ix.carriers) {
			return ix.carriers[id-1], ""
		}
		return "No carrier", ""
	}
	return itoa(id), ""
}

func fixed(id uint32, names map[uint32]string, kind string) string {
	if n, ok := names[id]; ok {
		return n
	}
	return kind + " " + itoa(id)
}

func (ix *index) rangeName(id uint32) (name, detail string) {
	if r := ix.ranges[id]; r != nil {
		detail = r.Function
		if l := ix.labels[r.Label]; l != nil {
			detail = l.Name
		}
		if r.Ended != nil {
			detail = strings.TrimSpace(detail + " (ended)")
		}
		return r.Prefix.String(), detail
	}
	if p := ix.providers[id]; p != nil {
		return p.Name, ""
	}
	return fixed(id, map[uint32]string{model.RangeInternet: "Internet", model.RangeUnassigned: "Private, in no range", model.RangeNone: "Multicast or local"}, "Range"), ""
}

var weekdays = []string{"", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}

// key makes the value of a column from the text that the database gave.
func (ix *index) key(field, text string, hosts map[netip.Addr]string, as map[uint32]string) apitypes.Key {
	k := apitypes.Key{Id: text, Name: text}
	switch field {
	case "host":
		a := address(text)
		k.Id, k.Name = a.String(), a.String()
		if n := hosts[a]; n != "" {
			k.Name, k.Detail = n, a.String()
		} else if r := ix.ranges[ix.table().Find(a).Range]; r != nil && ix.sites[r.Site] != nil {
			k.Detail = ix.sites[r.Site].Code
		}
		return k
	case "conversation":
		one, other, _ := strings.Cut(text, " ")
		x, y := ix.key("host", one, hosts, as), ix.key("host", other, hosts, as)
		return apitypes.Key{Id: x.Id + " <-> " + y.Id, Name: x.Name + " <-> " + y.Name}
	case "router_app":
		if text == "" {
			k.Name = "Not named"
		}
		return k
	}
	if field == "as" {
		return asKey(numbersIn(text), as)
	}
	ix.numbered(&k, field, numbersIn(text)) // every other key is a UInt32
	return k
}

func asKey(n uint32, names map[uint32]string) apitypes.Key {
	switch {
	case n == 0:
		return apitypes.Key{Id: "0", Name: "No AS number"}
	case names[n] == "":
		return apitypes.Key{Id: itoa(n), Name: "AS" + itoa(n)}
	}
	return apitypes.Key{Id: itoa(n), Name: names[n], Detail: "AS" + itoa(n)}
}

// siteKinds are the names of site_kind, as in Admin, Places.
var siteKinds = map[string]string{"field": "Field site", "data-center": "Data center or cloud", "gateway": "Data center with Internet access", "outside": "Outside", "none": "Multicast or local"}

// numbered names a key that is a number.
func (ix *index) numbered(k *apitypes.Key, field string, n uint32) {
	switch field {
	case "site_kind", "initiator", "scope", "role":
		k.Id = wordOf(field, uint8(n)) // the database has it in 8 bits
		k.Name = cmp.Or(siteKinds[k.Id], k.Id, "Not known")
	case "class":
		k.Id = model.Class(n).String()
		k.Name = k.Id
		if n == 0 {
			k.Name = "Not known"
		}
	case "protocol":
		k.Name = protocolName(uint8(n))
	case "service":
		k.Id = serviceName(n)
		k.Name = k.Id
	case "hour":
		k.Name = time.Date(2000, 1, 1, int(n), 0, 0, 0, time.UTC).Format("15:04")
	case "weekday":
		k.Name = weekdays[min(int(n), 7)]
	case "carrier":
		k.Name, _ = ix.name(field, n)
		k.Id = k.Name
		if n == 0 {
			k.Id = ""
		}
	case "dscp":
		k.Name = dscpName(n)
	case "vrf", "port":
	default:
		k.Name, k.Detail = ix.name(field, n)
		if c := ix.categories[n]; field == "app" && c != nil {
			k.Slot = int64(c.Slot)
		}
	}
}

func address(text string) netip.Addr {
	a, _ := netip.ParseAddr(text) // the database wrote it
	return a.Unmap()
}

// namer looks up host names and AS names for the rows of one answer. A directory that does not answer costs the names
// and not the numbers. The log says so.
func (q *Querier) names(ctx context.Context, addrs []netip.Addr, numbers []uint32) (map[netip.Addr]string, map[uint32]string) {
	if q.o.Directory == nil {
		return nil, nil
	}
	var hosts map[netip.Addr]string
	var as map[uint32]string
	var noHosts, noAS error
	if len(addrs) > 0 {
		hosts, noHosts = q.o.Directory.HostNames(ctx, addrs)
	}
	if len(numbers) > 0 {
		as, noAS = q.o.Directory.ASNames(ctx, numbers)
	}
	if err := errors.Join(noHosts, noAS); err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "an answer shows addresses and AS numbers without their names", "error", err)
	}
	return hosts, as
}
