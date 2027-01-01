package settings

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/tunnels"
)

// aPool makes a site for people on a VPN that lies behind the firewall of DC1, with the range 198.18.200.0/21.
func (b *bench) aPool() (center, pool int64) {
	b.t.Helper()
	center = b.site("DC1")
	s, _, err := b.Sites.Create(b.ctx, b.admin, apitypes.SiteInput{Code: "VPN-EAST", Name: "Example VPN East", Kind: "field", BehindIds: []int64{center}, Enabled: true}, false)
	must(b.t, err)
	b.entry(apitypes.RangeEntryInput{Prefix: "198.18.200.0/21", Site: "VPN-EAST", Scope: "private"})
	return center, s.Id
}

func aTunnel(outside string, other ...string) apitypes.TunnelInput {
	return apitypes.TunnelInput{Outside: []string{outside}, OtherEnd: other, Use: "any"}
}

func (b *bench) connection(in apitypes.ConnectionInput) *apitypes.Connection {
	b.t.Helper()
	c, _, err := b.Connections.Create(b.ctx, b.admin, in, false)
	must(b.t, err)
	return c
}

// TestAConnection: it is stored in its normal form, published with its tunnels, and a tunnel keeps its number through a change.
func TestAConnection(t *testing.T) {
	b := newBench(t)
	center, pool := b.aPool()
	in := apitypes.ConnectionInput{Name: " VPN East ", Kind: "vpn", SiteId: &pool, Tunnels: []apitypes.TunnelInput{
		{Outside: []string{"::ffff:203.0.113.90", "2001:DB8:90::1", "203.0.113.90"}, EndsAtId: &center, Use: "main", Ports: []string{"UDP/10000", "udp/10000"}}, aTunnel("203.0.113.91", "198.51.100.44")}}
	c := b.connection(in)
	if c.Name != "VPN East" || !slices.Equal(c.Inside, []string{"198.18.200.0/21"}) || c.Site.Name != "VPN-EAST" || c.Source != "flo" || c.UpdatedBy != "Example admin" {
		t.Errorf("%+v", c)
	}
	first := c.Tunnels[0]
	if !slices.Equal(first.Outside, []string{"203.0.113.90", "2001:db8:90::1"}) || !slices.Equal(first.Ports, []string{"udp/10000"}) || first.EndsAt.Name != "DC1" || !slices.Equal(c.Tunnels[1].OtherEnd, []string{"198.51.100.44/32"}) {
		t.Errorf("%+v", c.Tunnels)
	}
	now := b.published()
	if at := now.Connections[0].Changed; at.IsZero() || !at.Equal(c.UpdatedAt) {
		t.Errorf("changed at %s, and the published settings say %s", c.UpdatedAt, at)
	}
	table, err := now.Tunnels()
	must(t, err)
	from, to := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("203.0.113.90")
	if tunnel, into, wrap := table.Find(from, to, 17, 40000, 10000); int64(tunnel) != first.Id || !into || wrap != tunnels.UDP {
		t.Errorf("the published settings give the tunnel %d, in %v, %s", tunnel, into, wrap)
	}
	// The other one goes, a new one comes, and the first one moves behind it with its number.
	in.Tunnels = []apitypes.TunnelInput{aTunnel("203.0.113.92"), {Id: first.Id, Outside: first.Outside, Use: "backup"}}
	c2, _, err := b.Connections.Update(b.ctx, b.admin, c.Id, c.Revision, in, false)
	must(t, err)
	if len(c2.Tunnels) != 2 || c2.Tunnels[1].Id != first.Id || c2.Tunnels[1].Use != "backup" || c2.Tunnels[0].Id == c.Tunnels[1].Id || c2.Revision != 2 {
		t.Errorf("%+v", c2)
	}
	if again, _ := b.published().Tunnels(); again.Mark() == table.Mark() {
		t.Error("other tunnels have the same mark, so nobody would count the stored days again")
	}
	_, _, err = b.Connections.Update(b.ctx, b.admin, c.Id, c.Revision, in, false)
	b.wants(err, "wrong_revision")
	in.Tunnels = []apitypes.TunnelInput{{Id: 7, Outside: []string{"203.0.113.90"}, Use: "any"}}
	_, _, err = b.Connections.Update(b.ctx, b.admin, c.Id, c2.Revision, in, false)
	b.wants(err, "not_possible")
	must(t, b.Connections.Delete(b.ctx, b.admin, c.Id, c2.Revision))
	if b.count("SELECT count(*) FROM tunnel") != 0 || len(b.published().Connections) != 0 {
		t.Error("a deleted connection leaves something")
	}
	if n := b.count("SELECT count(*) FROM audit WHERE kind = 'connection'"); n != 3 {
		t.Errorf("%d lines in the audit, want 3", n)
	}
}

// TestWhatAConnectionCannotBe names each mistake at its field.
func TestWhatAConnectionCannotBe(t *testing.T) {
	b := newBench(t)
	center, pool := b.aPool()
	b.entry(apitypes.RangeEntryInput{Prefix: "198.51.100.0/24", Site: "DC1", Scope: "registered-no-nat"})
	b.entry(apitypes.RangeEntryInput{Prefix: "10.77.0.0/16", Class: "extranet", Scope: "internet"})
	vpn := func(change func(*apitypes.ConnectionInput)) apitypes.ConnectionInput {
		in := apitypes.ConnectionInput{Name: "VPN East", Kind: "vpn", SiteId: &pool, Tunnels: []apitypes.TunnelInput{aTunnel("203.0.113.90")}}
		change(&in)
		return in
	}
	partner := func(ranges ...string) apitypes.ConnectionInput {
		return apitypes.ConnectionInput{Name: "Example partner", Kind: "partner", Ranges: ranges, Tunnels: []apitypes.TunnelInput{aTunnel("203.0.113.92", "192.0.2.44")}}
	}
	for name, x := range map[string]struct {
		in          apitypes.ConnectionInput
		field, says string
	}{
		"no inside":                      {vpn(func(in *apitypes.ConnectionInput) { in.SiteId = nil }), "site_id", "is missing"},
		"two insides":                    {vpn(func(in *apitypes.ConnectionInput) { in.Ranges = []string{"192.0.2.40"} }), "ranges", "do not go together"},
		"a site without firewall":        {vpn(func(in *apitypes.ConnectionInput) { in.SiteId = &center }), "site_id", "lies behind no firewall"},
		"an address inside":              {vpn(func(in *apitypes.ConnectionInput) { in.Tunnels[0].Outside = []string{"198.18.200.9"} }), "tunnels.0.outside.0", "is an address inside"},
		"private and unknown":            {vpn(func(in *apitypes.ConnectionInput) { in.Tunnels[0].Outside = []string{"10.1.2.3"} }), "tunnels.0.outside.0", "is an address inside"},
		"no address":                     {vpn(func(in *apitypes.ConnectionInput) { in.Tunnels[0].Outside = []string{"gateway"} }), "tunnels.0.outside.0", "is not an address"},
		"no port":                        {vpn(func(in *apitypes.ConnectionInput) { in.Tunnels[0].Ports = []string{"443"} }), "tunnels.0.ports.0", "is not a port"},
		"a site that is not":             {vpn(func(in *apitypes.ConnectionInput) { in.Tunnels[0].EndsAtId = new(int64(9)) }), "tunnels.0.ends_at_id", "does not exist"},
		"a partner with our own":         {partner("198.18.200.0/22"), "ranges.0", "counts as ours"},
		"a partner around ours":          {partner("192.0.2.40", "198.18.192.0/19"), "ranges.1", "holds 198.18.200.0/21, which is ours"},
		"a partner that nobody has said": {partner("10.9.0.0/16"), "ranges.0", "the class extranet and the scope internet"},
		"a pool behind no firewall":      {vpn(func(in *apitypes.ConnectionInput) { in.SiteId, in.Ranges = nil, []string{"198.51.100.0/25"} }), "ranges.0", "is at DC1, which lies behind no firewall"},
		"a pool of nobody":               {vpn(func(in *apitypes.ConnectionInput) { in.SiteId, in.Ranges = nil, []string{"10.4.0.0/16"} }), "ranges.0", "belongs to no site"},
		"a partner with a site":          {vpn(func(in *apitypes.ConnectionInput) { in.Kind = "partner" }), "site_id", "as ranges"},
	} {
		_, _, err := b.Connections.Create(b.ctx, b.admin, x.in, false)
		if got := problemsOf(err); !strings.HasPrefix(got, x.field+" ") || !strings.Contains(got, x.says) {
			t.Errorf("%s: %s (%v)", name, got, err)
		}
	}
	// A registered address that passes the firewall as it is, and a partner whose private range somebody gave to it.
	b.connection(vpn(func(in *apitypes.ConnectionInput) { in.Tunnels[0].Outside = []string{"198.51.100.7"} }))
	b.connection(partner("10.77.4.0/24", "192.0.2.40"))
}

// TestACellWithVeryManyAddresses: flo counts them only after it has taken out the doubles, so that must not take the square of their number.
func TestACellWithVeryManyAddresses(t *testing.T) {
	outside := make([]string, 400_000)
	for i := range outside {
		outside[i] = netip.AddrFrom4([4]byte{203, byte(i >> 16), byte(i >> 8), byte(i)}).String()
	}
	in := apitypes.ConnectionInput{Name: "VPN East", Kind: "vpn", SiteId: new(int64(1)), Tunnels: []apitypes.TunnelInput{{Outside: outside, Use: "any"}}}
	ended := make(chan []apitypes.FieldProblem, 1)
	go func() { ended <- ConnectionInput(&in) }()
	select {
	case wrong := <-ended:
		if len(wrong) != 1 || wrong[0].Field != "tunnels.0.outside" || wrong[0].Message != "has 400000 entries: 16 at most" {
			t.Errorf("%+v", wrong)
		}
	case <-time.After(30 * time.Second):
		t.Error("400,000 addresses in one cell take more than 30 seconds")
	}
}

func problemsOf(err error) string {
	p, _ := err.(apitypes.Problem)
	var out []string
	for _, f := range p.Fields {
		out = append(out, f.Field+" "+f.Message)
	}
	return strings.Join(out, "; ")
}

// TestTwoTunnelsForTheSame: a tunnel that would take what another one has is refused, and the answer names the other connection. Two at one address with
// another other end each are fine.
func TestTwoTunnelsForTheSame(t *testing.T) {
	b := newBench(t)
	_, pool := b.aPool()
	n := 0
	at := func(name string, list ...apitypes.TunnelInput) apitypes.ConnectionInput { // each with an inside of its own
		n++
		return apitypes.ConnectionInput{Name: name, Kind: "zero-trust", Ranges: []string{fmt.Sprintf("100.64.%d.0/24", n)}, Tunnels: list}
	}
	b.connection(at("VPN East", aTunnel("203.0.113.90")))
	b.connection(at("Cloud one", aTunnel("203.0.113.90", "198.51.100.0/24")))
	b.connection(at("Cloud two", aTunnel("203.0.113.90", "198.51.100.64/26")))
	for text, in := range map[string]apitypes.ConnectionInput{
		"A tunnel of VPN East already takes anybody at 203.0.113.90.":                             at("VPN West", aTunnel("203.0.113.90")),
		"A tunnel of Cloud one already takes what goes between 203.0.113.90 and 198.51.100.0/24.": at("VPN West", aTunnel("203.0.113.90", "198.51.100.0/24")),
		"Two tunnels of VPN West are the same: each takes anybody at 203.0.113.95.":               at("VPN West", aTunnel("203.0.113.95"), aTunnel("203.0.113.95")),
	} {
		_, _, err := b.Connections.Create(b.ctx, b.admin, in, false)
		if p, _ := err.(apitypes.Problem); p.Code != "taken" || p.Title != text {
			t.Errorf("got %v, want %s", err, text)
		}
	}
	_, _, err := b.Connections.Create(b.ctx, b.admin, at("vpn EAST", aTunnel("203.0.113.96")), false)
	b.wants(err, "taken")
	// Two with one inside would each show all of it, and each seem to miss a part outside.
	east := b.connection(apitypes.ConnectionInput{Name: "People east", Kind: "vpn", SiteId: &pool, Tunnels: []apitypes.TunnelInput{aTunnel("203.0.113.97")}})
	for text, in := range map[string]apitypes.ConnectionInput{
		"People east already has the same inside.": {Name: "People west", Kind: "vpn", SiteId: &pool, Tunnels: []apitypes.TunnelInput{aTunnel("203.0.113.98")}},
		"Cloud two already has the same inside.":   {Name: "Cloud three", Kind: "zero-trust", Ranges: []string{"100.64.3.128/25"}, Tunnels: []apitypes.TunnelInput{aTunnel("203.0.113.98")}},
	} {
		_, _, err := b.Connections.Create(b.ctx, b.admin, in, false)
		if p, _ := err.(apitypes.Problem); p.Code != "taken" || p.Title != text || !strings.HasSuffix(p.Next, "as one more tunnel.") {
			t.Errorf("got %v, want %s", err, text)
		}
	}
	if _, _, err := b.Connections.Update(b.ctx, b.admin, east.Id, east.Revision, apitypes.ConnectionInput{Name: "People", Kind: "vpn", SiteId: &pool, Tunnels: []apitypes.TunnelInput{aTunnel("203.0.113.97"), aTunnel("203.0.113.98")}}, false); err != nil {
		t.Errorf("a connection keeps its own inside: %v", err)
	}
	if n := b.count("SELECT count(*) FROM connection"); n != 4 {
		t.Errorf("%d connections, want 4", n)
	}
}

// TestAConnectionHoldsItsSites: a site and a provider list that a connection names cannot go, and the answer names the connection. It stays when the settings
// go back to a version from before it.
func TestAConnectionHoldsItsSites(t *testing.T) {
	b := newBench(t)
	center, pool := b.aPool()
	first := b.Current().Version
	var list int64
	_, err := b.Change(b.ctx, b.admin, false, func(ctx context.Context, tx *Tx) (err error) {
		if err = tx.QueryRow(ctx, "INSERT INTO source (kind, name) VALUES ('provider', 'Lists') RETURNING id").Scan(&list); err == nil {
			list, err = tx.PutProvider(ctx, list, "Example cloud", []string{"192.0.2.0/25"})
		}
		return err
	})
	must(t, err)
	c := b.connection(apitypes.ConnectionInput{Name: "Cloud access", Kind: "zero-trust", SiteId: &pool, Tunnels: []apitypes.TunnelInput{{Outside: []string{"203.0.113.91"}, ProviderId: &list, EndsAtId: &center, Use: "any"}}})
	table, err := b.published().Tunnels()
	must(t, err)
	if tunnel, into, _ := table.Find(netip.MustParseAddr("203.0.113.91"), netip.MustParseAddr("192.0.2.9"), 17, 50000, 7844); int64(tunnel) != c.Tunnels[0].Id || into {
		t.Errorf("a connector that dials out to the provider is of the tunnel %d, in %v", tunnel, into)
	}
	for _, id := range []int64{center, pool} {
		s, err := b.Sites.Get(b.ctx, b.admin, id)
		must(t, err)
		err = b.Sites.Delete(b.ctx, b.admin, id, s.Revision)
		if p, _ := err.(apitypes.Problem); p.Code != "in_use" || !slices.ContainsFunc(p.UsedBy, func(r apitypes.Ref) bool { return r.Kind == "connection" && r.Name == "Cloud access" }) {
			t.Errorf("the site %s goes: %v", s.Code, err)
		}
	}
	if by, err := b.Providers.users(b.ctx, b.db, b.admin.Viewer, list); err != nil || len(by) != 1 || by[0].Name != "Cloud access" {
		t.Errorf("the provider list is used by %v: %v", by, err)
	}
	if _, err := b.Restore(b.ctx, b.admin, first, false); err != nil {
		t.Fatal(err)
	}
	if now := b.published(); len(now.Connections) != 1 || now.Connections[0].Site != uint32(pool) {
		t.Errorf("after the way back: %+v", now.Connections)
	}
}
