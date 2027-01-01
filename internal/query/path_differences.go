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

// pairSteps is into how many steps a period is cut to see what a silent router can have missed. Each pair of sites has them, so they are few.
const pairSteps = 60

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
		if out.Items, err = q.differing(ctx, qu, p, sorted(all), blind); err != nil {
			return err
		}
		if len(out.Items) > maxDifferences {
			out.Items = out.Items[:maxDifferences]
			p.cov.note("There are more than these " + itoa(maxDifferences) + " pairs of sites. Select a site to see its own.")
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

// differing compares the routers of the two directions of each pair of sites, by the rule of path.Differ in SQL. An address without a
// known site belongs to no pair.
func (q *Querier) differing(ctx context.Context, qu *question, p *period, routers, blind []uint32) ([]apitypes.PathDifference, error) {
	if p.from >= p.to {
		return []apitypes.PathDifference{}, nil
	}
	p = p.filled()
	a, c := &args{}, cut(p, 0, 0, pairSteps, qu.zone)
	from := qu.passed(a, p, shape{cells: c, more: []string{"src_site", "dst_site", "mark"}}, true)
	nowhere := a.ids([]uint32{model.SiteUnknown, model.SiteNone})
	each := "SELECT least(src_site, dst_site) AS one, greatest(src_site, dst_site) AS two, src_site = one AS there, c, router, sum(b) AS seen, sumIf(b, mark = " + itoa(model.Counted) + ") AS counted FROM " + from +
		" AND src_site != dst_site AND src_site NOT IN " + nowhere + " AND dst_site NOT IN " + nowhere + " GROUP BY one, two, there, c, router HAVING seen > 0"
	step := "SELECT one, two, there, c, sum(counted) AS part, groupArray(router) AS ids, groupArray(seen) AS amounts, max(seen) AS top FROM (" + each + ") GROUP BY one, two, there, c"
	quiet := "SELECT c, groupArray(router) AS quiet FROM (" + q.doubts(a, routers, blind, p, c) + ") GROUP BY c"
	// saw and hid are routers with their bytes: what each one saw, and the most that can have passed it unseen.
	way := "SELECT one, two, there, sum(part) AS whole, sumMap(ids, amounts) AS saw, sumMap(quiet, arrayMap(x -> top, quiet)) AS hid" +
		" FROM (" + step + ") AS s LEFT JOIN (" + quiet + ") AS q USING c GROUP BY one, two, there"
	pair := "SELECT one, two, sum(whole) AS bytes_all, anyIf(saw, there) AS saw_there, anyIf(hid, there) AS hid_there, anyIf(saw, NOT there) AS saw_back, anyIf(hid, NOT there) AS hid_back FROM (" + way +
		") GROUP BY one, two HAVING notEmpty(saw_there.1) AND notEmpty(saw_back.1)"
	of := func(way string) string { return "arraySum((i, m) -> if(i = x, m, 0), " + way + ".1, " + way + ".2)" }
	only := func(one, other string) string {
		return "arrayExists((x, n) -> n * " + itoa(path.Main) + " >= arrayMax(saw_" + one + ".2) AND (" + of("saw_"+other) + " + " + of("hid_"+other) + ") * " + itoa(path.Main) + " < least(n, arrayMax(saw_" + other + ".2)), saw_" + one + ".1, saw_" + one + ".2)"
	}
	on := func(way string) string {
		return "arrayFilter((x, n) -> n * " + itoa(path.Main) + " >= arrayMax(saw_" + way + ".2), saw_" + way + ".1, saw_" + way + ".2)"
	}
	// little are the routers of the other way that this one passed too.
	little := func(way, mine, other string) string {
		return "arrayFilter(x -> has(" + other + ", x) AND NOT has(" + mine + ", x), saw_" + way + ".1)"
	}
	sql := "SELECT one, two, bytes_all, " + on("there") + " AS onward, " + on("back") + " AS back, " + little("there", "onward", "back") + " AS onward_little, " + little("back", "back", "onward") + " AS back_little FROM (" + pair + ") WHERE " + only("there", "back") + " OR " + only("back", "there") + " ORDER BY bytes_all DESC, one, two LIMIT " + itoa(maxDifferences+1)
	sql = "SELECT one, two, bytes_all, onward, back, onward_little, back_little FROM (" + sql + ") ORDER BY bytes_all DESC, one, two"
	var one, two proto.ColUInt32
	var bytes proto.ColUInt64
	var lists [4]*proto.ColArr[uint32] // onward, back, and the little of each
	for i := range lists {
		lists[i] = new(proto.ColUInt32).Array()
	}
	out := []apitypes.PathDifference{}
	err := q.ask(ctx, sql, a, proto.Results{{Name: "one", Data: &one}, {Name: "two", Data: &two}, {Name: "bytes_all", Data: &bytes}, {Name: "onward", Data: lists[0]}, {Name: "back", Data: lists[1]}, {Name: "onward_little", Data: lists[2]}, {Name: "back_little", Data: lists[3]}}, func(count int) error {
		for i := range count {
			near, far, there, home := one.Row(i), two.Row(i), 0, 1
			if qu.nearer(far, near) {
				near, far, there, home = far, near, home, there
			}
			out = append(out, apitypes.PathDifference{Near: qu.ix.ref("site", near), Far: qu.ix.ref("site", far), Bytes: float64(bytes.Row(i)),
				Out: qu.ix.bySite(lists[there].Row(i), near, far), In: qu.ix.bySite(lists[home].Row(i), far, near),
				OutLittle: qu.ix.bySite(lists[there+2].Row(i), near, far), InLittle: qu.ix.bySite(lists[home+2].Row(i), far, near)})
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
	return ix.routersBy(place, routers)
}
