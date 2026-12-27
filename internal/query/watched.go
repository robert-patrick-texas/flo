package query

import (
	"context"
	"net/netip"
	"strconv"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Watched names the watched and threat ranges that a question is about, for the audit: a range, a class or a group. None for a
// reader, who is not told of them.
func (q *Querier) Watched(ctx context.Context, v model.Viewer, f apitypes.Focus) (out []string) {
	if !v.Role.Allows(model.Operator) {
		return nil
	}
	ix, terms := q.current(), f.Selection
	if f.Search != "" {
		if p, err := q.Parse(ctx, v, f.Search); err == nil {
			terms = append(p.Terms, terms...)
		}
	}
	for _, t := range terms {
		_, field, _ := model.FindField(t.Field)
		for _, value := range t.Values {
			n, _ := strconv.ParseUint(value, 10, 32) // 0 is no range and no group
			r := ix.ranges[uint32(n)]
			switch field.Name {
			case "class":
				if value == "threat" || value == "watched" {
					out = append(out, "the class "+value)
				}
				continue
			case "group":
				if g := ix.groups[uint32(n)]; g != nil && ix.restricted(g, 0) {
					out = append(out, "the group "+g.Name)
				}
				continue
			case "host", "address":
				p, err := netip.ParsePrefix(value)
				a := p.Addr()
				if err != nil {
					a, _ = netip.ParseAddr(value) // a name of a host has no range here: its flows do
				}
				r = ix.ranges[ix.table().Find(a.Unmap()).Range]
			case "range":
			default:
				continue
			}
			if r != nil && r.Class.Restricted() {
				out = append(out, r.Prefix.String())
			}
		}
	}
	return out
}

// Shown names in the same way what the rows of an answer are about.
func (q *Querier) Shown(ctx context.Context, v model.Viewer, a *model.Answer) []string {
	var f apitypes.Focus
	for i, column := range a.Columns {
		t := model.Term{Field: column}
		for _, r := range a.Rows {
			t.Values = append(t.Values, r.Key[i].Id)
		}
		f.Selection = append(f.Selection, t)
	}
	return q.Watched(ctx, v, f)
}
