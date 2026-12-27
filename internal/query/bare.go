package query

import (
	"context"
	"strings"

	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// bare gives the seconds of the minutes that have traffic and no coverage: a long transfer that came after a silence, or the minute in
// which a router was registered. A rate has their bytes, so it has their time too: else it could be higher than the busiest minute.
// key is the SQL of what they are grouped by. In the view outside no summary has minutes, so there it knows none. It writes out every
// minute, so it begins at the first flow.
func (q *Querier) bare(ctx context.Context, qu *question, r covRows, p *period, a *args, key string) (map[string][3]int64, error) {
	k, err := q.horizon(ctx)
	if err != nil || k.begin == 0 {
		return nil, err
	}
	var parts []string
	for _, d := range qu.directions() {
		from := qu.trafficOf(a, r, d)
		if from == "" {
			return nil, nil
		}
		all := "arrayJoin(range(toUInt32(" + a.number(max(p.from, k.begin)/60000*60) + "), toUInt32(" + a.number((p.to+999)/1000) + "), 60))"
		parts = append(parts, "SELECT DISTINCT "+itoa(d)+" AS side, toInt64(toUnixTimestamp(time)) AS t FROM "+from+" AND bytes > 0 AND time IN (SELECT toDateTime(m) FROM (SELECT "+all+
			" AS m) WHERE m NOT IN (SELECT toUInt32(t) FROM ("+qu.sideRows(a, r, d, p)+") WHERE share > 0))")
	}
	var side proto.ColUInt8
	var at proto.ColStr
	var long proto.ColInt64
	out := map[string][3]int64{}
	sql := "SELECT toUInt8(side) AS d, toString(" + key + ") AS k, sum(" + p.inside(a) + ") AS long FROM (SELECT *, t AS c_t FROM (" + strings.Join(parts, " UNION ALL ") + ")) GROUP BY d, k"
	err = q.ask(ctx, sql, a, proto.Results{{Name: "d", Data: &side}, {Name: "k", Data: &at}, {Name: "long", Data: &long}}, func(rows int) error {
		for i := range rows {
			s := out[at.Row(i)]
			s[side.Row(i)] = long.Row(i)
			out[strings.Clone(at.Row(i))] = s
		}
		return nil
	})
	return out, err
}

// trafficOf gives the summary by the minute that has the traffic of the rows of coverage in one direction, with its condition.
func (qu *question) trafficOf(a *args, r covRows, d model.Direction) string {
	switch {
	case qu.view == apitypes.QueryViewInterface:
		return "interface_1m WHERE direction = " + itoa(d) + " AND router IN " + a.ids(r.routers)
	case qu.view == apitypes.QueryViewOutside:
		return ""
	case r.senders(d) != nil:
		return "site_pair_1m WHERE " + in("src_site", a.ids(r.senders(d)))
	case r.sites[d].near != nil:
		return "site_pair_1m WHERE " + in("dst_site", a.ids(r.sites[d].near))
	}
	return "site_pair_1m WHERE 1"
}

// longer adds the time of such minutes to that of a rate. A direction without any coverage stays not known.
func longer(s, more [3]int64) [3]int64 {
	for d := range s {
		if s[d] > 0 {
			s[d] += more[d]
		}
	}
	return s
}
