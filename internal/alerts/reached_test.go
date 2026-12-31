package alerts

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/servers"
)

// TestTheInternetReachedAServer: the rule opens one alert for a server that is not marked as public, none for one that is, and none while nobody
// knows. It closes when a day has passed without such a client.
func TestTheInternetReachedAServer(t *testing.T) {
	b := newBench(t)
	table, err := servers.New([]servers.Entry{{Server: 501, Range: netip.MustParsePrefix("198.18.100.5/32"), Own: true}, {Server: 502, Range: netip.MustParsePrefix("198.18.100.6/32"), Public: true, Own: true}})
	must(t, err)
	b.o.Query = b.questions(b.pool, fake.Directory{Table: *table, Named: []servers.Server{{Number: 501, Name: "File server", Slug: "file-server", CountedSince: noon.Add(-time.Hour)}, {Number: 502, Name: "Portal", Slug: "portal", CountedSince: noon.Add(-time.Hour)}}})
	b.put(b.healthy(noon.Add(-time.Hour), last), b.talk("203.0.113.9", server, 1e6, minutes(10), minutes(12)), b.talk("203.0.113.10", server, 1e6, minutes(10), minutes(11)), b.talk("203.0.113.9", "198.18.100.6", 1e6, minutes(10), minutes(12)))
	id := b.rule("reached", apitypes.RuleContent{})
	if r := b.check(minutes(15)); r.Opened != 0 || !strings.Contains(b.problem(id), "Look at Collector health") {
		t.Fatalf("nothing is counted: %+v, %q", r, b.problem(id))
	}
	counted := func(until time.Time) { // as flo-worker does
		for _, x := range []int{501, 502} {
			must(t, chdb.Exec(t.Context(), b.pool, fmt.Sprintf("INSERT INTO server_5m (time, server, direction, site, far_site, initiator, collector, bytes, packets, flows, batch) VALUES (%d, %d, 1, 201, %d, 1, 1, 100, 1, 1, 1)", minutes(10).Unix(), x, model.SiteOutside)))
		}
		must(t, chdb.Exec(t.Context(), b.pool, fmt.Sprintf("INSERT INTO server_counted SELECT 1, 1, 1, 0, %d, %d, toUInt64(max(version)) + 1 FROM server_counted", until.Unix(), table.Mark())))
	}
	counted(minutes(20))
	if r := b.check(minutes(16)); r.Opened != 0 { // it reads a day of records, so it rests for 5 minutes
		t.Errorf("a minute later it looks again: %+v", r)
	}
	if r := b.check(minutes(20)); r.Opened != 1 || b.problem(id) != "" {
		t.Fatalf("%+v: %+v, %q", r, b.list(reader, "all"), b.problem(id))
	}
	a := b.list(reader, "open")[0]
	if a.Title != "The Internet reached File server" || !strings.Contains(a.Why, "2 clients on the Internet began a connection to it") || len(a.About) != 1 || a.About[0].Kind != "server" || a.About[0].Id != "501" || len(a.Focus.Selection) != 3 {
		t.Errorf("%+v", a)
	}
	if _, err := b.o.Query.Query(t.Context(), reader, model.Query{View: "counted", Kind: "total", Selection: a.Focus.Selection, Time: apitypes.TimeRange{From: noon, To: minutes(14)}}); err != nil {
		t.Errorf("the chart of the alert: %v", err)
	}
	if r := b.check(minutes(40)); r.Opened+r.Closed != 0 || !strings.Contains(b.problem(id), "Look at Collector health") {
		t.Errorf("the count stands still: %+v, %q", r, b.problem(id))
	}
	counted(minutes(45))
	if r := b.check(minutes(45)); r.Opened+r.Closed != 0 || b.problem(id) != "" {
		t.Errorf("it goes on: %+v, %q", r, b.problem(id))
	}
	counted(minutes(20).Add(24 * time.Hour))
	if r := b.check(minutes(20).Add(24 * time.Hour)); r.Closed != 1 {
		t.Errorf("a day later: %+v, %q", r, b.problem(id))
	}
}
