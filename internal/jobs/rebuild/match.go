package rebuild

import (
	"net/netip"
	"slices"
	"strconv"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/category"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

// term makes the test of one part of a search, as contract/query.md says what each field means without an end.
func (w *work) term(t model.Term) (test, error) {
	bad := errInput("The search part "+t.Field+" does not go with tag-add.", "Use site, region, organization, label, provider, class, address, port, protocol, dscp, as, app, tag, router or router_app.")
	if t.Op != apitypes.TermOpIs && t.Op != apitypes.TermOpNot && t.Op != "" {
		return nil, bad
	}
	switch t.Field {
	case "address", "host":
		return addresses(t.Values)
	case "class":
		return classes(t.Values)
	case "router_app":
		return func(_ *block, _ int, r *model.Record, _, _ *ranges.End) bool { return slices.Contains(t.Values, r.App) }, nil
	}
	ids := map[uint32]bool{}
	for _, v := range t.Values {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return nil, bad
		}
		ids[uint32(n)] = true
	}
	if out := w.endTerm(t.Field, ids); out != nil {
		return out, nil
	}
	if out := recordTerm(t.Field, ids); out != nil {
		return out, nil
	}
	return nil, bad
}

// endTerm tests either end. nil: the field is none of an end.
func (w *work) endTerm(field string, ids map[uint32]bool) test {
	either := func(of func(*ranges.End) uint32) test {
		return func(_ *block, _ int, _ *model.Record, src, dst *ranges.End) bool { return ids[of(src)] || ids[of(dst)] }
	}
	switch field {
	case "site":
		return either(func(e *ranges.End) uint32 { return e.Site })
	case "label":
		return either(func(e *ranges.End) uint32 { return e.Label })
	case "provider":
		return either(func(e *ranges.End) uint32 { return e.Provider })
	case "as":
		return either(func(e *ranges.End) uint32 { return e.AS })
	case "region":
		return either(w.regions())
	case "organization":
		w.children(ids)
		return either(w.organizations())
	}
	return nil
}

// recordTerm tests a field that belongs to no end, and the ports.
func recordTerm(field string, ids map[uint32]bool) test {
	record := func(of func(*block, int, *model.Record) uint32) test {
		return func(b *block, i int, r *model.Record, _, _ *ranges.End) bool { return ids[of(b, i, r)] }
	}
	switch field {
	case "protocol":
		return record(func(_ *block, _ int, r *model.Record) uint32 { return uint32(r.Protocol) })
	case "dscp":
		return record(func(_ *block, _ int, r *model.Record) uint32 { return uint32(r.DSCP) })
	case "vrf":
		return record(func(_ *block, _ int, r *model.Record) uint32 { return r.VRF })
	case "router":
		return record(func(_ *block, _ int, r *model.Record) uint32 { return r.Router })
	case "app":
		return record(func(b *block, i int, _ *model.Record) uint32 { return uint32(b.u16("category")[i]) })
	case "port":
		return func(_ *block, _ int, r *model.Record, _, _ *ranges.End) bool {
			return category.HasPorts(r.Protocol) && (ids[uint32(r.SrcPort)] || ids[uint32(r.DstPort)])
		}
	case "tag":
		return func(b *block, i int, _ *model.Record, _, _ *ranges.End) bool {
			return slices.ContainsFunc(b.tags().Row(i), func(id uint32) bool { return ids[id] })
		}
	}
	return nil
}

func addresses(values []string) (test, error) {
	var list []netip.Prefix
	for _, v := range values {
		p, err := netip.ParsePrefix(v)
		if a, one := netip.ParseAddr(v); one == nil {
			p, err = a.Unmap().Prefix(a.Unmap().BitLen())
		}
		if err != nil {
			return nil, errInput("A host name can lead to another address later, so tag-add does not take one.", "Give the address.")
		}
		list = append(list, p)
	}
	return func(_ *block, _ int, r *model.Record, _, _ *ranges.End) bool {
		return slices.ContainsFunc(list, func(p netip.Prefix) bool { return p.Contains(r.Src) || p.Contains(r.Dst) })
	}, nil
}

func classes(values []string) (test, error) {
	var any model.Class
	for _, v := range values {
		var c model.Class
		if err := c.UnmarshalText([]byte(v)); err != nil {
			return nil, err
		}
		any |= c
	}
	return func(_ *block, _ int, _ *model.Record, src, dst *ranges.End) bool {
		return (src.Class|dst.Class)&any != 0
	}, nil
}

func (w *work) regions() func(*ranges.End) uint32 {
	of := map[uint32]uint32{}
	for _, s := range w.settings.Sites {
		of[s.ID] = s.Region
	}
	return func(e *ranges.End) uint32 { return of[e.Site] }
}

func (w *work) organizations() func(*ranges.End) uint32 {
	of := map[uint32]uint32{}
	for _, r := range w.settings.Ranges {
		of[r.Number] = r.Organization
	}
	return func(e *ranges.End) uint32 { return of[e.Range] }
}

// children adds the organizations inside those of a set.
func (w *work) children(ids map[uint32]bool) {
	for more := true; more; {
		more = false
		for _, o := range w.settings.Organizations {
			if o.Parent != 0 && ids[o.Parent] && !ids[o.ID] {
				ids[o.ID], more = true, true
			}
		}
	}
}
