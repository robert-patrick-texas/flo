package query

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/insight/path"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// maxDifferences is how many pairs of sites an answer has: contract/openapi/path.yaml.
const maxDifferences = 200

// PathDifferences gives the pairs of sites whose two directions took different routers, by the rule of path.Differ.
func (q *Querier) PathDifferences(ctx context.Context, v model.Viewer, in model.Focus) (*apitypes.PathDifferences, error) {
	begin := time.Now()
	if in.Direction != "" && in.Direction != apitypes.FocusDirectionBoth {
		return nil, apitypes.Invalid("Two directions are compared here.", "Leave direction out.")
	}
	qu, p, err := q.passage(ctx, v, in.Selection, in.Search, in.Time)
	if err != nil {
		return nil, err
	}
	out := &apitypes.PathDifferences{Items: []apitypes.PathDifference{}}
	err = q.gated(ctx, v, 0, func(ctx context.Context) error {
		k, err := q.passing(ctx, qu, p)
		if err != nil {
			return err
		}
		all := map[uint32]bool{}
		for i := range qu.ix.s.Routers {
			if r := &qu.ix.s.Routers[i]; !r.Retired {
				all[r.ID] = true
			}
		}
		seen := q.routersOf(qu, all)
		if err := q.cover(ctx, seen, p); err != nil {
			return err
		}
		blind, err := q.blind(ctx, seen, p)
		if err != nil {
			return err
		}
		if out.Items, err = q.differing(ctx, qu, p, blind); err != nil {
			return err
		}
		if len(out.Items) > maxDifferences {
			out.Items = out.Items[:maxDifferences]
			p.cov.out.Notes = append(slices.Clone(p.cov.out.Notes), "There are more than these "+itoa(maxDifferences)+" pairs of sites. Select a site to see its own.")
		}
		out.Info = q.info(qu.ix, p, k)
		return nil
	})
	if err != nil {
		return nil, err
	}
	out.Info.TookMs = time.Since(begin).Milliseconds()
	return out, nil
}

// differing compares the routers of the two directions of each pair of sites. An address without a known site belongs to no pair.
func (q *Querier) differing(ctx context.Context, qu *question, p *period, blind []uint32) ([]apitypes.PathDifference, error) {
	if p.from >= p.to {
		return []apitypes.PathDifference{}, nil
	}
	a := &args{}
	from := qu.passed(a, p, shape{more: []string{"src_site", "dst_site", "mark"}}, true)
	nowhere := a.ids([]uint32{model.SiteUnknown, model.SiteNone})
	each := "SELECT least(src_site, dst_site) AS one, greatest(src_site, dst_site) AS two, src_site = one AS there, router, sum(b) AS seen, sumIf(b, mark = " + itoa(model.Counted) + ") AS counted FROM " + from +
		" AND src_site != dst_site AND src_site NOT IN " + nowhere + " AND dst_site NOT IN " + nowhere + " GROUP BY one, two, there, router HAVING seen > 0"
	carried := func(way string) string {
		return "arraySort(arrayMap(x -> x.1, arrayFilter(x -> x.2 >= intDiv(arrayMax(x -> x.2, " + way + "), " + itoa(path.Part) + "), " + way + ")))"
	}
	known := func(way string) string { return "arrayFilter(x -> NOT has(" + a.ids(blind) + ", x), " + way + ")" }
	sql := "SELECT one, two, sum(counted) AS bytes_all, " + carried("groupArrayIf((router, seen), there)") + " AS onward, " + carried("groupArrayIf((router, seen), NOT there)") + " AS back FROM (" + each +
		") GROUP BY one, two HAVING notEmpty(onward) AND notEmpty(back) AND " + known("onward") + " != " + known("back") + " ORDER BY bytes_all DESC, one, two LIMIT " + itoa(maxDifferences+1)
	var one, two proto.ColUInt32
	var bytes proto.ColUInt64
	onward, back := new(proto.ColUInt32).Array(), new(proto.ColUInt32).Array()
	out := []apitypes.PathDifference{}
	err := q.ask(ctx, sql, a, proto.Results{{Name: "one", Data: &one}, {Name: "two", Data: &two}, {Name: "bytes_all", Data: &bytes}, {Name: "onward", Data: onward}, {Name: "back", Data: back}}, func(count int) error {
		for i := range count {
			near, far, there, home := one.Row(i), two.Row(i), onward.Row(i), back.Row(i)
			if qu.nearer(far, near) {
				near, far, there, home = far, near, home, there
			}
			out = append(out, apitypes.PathDifference{Near: qu.ix.ref("site", near), Far: qu.ix.ref("site", far), Out: qu.ix.bySite(there, near, far), In: qu.ix.bySite(home, far, near), Bytes: float64(bytes.Row(i))})
		}
		return nil
	})
	return out, err
}

// nearer says whether a site stands before another one as the near end: the selected one, then a field site, then by name.
func (qu *question) nearer(a, b uint32) bool {
	chosen := qu.sitesOf("near")
	rank := func(id uint32) int {
		switch {
		case slices.Contains(chosen, id):
			return 0
		case id < model.FirstNumber:
			return 3
		case slices.Contains(qu.ix.centers, id):
			return 2
		}
		return 1
	}
	return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(qu.ix.ref("site", a).Name, qu.ix.ref("site", b).Name)) < 0
}

// bySite names the routers between two sites: those of the site that sends, then the others, then those of the other site.
func (ix *index) bySite(routers []uint32, from, to uint32) []apitypes.Ref {
	place := func(id uint32) int {
		switch ix.siteOfRouter(id) {
		case from:
			return 0
		case to:
			return 2
		}
		return 1
	}
	routers = slices.Clone(routers)
	slices.SortStableFunc(routers, func(a, b uint32) int { return cmp.Compare(place(a), place(b)) })
	return ix.refs("router", routers[:min(len(routers), path.MaxHops)])
}
