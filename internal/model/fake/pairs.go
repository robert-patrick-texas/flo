package fake

import (
	"cmp"
	"context"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// HostPairs are the pairs of one host: the one that the selection names, or the busiest one. One of the others lies in a threat range: a read-only
// account sees the range around it. Nobody knows who began with the last one, so the lower address stands first there.
func (q Querier) HostPairs(ctx context.Context, v model.Viewer, in apitypes.HostPairsQuery) (*apitypes.HostPairs, error) {
	if err := q.check(ctx, v, model.Question{View: apitypes.QueryViewCounted, Terms: in.Selection}, in.Search); err != nil {
		return nil, err
	}
	info, err := q.info(in.Time, model.Settled(q.Clock.Now()))
	if err != nil {
		return nil, err
	}
	info.Resolution = apitypes.InfoResolutionHour
	var named []string // the near host, and then those that the pairs are held to
	for _, t := range in.Selection {
		if _, f, _ := model.FindField(t.Field); f.Name == "host" {
			named = append(named, t.Values...)
		}
	}
	rows := q.pairsOf(named, v.Role.Allows(model.Operator))
	if len(named) > 1 {
		rows = slices.DeleteFunc(rows, func(p apitypes.HostPair) bool {
			return !slices.Contains(named[1:], p.Server.Id) && !slices.Contains(named[1:], p.Client.Id)
		})
	}
	sortPairs(rows, cmp.Or(string(in.Order), "-bytes"), named)
	out := &apitypes.HostPairs{Items: rows, Total: int64(len(rows)), Info: info}
	from, _ := strconv.Atoi(in.Cursor) // no cursor: from the start
	from = min(max(from, 0), len(rows))
	to := min(from+int(cmp.Or(in.Limit, 100)), len(rows))
	if out.Items = rows[from:to]; to < len(rows) {
		out.Next = strconv.Itoa(to)
	}
	return out, nil
}

func (q Querier) pairsOf(named []string, operator bool) []apitypes.HostPair {
	near := q.host(0)
	if len(named) > 0 {
		near.Address, near.Name = named[0], named[0]
	}
	host := func(x apitypes.FlowEnd) apitypes.PairHost {
		return apitypes.PairHost{Id: x.Address, Name: x.Name, Site: x.Site, Range: x.Range, Class: x.Class}
	}
	server := func(address, name string, site apitypes.Ref) apitypes.PairHost {
		return apitypes.PairHost{Id: address, Name: name, Site: site, Range: ref("range", 1000, "198.18.0.0/24"), Class: "internal"}
	}
	outside := ref("site", int64(model.SiteOutside), "Outside")
	threat := apitypes.PairHost{Id: "198.51.100.241", Name: "198.51.100.241", Site: outside, Range: ref("range", int64(model.RangeInternet), "Internet"), Class: "internet"}
	if operator {
		threat.Range, threat.Class = ref("range", 1401, "198.51.100.240/28"), "threat"
	}
	dc1, dc2 := ref("site", firstCenter, "DC1"), ref("site", firstCenter+1, "DC2")
	files, web, names := ref("category", 105, "File services"), ref("category", 106, "Web browsing"), ref("category", int64(model.Unclassified), "Unclassified")
	hour := q.Clock.Now().UTC().Truncate(time.Hour)
	pair := func(client, server apitypes.PairHost, app apitypes.Ref, sent, received float64, hours, first, last int, known bool) apitypes.HostPair {
		return apitypes.HostPair{Client: client, Server: server, Application: app, Sent: sent, Received: received, Hours: int64(hours), First: hour.Add(-time.Duration(first) * time.Hour), Last: hour.Add(-time.Duration(last) * time.Hour), Known: known}
	}
	return []apitypes.HostPair{
		pair(host(near), server("198.18.100.31", "dc1-fs-001.example.com", dc1), files, 1_123_456, 51_234_567, 1, 160, 160, true),
		pair(host(near), server("198.18.101.32", "dc2-fs-002.example.com", dc2), files, 508_123, 23_456_789, 3, 200, 90, true),
		pair(host(near), threat, web, 2_612_345, 0, 239, 240, 1, true),
		pair(host(near), server("198.18.100.33", "198.18.100.33", dc1), ref("category", 104, "Backup"), 147_258, 2_012, 1, 15, 15, true),
		pair(host(near), host(outsideHost(48)), web, 91_234, 1_812_345, 11, 230, 2, true),
		pair(server("198.18.0.9", "198.18.0.9", ref("site", firstSite, "S01")), host(near), names, 1_912, 2_834, 11, 230, 8, false),
	}
}

// sortPairs takes what was sent and received from the near host, when the selection names one, and else from the client.
func sortPairs(rows []apitypes.HostPair, order string, named []string) {
	column, down := strings.CutPrefix(order, "-")
	turned := func(p apitypes.HostPair) bool { return len(named) > 0 && p.Server.Id == named[0] }
	value := map[string]func(p apitypes.HostPair) float64{
		"bytes": func(p apitypes.HostPair) float64 { return p.Sent + p.Received },
		"sent": func(p apitypes.HostPair) float64 {
			if turned(p) {
				return p.Received
			}
			return p.Sent
		},
		"received": func(p apitypes.HostPair) float64 {
			if turned(p) {
				return p.Sent
			}
			return p.Received
		},
		"hours": func(p apitypes.HostPair) float64 { return float64(p.Hours) }, "first": func(p apitypes.HostPair) float64 { return float64(p.First.Unix()) }, "last": func(p apitypes.HostPair) float64 { return float64(p.Last.Unix()) }}[column]
	slices.SortStableFunc(rows, func(a, b apitypes.HostPair) int {
		if down {
			a, b = b, a
		}
		return cmp.Or(cmp.Compare(value(a), value(b)), netip.MustParseAddr(a.Server.Id).Compare(netip.MustParseAddr(b.Server.Id)))
	})
}
