package imports

import (
	"fmt"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

const connectionsHead = "name,kind,outside,other_end,ends_at,use,site,ranges,hides,ports\n"

// tunnelsNow has the connections as they are stored: name, source, revision, the inside, and each tunnel with its place.
func (b *bench) tunnelsNow() string {
	b.t.Helper()
	return b.text(`SELECT coalesce(string_agg(concat_ws(' ', c.name, c.kind, c.source, c.revision || ':', coalesce(s.code, array_to_string(c.ranges, ' ')), CASE WHEN c.hides THEN 'hides' END, (SELECT string_agg(concat_ws(' ', '|', array_to_string(t.outside, ' '),
		nullif(array_to_string(t.other_end, ' '), ''), p.slug, e.code, t.use, nullif(array_to_string(t.ports, ' '), '')), ' ' ORDER BY t.place) FROM tunnel t LEFT JOIN provider p ON p.id = t.provider_id LEFT JOIN site e ON e.id = t.ends_at_id WHERE t.connection_id = c.id)), E'\n' ORDER BY c.name), '')
		FROM connection c LEFT JOIN site s ON s.id = c.site_id`)
}

func (b *bench) wantConnections(what, want string) {
	b.t.Helper()
	if got := b.tunnelsNow(); got != want {
		b.t.Errorf("%s flo has\n%s\nwant\n%s", what, got, want)
	}
}

func (b *bench) places() {
	b.t.Helper()
	b.load("sites", "code,name,kind,behind\nDC1,Center 1,data-center,\nDC2,Center 2,data-center,\nVPN-EAST,People,field,DC1\n")
	_, err := b.db.Exec(b.ctx, "INSERT INTO provider (name, slug, prefixes) VALUES ('Example cloud', 'example-cloud', '{192.0.2.0/25}')")
	must(b.t, err)
}

const firstConnections = "Cloud access zero-trust csv 1: VPN-EAST | 203.0.113.91 example-cloud DC1 any | 203.0.113.107 example-cloud DC2 any\n" +
	"Example partner partner csv 1: 192.0.2.140/32 hides | 203.0.113.92 2001:db8:90::1 198.51.100.44/32 DC1 main udp/10000 | 203.0.113.108 198.51.100.44/32 DC2 backup"

// TestConnectionsOfAFile: rows with one name are one connection. A later file adds and changes, a tunnel keeps its number, and one file is one line in the audit.
func TestConnectionsOfAFile(t *testing.T) {
	b := newBench(t)
	b.places()
	b.load("connections", connectionsHead+"Example partner,partner,203.0.113.92 2001:DB8:90::1,198.51.100.44,dc1,main,,192.0.2.140,yes,UDP/10000\nCloud access,zero-trust,203.0.113.91,provider:example-cloud,DC1,,vpn-east,,,\n"+
		"EXAMPLE partner,,203.0.113.108,198.51.100.44/32,DC2,backup,,,,\ncloud access,zero-trust,203.0.113.107,provider:example-cloud,DC2,any,VPN-EAST,,,\n")
	b.wantConnections("after the first file", firstConnections)
	number := b.count("SELECT id FROM tunnel WHERE use = 'main'")
	if i := b.load("connections", "outside,kind,name,other_end,ends_at,use\n203.0.113.108,partner,Example Partner,198.51.100.44,DC2,backup\n"); i.Plan.Same != 1 || i.Plan.Changed+i.Plan.Added != 0 {
		t.Errorf("the same again: %+v", i.Plan)
	}
	i := b.planOf(b.admin, "connections", "outside,kind,name,other_end,ends_at,use\n203.0.113.92,partner,Example Partner,198.51.100.44,DC2,main\n203.0.113.140,partner,Other,,,\n", false)
	if len(i.Plan.Mistakes) != 1 || i.Plan.Mistakes[0].Line != 3 {
		t.Errorf("a connection without an inside: %+v", i.Plan.Mistakes)
	}
	i = b.load("connections", connectionsHead+"Example Partner,partner,203.0.113.92,198.51.100.44,DC2,main,,,,\nVPN West,zero-trust,203.0.113.140,,,,,198.18.0.0/22,,\n")
	if p := i.Plan; p.Added != 1 || p.Changed != 1 || p.Same != 0 {
		t.Errorf("%+v", p)
	}
	b.wantConnections("after the second file", strings.Replace(strings.Replace(firstConnections, "partner csv 1", "partner csv 2", 1),
		"| 203.0.113.92 2001:db8:90::1 198.51.100.44/32 DC1 main udp/10000 | 203.0.113.108 198.51.100.44/32 DC2 backup", "| 203.0.113.108 198.51.100.44/32 DC2 backup | 203.0.113.92 198.51.100.44/32 DC2 main", 1)+
		"\nVPN West zero-trust csv 1: 198.18.0.0/22 | 203.0.113.140 any")
	if again := b.count("SELECT id FROM tunnel WHERE use = 'main'"); again != number {
		t.Errorf("the main tunnel has the number %d, and had %d: its past is lost", again, number)
	}
	if got := b.text("SELECT string_agg(concat_ws(' ', actor, action, name, after), ', ' ORDER BY id) FROM audit WHERE kind = 'connection'"); got !=
		`Example admin changed connections.csv {"connections_added": 2, "connections_changed": 0, "connections_removed": 0}, Example admin changed connections.csv {"connections_added": 1, "connections_changed": 1, "connections_removed": 0}` {
		t.Error(got)
	}
	// A whole file takes away what it does not name, but only what a file brought.
	b.connectionByHand("By hand", "203.0.113.150")
	b.load("sites", "code,name\nS01,One\n")
	b.whole("connections", connectionsHead+"Cloud access,zero-trust,203.0.113.107,provider:example-cloud,DC2,any,VPN-EAST,,no,\n")
	b.wantConnections("after a whole file", "By hand zero-trust flo 1: 198.18.8.0/22 | 203.0.113.150 any\nCloud access zero-trust csv 2: VPN-EAST | 203.0.113.107 example-cloud DC2 any")
}

func (b *bench) connectionByHand(name, outside string) {
	b.t.Helper()
	_, _, err := b.store.Connections.Create(b.ctx, b.admin, apitypes.ConnectionInput{Name: name, Kind: "zero-trust", Ranges: []string{"198.18.8.0/22"}, Tunnels: []apitypes.TunnelInput{{Outside: []string{outside}, Use: "any"}}}, false)
	must(b.t, err)
}

// whole loads a file with --replace. More than the limit goes, so an admin says yes.
func (b *bench) whole(kind, content string) {
	b.t.Helper()
	i := b.planOf(b.admin, kind, content, true)
	if len(i.Plan.Mistakes) > 0 {
		b.t.Fatalf("%+v", i.Plan.Mistakes)
	}
	_, err := b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{})
	must(b.t, err)
}

// TestAFileAsksBeforeItChangesAConnection that a person made.
func TestAFileAsksBeforeItChangesAConnection(t *testing.T) {
	b := newBench(t)
	b.places()
	b.connectionByHand("VPN West", "203.0.113.140")
	i := b.planOf(b.admin, "connections", connectionsHead+"VPN West,zero-trust,203.0.113.141,,DC1,,,,yes,\n", false)
	if len(i.Plan.Questions) == 0 || i.Plan.Questions[0].Kind != "connection" || i.Plan.Changed != 0 {
		t.Errorf("%+v", i.Plan)
	}
}

// TestTheWrongFileOfConnections is refused before flo writes or checks one of them, because nobody else can change a setting until then.
func TestTheWrongFileOfConnections(t *testing.T) {
	b := newBench(t)
	lines := func(n int) string {
		var s strings.Builder
		for i := range n {
			fmt.Fprintf(&s, "VPN %d,zero-trust,203.0.%d.%d,,,,,2001:db8:%x::/48,,\n", i, i/256, i%256, i)
		}
		return connectionsHead + s.String()
	}
	i := b.planOf(b.admin, "connections", lines(settings.MaxConnections), false)
	if p := i.Plan; len(p.Mistakes) != 0 || p.Added != settings.MaxConnections {
		t.Errorf("as many as flo takes: %+v", p)
	}
	i = b.planOf(b.admin, "connections", lines(settings.MaxConnections+1), false)
	if p := i.Plan; len(p.Mistakes) != 1 || p.Mistakes[0].Message != "the file has 201 VPNs and partners, and flo takes 200: is it the right file?" || p.Added != 0 {
		t.Errorf("one more: %+v", p)
	}
}

// TestMistakesInAFileOfConnections names the line and the column of each one.
func TestMistakesInAFileOfConnections(t *testing.T) {
	b := newBench(t)
	b.places()
	b.connectionByHand("By hand", "203.0.113.150")
	for text, want := range map[string]string{
		"VPN,office,203.0.113.1,,,,,198.18.0.0/22,,":                                     `2 kind "office" is not`,
		"VPN,zero-trust,,,,,,198.18.0.0/22,,":                                            "2 outside is missing",
		"VPN,zero-trust,203.0.113.1,,DC9,,,198.18.0.0/22,,":                              `2 ends_at "DC9" is not the code`,
		"VPN,vpn,203.0.113.1,,,,DC9,,,":                                                  `2 site "DC9" is not the code`,
		"VPN,zero-trust,203.0.113.1,provider:nobody,,,,198.18.0.0/22,,":                  `2 other_end "nobody" is not a provider list`,
		"VPN,zero-trust,203.0.113.1,,,,VPN-EAST,198.18.0.0/22,,":                         "2 ranges VPN: and a site do not go together",
		"VPN,vpn,203.0.113.1,,,,DC1,,,":                                                  "2 site VPN: names DC1, which lies behind no firewall",
		"VPN,zero-trust,203.0.113.1,,,spare,,198.18.0.0/22,,":                            `2 use "spare" is not`,
		"VPN,zero-trust,203.0.113.1,,,,,198.18.0.0/22,maybe,":                            `2 hides "maybe" is not yes or no`,
		"VPN,zero-trust,203.0.113.150,,,,,198.18.0.0/22,,":                               "2 outside A tunnel of By hand already takes anybody at 203.0.113.150.",
		"VPN,zero-trust,203.0.113.1,,,,,198.18.0.0/22,,\nvpn,partner,203.0.113.2,,,,,,,": "3 kind differs from line 2",
		"VPN,zero-trust,203.0.113.1,,,,,198.18.0.0/22,,\nOther,zero-trust,203.0.113.3,,,,,198.18.4.0/22,,\nThird,zero-trust,203.0.113.1,,,,,198.18.12.0/22,,": "4 outside A tunnel of VPN already takes anybody at 203.0.113.1.",
	} {
		i := b.planOf(b.admin, "connections", connectionsHead+text+"\n", false)
		if len(i.Plan.Mistakes) != 1 {
			t.Errorf("%s gives %+v", text, i.Plan.Mistakes)
			continue
		}
		if m := i.Plan.Mistakes[0]; !strings.HasPrefix(fmt.Sprintf("%d %s %s", m.Line, m.Field, m.Message), want) {
			t.Errorf("%s gives %+v, want %s", text, m, want)
		}
	}
	if _, err := b.Create(b.ctx, b.operator, inputOf("connections", connectionsHead)); codeOf(err) != "refused" {
		t.Errorf("an operator imports connections: %v", err)
	}
}
