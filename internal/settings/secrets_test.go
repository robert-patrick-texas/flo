package settings

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/ranges"
)

func TestCredentials(t *testing.T) {
	b := newBench(t)
	in := apitypes.SnmpCredentialInput{Name: "default", Version: "v3", UserName: "flo", Level: "authPriv", AuthProtocol: "SHA-256", PrivProtocol: "AES", AuthSecret: "made-up-auth", PrivSecret: "made-up-priv", Default: true, Enabled: true}
	c, _, err := b.Credentials.Create(b.ctx, b.admin, in, false)
	must(t, err)
	open := func() *SNMPSecret {
		var sealed []byte
		must(t, b.db.QueryRow(b.ctx, "SELECT secrets FROM snmp_credential WHERE id = $1", c.Id).Scan(&sealed))
		s, err := OpenSNMP(b.opener, sealed)
		must(t, err)
		return s
	}
	if s := open(); s.Auth != "made-up-auth" || s.Priv != "made-up-priv" || !c.Default {
		t.Errorf("the credential is %+v", c)
	}
	in.AuthSecret, in.PrivSecret, in.UserName = "", "", "flo-read"
	c, _, err = b.Credentials.Update(b.ctx, b.admin, c.Id, 1, in, false)
	must(t, err)
	if s := open(); s.Auth != "made-up-auth" || c.UserName != "flo-read" {
		t.Error("a change of the name lost the secret")
	}
	in.AuthSecret = "made-up-new-one"
	_, _, err = b.Credentials.Update(b.ctx, b.admin, c.Id, 2, in, false)
	b.wants(err, "invalid") // flo-api cannot open the stored half
	in.PrivSecret = "made-up-new-two"
	c, _, err = b.Credentials.Update(b.ctx, b.admin, c.Id, 2, in, false)
	must(t, err)
	if s := open(); s.Priv != "made-up-new-two" {
		t.Error("the new secret is not there")
	}
	site := b.site("S01")
	r, _, err := b.Routers.Create(b.ctx, b.admin, apitypes.RouterInput{Name: "s01-wan-r01", Address: "192.0.2.1", SiteId: site, InterfacesFrom: "snmp", Enabled: true}, false)
	must(t, err)
	two, _, err := b.Credentials.Create(b.ctx, b.admin, apitypes.SnmpCredentialInput{Name: "old", Version: "v2c", Community: "made-up", Default: true, Enabled: true}, false)
	must(t, err)
	if c, err = b.Credentials.Get(b.ctx, b.admin, c.Id); err != nil || c.Default || c.Routers != 0 || two.Routers != 1 {
		t.Errorf("two credentials are the default: %+v, %+v, %v", c, two, err)
	}
	_, _, err = b.Routers.Update(b.ctx, b.admin, r.Id, 1, apitypes.RouterInput{Name: r.Name, Address: r.Address, SiteId: site, InterfacesFrom: "snmp", SnmpCredentialId: &c.Id, Enabled: true}, false)
	must(t, err)
	b.wants(b.Credentials.Delete(b.ctx, b.admin, c.Id, c.Revision), "in_use")
	if leak := secrets(b); leak != "" {
		t.Error(leak)
	}
	b.o.Sealer = nil
	_, _, err = b.Credentials.Create(b.ctx, b.admin, apitypes.SnmpCredentialInput{Name: "x", Version: "v2c", Community: "made-up", Enabled: true}, false)
	b.wants(err, "not_possible")
}

func TestTheSecretOfASource(t *testing.T) {
	b := newBench(t)
	in := apitypes.SourceInput{Kind: "vakr", Name: "vakr", Address: "https://vakr.example.com", Secret: "made-up", EveryMinutes: 60, Enabled: true}
	s, _, err := b.Sources.Create(b.ctx, b.admin, in, false)
	must(t, err)
	in.Secret, in.EveryMinutes = "", 30
	s, _, err = b.Sources.Update(b.ctx, b.admin, s.Id, 1, in, false)
	must(t, err)
	var sealed []byte
	must(t, b.db.QueryRow(b.ctx, "SELECT secrets FROM source WHERE id = $1", s.Id).Scan(&sealed))
	if plain, err := OpenSource(b.opener, sealed); err != nil || plain != "made-up" || !s.HasSecret || s.EveryMinutes != 30 {
		t.Errorf("%q, %v, %+v", plain, err, s)
	}
	// An admin cannot read the secret, and cannot have it sent to another server either.
	in.Address = "http://elsewhere.example.net"
	_, _, err = b.Sources.Update(b.ctx, b.admin, s.Id, 2, in, false)
	b.wants(err, "invalid")
	in.Secret = "another"
	s, _, err = b.Sources.Update(b.ctx, b.admin, s.Id, 2, in, false)
	must(t, err)
	in.Secret, in.Address = "", "https://flo:made-up@vakr.example.com"
	_, _, err = b.Sources.Update(b.ctx, b.admin, s.Id, s.Revision, in, false)
	b.wants(err, "invalid")
	_, _, err = b.Sources.Update(b.ctx, b.admin, 100, 1, in, false)
	b.wants(err, "not_possible") // what people and CSV files say is always there
	b.wants(b.Sources.Delete(b.ctx, b.admin, 100, 1), "not_possible")
	if leak := secrets(b); leak != "" {
		t.Error(leak)
	}
}

func TestWhereAlertsGo(t *testing.T) {
	b := newBench(t)
	c, err := b.Channels(b.ctx)
	must(t, err)
	if c.WebhookEnabled || c.SyslogEnabled || c.Revision != 0 {
		t.Errorf("alerts leave the server before an admin says so: %+v", c)
	}
	in := apitypes.AlertChannels{WebhookEnabled: true, WebhookUrl: "https://chat.example.com/made-up", WebhookSecret: "made-up", PerHour: 60}
	c, err = b.SetChannels(b.ctx, b.admin, in)
	must(t, err)
	if c.WebhookHost != "chat.example.com" || c.WebhookUrl != "" || c.WebhookSecret != "" || !c.HasWebhookSecret || c.Revision != 1 {
		t.Errorf("the answer is %+v", c.AlertChannels)
	}
	_, err = b.SetChannels(b.ctx, b.admin, in)
	b.wants(err, "wrong_revision")
	c, err = b.SetChannels(b.ctx, b.admin, apitypes.AlertChannels{WebhookEnabled: true, PerHour: 10, Revision: 1})
	must(t, err)
	if address, key, err := c.Webhook(b.opener); err != nil || address != in.WebhookUrl || key != "made-up" || c.PerHour != 10 {
		t.Errorf("%q, %q, %v", address, key, err)
	}
	for _, bad := range []apitypes.AlertChannels{{WebhookUrl: "file:///etc/passwd", PerHour: 1}, {SyslogEnabled: true, PerHour: 1}, {SyslogAddress: "udp://syslog.example.com", PerHour: 1}, {}} {
		bad.Revision = 2
		_, err = b.SetChannels(b.ctx, b.admin, bad)
		b.wants(err, "invalid")
	}
	if leak := secrets(b); leak != "" {
		t.Error(leak)
	}
	l, err := b.SetToolLinks(b.ctx, b.admin, apitypes.ToolLinks{VakrRouter: "https://vakr.example.com/devices?name={name}"})
	must(t, err)
	if l.Revision != 1 {
		t.Errorf("the links are %+v", l)
	}
	_, err = b.SetToolLinks(b.ctx, b.admin, apitypes.ToolLinks{VakrRouter: "javascript:alert(1)", Revision: 1})
	b.wants(err, "invalid")
	must(t, b.SetDemo(b.ctx, b.admin, true))
	if on, err := b.Demo(b.ctx); err != nil || !on {
		t.Errorf("the demo is %v, %v", on, err)
	}
}

func TestRangesOfAddresses(t *testing.T) {
	for text, want := range map[string][]string{
		"192.0.2.0/25": {"192.0.2.0/25"}, " 192.0.2.7 ": {"192.0.2.7/32"}, "2001:db8::/32": {"2001:db8::/32"},
		"192.0.2.0-192.0.2.255": {"192.0.2.0/24"}, "192.0.2.1 - 192.0.2.6": {"192.0.2.1/32", "192.0.2.2/31", "192.0.2.4/31", "192.0.2.6/32"},
		"192.0.2.5-192.0.2.5": {"192.0.2.5/32"}, "2001:db8::-2001:db8::ffff": {"2001:db8::/112"},
	} {
		got, err := ParseRange(text)
		if err != nil || !slices.Equal(got, ranges.Prefixes(want...)) {
			t.Errorf("%q is %v, %v, want %q", text, got, err, want)
		}
	}
	for _, bad := range []string{"", "x", "192.0.2.1/24", "192.0.2.9-192.0.2.1", "::ffff:192.0.2.0/120", "fe80::1%eth0", "0.0.0.0/0", "192.0.2.0/33",
		"0.0.0.0-255.255.255.255", "::-ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff", "128.0.0.0/1", "0.0.0.1-255.255.255.254"} {
		if got, err := ParseRange(bad); err == nil {
			t.Errorf("%q is taken for %v", bad, got)
		}
	}
	// The worst range of IPv4 has just less than half of all addresses.
	if got, err := ParseRange("64.0.0.1-191.255.255.254"); err != nil || len(got) != 60 {
		t.Errorf("%d prefixes, %v", len(got), err)
	}
	rest := without(netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("192.0.2.7/32"))
	size := 0
	for _, p := range rest {
		size += 1 << (32 - p.Bits())
	}
	if size != 255 || len(rest) != 8 {
		t.Errorf("without one address there are %d in %d prefixes", size, len(rest))
	}
}

// A source reads no file of flo itself, and a token in its address does not stay in the audit.
func TestTheAddressOfASource(t *testing.T) {
	b := newBench(t)
	in := apitypes.SourceInput{Kind: "as-data", Name: "AS data", EveryMinutes: 60, Enabled: true}
	for _, path := range []string{"/etc/flo/worker.key", "/srv/../etc/flo/clickhouse.password", "/etc/flo"} {
		in.Address = path
		_, _, err := b.Sources.Create(b.ctx, b.admin, in, false)
		b.wants(err, "invalid")
	}
	in.Address = "https://as.example.net/file.csv.gz?token=made-up-one"
	s, _, err := b.Sources.Create(b.ctx, b.admin, in, false)
	must(t, err)
	in.Address = "https://as.example.net/file.csv.gz?token=made-up-two"
	s, _, err = b.Sources.Update(b.ctx, b.admin, s.Id, s.Revision, in, false)
	must(t, err)
	if s.Address != in.Address || b.count("SELECT count(*) FROM audit WHERE concat(before, after) LIKE '%made-up%'") != 0 ||
		b.count("SELECT count(*) FROM audit WHERE kind = 'source' AND after->>'address' = 'https://as.example.net/file.csv.gz?...'") != 2 {
		t.Errorf("the source has %s, and the audit has its token", s.Address)
	}
}
