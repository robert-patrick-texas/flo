package snmp

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/snmp/snmptest"
)

func addresses(list ...string) []netip.Addr {
	var out []netip.Addr
	for _, a := range list {
		out = append(out, netip.MustParseAddr(a))
	}
	return out
}

var (
	v2c = Credential{Version: "v2c", Community: "made-up"}
	v3  = Credential{Version: "v3", User: "flo", Level: "authPriv", AuthProtocol: "SHA-256", PrivProtocol: "AES", AuthSecret: "made-up-auth", PrivSecret: "made-up-priv"}
)

func user(c Credential) snmptest.User {
	u := snmptest.User{Name: c.User}
	if c.Level != "noAuthNoPriv" {
		u.Auth, u.AuthSecret = c.AuthProtocol, c.AuthSecret
	}
	if c.Level == "authPriv" {
		u.Priv, u.PrivSecret = c.PrivProtocol, c.PrivSecret
	}
	return u
}

func at(a *snmptest.Agent, c Credential) Router {
	return Router{Address: a.Address().Addr(), Port: a.Address().Port(), Credential: c, Timeout: 5 * time.Second}
}

func three() []snmptest.Interface {
	return []snmptest.Interface{
		{Index: 1, Name: "Gi0/1", Descr: "GigabitEthernet0/1", Alias: "LAN users", Mbps: 1000, Addresses: addresses("192.0.2.1", "2001:db8:1::1", "fe80::1"),
			HSRP: addresses("192.0.2.254"), VRRP3: addresses("fe80::254")},
		{Index: 2, Name: "Te0/0/0", Descr: "TenGigabitEthernet0/0/0", Alias: "To the WAN", Mbps: 10000, Addresses: addresses("198.51.100.1"), VRRP: addresses("198.51.100.3")},
		{Index: 70001, Name: "Tu1", Descr: "Tunnel1"},
	}
}

func TestInterfaces(t *testing.T) {
	t.Parallel()
	want := []model.ImportedInterface{
		{Index: 1, Name: "Gi0/1", Description: "LAN users", Speed: 1e9, Addresses: addresses("192.0.2.1", "192.0.2.254", "2001:db8:1::1", "fe80::1", "fe80::254")},
		{Index: 2, Name: "Te0/0/0", Description: "To the WAN", Speed: 1e10, Addresses: addresses("198.51.100.1", "198.51.100.3")},
		{Index: 70001, Name: "Tu1", Addresses: []netip.Addr{}},
	}
	with := func(level, auth, priv string) Credential {
		c := v3
		c.Level, c.AuthProtocol, c.PrivProtocol = level, auth, priv
		return c
	}
	for name, c := range map[string]Credential{
		"v2c": v2c, "v3 noAuthNoPriv": with("noAuthNoPriv", "", ""), "v3 SHA": with("authNoPriv", "SHA", ""), "v3 SHA-512": with("authNoPriv", "SHA-512", ""),
		"v3 SHA AES": with("authPriv", "SHA", "AES"), "v3 SHA AES-256": with("authPriv", "SHA", "AES-256"),
		"v3 SHA-256 AES": v3, "v3 SHA-256 AES-256": with("authPriv", "SHA-256", "AES-256"), "v3 SHA-512 AES-256": with("authPriv", "SHA-512", "AES-256"),
	} {
		for _, where := range []string{"127.0.0.1", "::1"} {
			t.Run(name+" over "+where, func(t *testing.T) {
				t.Parallel()
				a := snmptest.Start(t, snmptest.Options{Address: where, Community: "made-up", User: user(c)}, three()...)
				got, err := Interfaces(t.Context(), at(a, c))
				if err != nil {
					t.Fatal(err)
				}
				if got.Up != time.Hour || got.Unclear != 0 {
					t.Errorf("up %v, unclear %d", got.Up, got.Unclear)
				}
				if !slices.EqualFunc(got.Interfaces, want, same) {
					t.Errorf("got  %+v\nwant %+v", got.Interfaces, want)
				}
			})
		}
	}
}

func same(a, b model.ImportedInterface) bool {
	return a.Index == b.Index && a.Name == b.Name && a.Description == b.Description && a.Speed == b.Speed && slices.Equal(a.Addresses, b.Addresses) && (a.Addresses == nil) == (b.Addresses == nil)
}

// A router with many interfaces answers in many packets, and none of its interfaces is lost between two.
func TestManyInterfaces(t *testing.T) {
	t.Parallel()
	var many []snmptest.Interface
	for i := range uint32(1000) {
		many = append(many, snmptest.Interface{Index: i*37 + 1, Name: "Et" + strings.Repeat("0", int(i%9)) + "/" + string(rune('a'+i%26)) + netip.AddrFrom4([4]byte{0, 0, byte(i >> 8), byte(i)}).String(), Mbps: 100})
	}
	a := snmptest.Start(t, snmptest.Options{Community: "made-up"}, many...)
	got, err := Interfaces(t.Context(), at(a, v2c))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Interfaces) != len(many) {
		t.Fatalf("got %d interfaces, want %d", len(got.Interfaces), len(many))
	}
	for i, x := range got.Interfaces {
		if x.Index != many[i].Index || x.Name != many[i].Name || x.Addresses != nil {
			t.Fatalf("got %+v, want %+v and nothing said of addresses", x, many[i])
		}
	}
}

func TestNamesThatAreNotClear(t *testing.T) {
	t.Parallel()
	a := snmptest.Start(t, snmptest.Options{Community: "made-up"},
		snmptest.Interface{Index: 1, Name: "eth", Descr: "Ethernet 1"}, snmptest.Interface{Index: 2, Name: "eth", Descr: "Ethernet 2"}, // told apart by ifDescr
		snmptest.Interface{Index: 3, Name: "x", Descr: "x"}, snmptest.Interface{Index: 4, Name: "x", Descr: "x"}, // not told apart
		snmptest.Interface{Index: 5, Name: "", Descr: "Vlan5"}, snmptest.Interface{Index: 6, Name: "", Descr: " "},
		snmptest.Interface{Index: 7, Name: "Vlan7", Descr: "same"}, snmptest.Interface{Index: 8, Name: "Vlan8", Descr: "same"})
	got, err := Interfaces(t.Context(), at(a, v2c))
	if err != nil {
		t.Fatal(err)
	}
	names := map[uint32]string{}
	for _, i := range got.Interfaces {
		names[i.Index] = i.Name
	}
	want := map[uint32]string{1: "Ethernet 1", 2: "Ethernet 2", 5: "Vlan5", 7: "Vlan7", 8: "Vlan8"}
	if got.Unclear != 3 || len(names) != len(want) {
		t.Errorf("unclear %d, names %v", got.Unclear, names)
	}
	for i, n := range want {
		if names[i] != n {
			t.Errorf("%d is %q, want %q", i, names[i], n)
		}
	}
}

// restart lets the router restart in the middle of its answers.
func restart(a *snmptest.Agent, packet int) {
	if packet == 6 {
		a.Restart(time.Second, three()...)
	}
}

// Each fault says what to do, and nothing that is secret.
func TestFaults(t *testing.T) {
	t.Parallel()
	change := func(f func(*Credential)) Credential {
		c := v3
		f(&c)
		return c
	}
	for name, x := range map[string]struct {
		ask     Credential
		options snmptest.Options
		none    bool
		want    string
	}{
		"community":  {ask: Credential{Version: "v2c", Community: "wrong-one"}, want: "a router is silent when it is wrong"},
		"long":       {ask: Credential{Version: "v2c", Community: strings.Repeat("made-up", 19)}, want: "longer than 127"},
		"user":       {ask: change(func(c *Credential) { c.User = "nobody" }), want: `does not know the SNMP user "nobody"`},
		"auth":       {ask: change(func(c *Credential) { c.AuthSecret = "made-up-wrong" }), want: "refuses the authentication secret"},
		"priv":       {ask: change(func(c *Credential) { c.PrivSecret = "made-up-wrong" }), want: "encryption secret"},
		"level":      {ask: change(func(c *Credential) { c.Level = "authNoPriv" }), want: "does not allow the level authNoPriv"},
		"no table":   {ask: v2c, none: true, want: "shows no interface"},
		"half":       {ask: v2c, options: snmptest.Options{Broken: "1.3.6.1.2.1.31.1.1.1.1"}, want: "error"},
		"circle":     {ask: v2c, options: snmptest.Options{Circle: "1.3.6.1.2.1.31.1.1.1.18"}, want: "in a wrong order"},
		"restart":    {ask: v3, options: snmptest.Options{Before: restart}, want: "restarted while flo asked it"},
		"half of IP": {ask: v3, options: snmptest.Options{Broken: "1.3.6.1.2.1.4.34.1.3"}, want: "error"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := x.options
			o.Community, o.User = "made-up", user(v3)
			interfaces := three()
			if x.none {
				interfaces = nil
			}
			a := snmptest.Start(t, o, interfaces...)
			r := at(a, x.ask)
			if name == "community" { // the only silent one
				r.Timeout = 100 * time.Millisecond
			}
			got, err := Interfaces(t.Context(), r)
			if err == nil {
				t.Fatalf("no error, and %+v", got)
			}
			if !strings.Contains(err.Error(), x.want) {
				t.Errorf("got %q, want it to say %q", err, x.want)
			}
			for _, secret := range []string{x.ask.Community, x.ask.AuthSecret, x.ask.PrivSecret} {
				if secret != "" && strings.Contains(err.Error(), secret) {
					t.Errorf("the error holds a secret: %q", err)
				}
			}
		})
	}
}

func TestNobodyListens(t *testing.T) {
	t.Parallel()
	var where netip.AddrPort
	t.Run("start", func(t *testing.T) { where = snmptest.Start(t, snmptest.Options{}).Address() })
	_, err := Interfaces(t.Context(), Router{Address: where.Addr(), Port: where.Port(), Credential: v2c, Timeout: time.Second})
	if err == nil || !strings.Contains(err.Error(), "nothing listens") {
		t.Errorf("got %v", err)
	}
}

func TestStopEndsAtOnce(t *testing.T) {
	t.Parallel()
	a := snmptest.Start(t, snmptest.Options{})
	ctx, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stop()
	r := at(a, v2c)
	r.Timeout = time.Minute
	if _, err := Interfaces(ctx, r); err == nil || ctx.Err() == nil || err != ctx.Err() { //nolint:errorlint // the error itself
		t.Errorf("got %v", err)
	}
}

func TestTooSlow(t *testing.T) {
	t.Parallel()
	a := snmptest.Start(t, snmptest.Options{})
	ctx, stop := context.WithTimeoutCause(t.Context(), 100*time.Millisecond, errSlow)
	defer stop()
	if _, err := Interfaces(ctx, at(a, v2c)); err == nil || !strings.Contains(err.Error(), "too slowly") {
		t.Errorf("got %v", err)
	}
}

func TestTooManyInterfaces(t *testing.T) {
	t.Parallel()
	many := make([]snmptest.Interface, maxInterfaces+1)
	for i := range many {
		many[i] = snmptest.Interface{Index: uint32(i + 1), Name: "Gi" + strings.Repeat("0/", i%4) + "1"}
	}
	a := snmptest.Start(t, snmptest.Options{Community: "made-up"}, many...)
	if _, err := Interfaces(t.Context(), at(a, v2c)); err == nil || !strings.Contains(err.Error(), "more than 5000 rows") {
		t.Errorf("got %v", err)
	}
}

// A router that restarts between two talks has new numbers of v3, and flo meets it as new.
func TestRestartWithV3(t *testing.T) {
	t.Parallel()
	a := snmptest.Start(t, snmptest.Options{User: user(v3)}, three()...)
	for _, up := range []time.Duration{time.Hour, time.Minute} {
		got, err := Interfaces(t.Context(), at(a, v3))
		if err != nil || got.Up != up || len(got.Interfaces) != 3 {
			t.Fatalf("got %+v, %v; want it up for %v", got, err, up)
		}
		a.Restart(time.Minute, three()...)
	}
}
