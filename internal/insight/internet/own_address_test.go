package internet

import (
	"net/netip"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/ranges"
	"github.com/robert-patrick-texas/flo/internal/servers"
)

// TestPublicAtItsOwnAddress: an entry that is public without NAT stands beside the published servers, and one that the firewall publishes does not
// stand there twice.
func TestPublicAtItsOwnAddress(t *testing.T) {
	own, nat, inside := netip.MustParsePrefix("2001:db8:d001:1::20/128"), netip.MustParsePrefix("192.0.2.20/32"), netip.MustParsePrefix("192.0.2.21/32")
	until := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	table, err := servers.New([]servers.Entry{
		{Server: 101, Range: own, Protocol: 6, Ports: []servers.PortRange{{From: 443, To: 443}}, Public: true, Own: true, To: until.UnixMilli()},
		{Server: 101, Range: nat, Protocol: 6, Ports: []servers.PortRange{{From: 8443, To: 8443}}, Public: true, Own: true}, {Server: 101, Range: inside, Own: true}, {Server: 102, Range: netip.MustParsePrefix("2001:db8:d001:2::/64"), Own: true}})
	must(t, err)
	settings := &model.Settings{Ranges: []model.Range{{Number: 1001, Prefix: netip.MustParsePrefix("2001:db8:d001::/48"), Site: 201, Scope: model.ScopeRegisteredRaw}, {Number: 1002, Prefix: netip.MustParsePrefix("192.0.2.0/24"), Site: 201, Scope: model.ScopePrivate}}}
	p := &Page{Settings: fake.Settings{S: settings}, Questions: query.New(query.Options{Settings: fake.Settings{S: settings}, Directory: fake.Directory{Table: *table, Named: []servers.Server{{Number: 101, Name: "Payroll"}}}})}
	published := []apitypes.PublishedServer{{Id: 7, Name: "Payroll", Protocol: 6, PublicAddress: "203.0.113.80", PublicPort: 443, ServerAddress: "192.0.2.20", ServerPort: 8443}}
	chosen, asked, err := p.atOwnAddress(t.Context(), nil, published)
	if err != nil || len(chosen) != 1 || len(asked) != 1 || asked[0].Same == nil || asked[0].Same.Range != own {
		t.Fatalf("%+v (%v)", chosen, err)
	}
	if s := chosen[0]; s.Name != "Payroll" || s.PublicAddress != "2001:db8:d001:1::20" || s.ServerAddress != s.PublicAddress || s.PublicPort != 443 || s.site != 201 || s.Id >= 0 || !s.From.IsZero() || !s.To.Equal(until) {
		t.Errorf("%+v", s)
	}
	ranges := ranges.TableOf(settings)
	if p.serverOutside(ranges, table, []string{"102"}) != "" || p.serverOutside(ranges, table, []string{"102", "101"}) != translated {
		t.Error("a server without NAT is the same outside, and one with an address behind NAT is not")
	}
	for _, c := range []struct {
		terms []model.Term
		want  int
	}{{[]model.Term{term("site", "201")}, 1}, {[]model.Term{term("site", "101")}, 0}, {[]model.Term{term("address", "2001:db8:d001::/48")}, 1}, {[]model.Term{term("address", "192.0.2.0/24")}, 0}} {
		if chosen, _, err := p.atOwnAddress(t.Context(), c.terms, published); err != nil || len(chosen) != c.want {
			t.Errorf("%v: %d entries, want %d (%v)", c.terms, len(chosen), c.want, err)
		}
	}
}

// TestAServerThatLeftNAT: the firewall published it until December 1, and since then it is public at its own address with the same port.
func TestAServerThatLeftNAT(t *testing.T) {
	moved := time.Date(2026, 12, 1, 8, 0, 0, 500_000, time.UTC) // half a millisecond: an entry begins and ends at whole ones
	ms := moved.Add(time.Millisecond).UnixMilli()
	at := servers.Entry{Server: 101, Range: netip.MustParsePrefix("192.0.2.20/32"), Protocol: 6, Ports: []servers.PortRange{{From: 443, To: 443}}, Public: true, Own: true}
	nat, own := at, at
	nat.To, own.From = ms, ms
	table, err := servers.New([]servers.Entry{nat, own})
	must(t, err)
	settings := &model.Settings{}
	p := &Page{Settings: fake.Settings{S: settings}, Questions: query.New(query.Options{Settings: fake.Settings{S: settings}, Directory: fake.Directory{Table: *table, Named: []servers.Server{{Number: 101, Name: "Payroll"}}}})}
	published := apitypes.PublishedServer{Id: 7, Name: "Payroll", Protocol: 6, PublicAddress: "203.0.113.80", PublicPort: 443, ServerAddress: "192.0.2.20", ServerPort: 443, To: moved}
	chosen, _, err := p.atOwnAddress(t.Context(), nil, []apitypes.PublishedServer{published})
	if err != nil || len(chosen) != 1 || chosen[0].From.UnixMilli() != ms || !chosen[0].To.IsZero() {
		t.Errorf("after NAT: %+v (%v)", chosen, err)
	}
	published.From, published.To = moved, time.Time{} // the other way round: now it has NAT
	chosen, _, err = p.atOwnAddress(t.Context(), nil, []apitypes.PublishedServer{published})
	if err != nil || len(chosen) != 1 || !chosen[0].From.IsZero() || chosen[0].To.UnixMilli() != ms {
		t.Errorf("before NAT: %+v (%v)", chosen, err)
	}
}
