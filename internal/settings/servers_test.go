package settings

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

func inside(at string, protocol int64, ports ...int64) apitypes.ServerEntryInput {
	e := apitypes.ServerEntryInput{Range: at, Protocol: protocol, Public: "no"}
	for _, p := range ports {
		e.Ports = append(e.Ports, apitypes.PortSpan{From: p, To: p})
	}
	return e
}

func outside(at string, port int64, public string, publicPort int64) apitypes.ServerEntryInput {
	e := inside(at, 6, port)
	e.Public, e.PublicAddress, e.PublicPort = "other", public, publicPort
	return e
}

func (b *bench) server(in apitypes.EnterpriseServerInput) *apitypes.EnterpriseServer {
	b.t.Helper()
	x, _, err := b.EnterpriseServers.Create(b.ctx, b.operator, in, false)
	must(b.t, err)
	return x
}

func (b *bench) change(x *apitypes.EnterpriseServer, in apitypes.EnterpriseServerInput) *apitypes.EnterpriseServer {
	b.t.Helper()
	x, _, err := b.EnterpriseServers.Update(b.ctx, b.operator, x.Id, x.Revision, in, false)
	must(b.t, err)
	return x
}

func (b *bench) find(at string, port uint16, when time.Time) uint32 {
	b.t.Helper()
	table, _, err := b.Servers(b.ctx)
	must(b.t, err)
	return table.Find(netip.MustParseAddr(at), 6, port, when.UnixMilli())
}

func entriesOf(x *apitypes.EnterpriseServer) string {
	var out []string
	for _, e := range x.Entries {
		text := PartText(Typed(e)) + " " + string(e.Public)
		if e.PublicAddress != "" {
			text += " " + e.PublicAddress
		}
		out = append(out, text)
	}
	return strings.Join(out, ", ")
}

// texts reads one text of each row.
func (b *bench) texts(sql string, args ...any) string {
	b.t.Helper()
	all, err := list[string](b.ctx, b.db, "SELECT to_jsonb(q::text) FROM ("+sql+") z (q)", args...)
	must(b.t, err)
	return strings.Join(all, "\n")
}

// TestTheFormOfAServer: one request saves all of it, and the audit has one line for it. What is typed comes back in its normal form.
func TestTheFormOfAServer(t *testing.T) {
	b := newBench(t)
	in := apitypes.EnterpriseServerInput{Name: " Payroll ", Note: "Ask first", Entries: []apitypes.ServerEntryInput{
		outside("192.0.2.20", 8443, "203.0.113.80", 443),
		{Range: "2001:DB8:d001:1::20", Protocol: 6, Ports: []apitypes.PortSpan{{From: 8000, To: 8100}, {From: 443, To: 443}, {From: 8101, To: 8200}}, Public: "same"},
		inside("::ffff:192.0.2.21", 0), inside("192.0.2.8-192.0.2.11", 6, 443), inside("192.0.2.21", 0),
	}}
	x := b.server(in)
	const want = "192.0.2.8/30 tcp 443 no, 192.0.2.20 tcp 8443 other 203.0.113.80, 192.0.2.21 no, 2001:db8:d001:1::20 tcp 443 8000-8200 same"
	if got := entriesOf(x); got != want || x.Name != "Payroll" || x.Slug != "payroll" || x.Source != "flo" || x.UpdatedBy != "Example operator" || !x.From.IsZero() || x.CountedSince != nil || x.Id < 100 {
		t.Errorf("%+v\n%s, want\n%s", x, got, want)
	}
	if got := b.texts("SELECT concat_ws(' ', action, kind, name) FROM audit WHERE kind IN ('server', 'published-server')"); got != "created server Payroll" {
		t.Errorf("the audit has %q", got)
	}
	_, number, err := b.Servers(b.ctx)
	must(t, err)
	if y := b.change(x, in); y.Revision != x.Revision {
		t.Errorf("the same content is the revision %d", y.Revision)
	}
	in.Entries = in.Entries[:3]
	x = b.change(x, in)
	table, next, err := b.Servers(b.ctx)
	must(t, err)
	if next <= number {
		t.Errorf("the number is %d after a change, and it was %d", next, number)
	}
	now := time.Now()
	for _, c := range []struct {
		at   string
		port uint16
		want bool
	}{{"192.0.2.20", 8443, true}, {"192.0.2.20", 443, false}, {"192.0.2.9", 443, false}, {"192.0.2.21", 9, true}, {"2001:db8:d001:1::20", 8150, true}, {"203.0.113.80", 443, false}} {
		if got := table.Find(netip.MustParseAddr(c.at), 6, c.port, now.UnixMilli()); (got == uint32(x.Id)) != c.want {
			t.Errorf("%s port %d belongs to %d", c.at, c.port, got)
		}
	}
	if e := table.Entry(netip.MustParseAddr("192.0.2.20"), 6, 8443, now.AddDate(0, 0, -9).UnixMilli()); e == nil || !e.Public || !e.Own {
		t.Errorf("the public entry holds for the stored days too: %+v", e)
	}
	names, err := b.ServerNames(b.ctx)
	if err != nil || len(names) != 1 || names[0].Name != "Payroll" || names[0].Slug != "payroll" || !names[0].CountedSince.IsZero() {
		t.Errorf("%+v, %v", names, err)
	}
	// To delete is for admins. Its public address goes too, and is free.
	b.wants(b.EnterpriseServers.Delete(b.ctx, b.operator, x.Id, x.Revision), "refused")
	must(t, b.EnterpriseServers.Delete(b.ctx, b.admin, x.Id, x.Revision))
	if n := b.count("SELECT count(*) FROM published_server WHERE deleted_at IS NULL") + b.count("SELECT count(*) FROM server_entry"); n != 0 {
		t.Errorf("%d addresses of a deleted server are left", n)
	}
	if y := b.server(in); y.Id <= x.Id {
		t.Errorf("the number %d after %d", y.Id, x.Id)
	}
}

// TestWhatAServerRefuses: the mistake names its place in the form.
func TestWhatAServerRefuses(t *testing.T) {
	b := newBench(t)
	other := outside("192.0.2.20", 8443, "203.0.113.80", 443)
	with := func(change func(*apitypes.ServerEntryInput)) apitypes.ServerEntryInput {
		e := other
		change(&e)
		return e
	}
	for _, x := range []struct {
		entry apitypes.ServerEntryInput
		field string
	}{
		{inside("192.0.2.300", 6), "entries.0.range"}, {inside("192.0.2.1/24", 6), "entries.0.range"}, {inside("0.0.0.0/0", 6), "entries.0.range"},
		{inside("192.0.2.1", 0, 443), "entries.0.protocol"}, {inside("192.0.2.1", 47, 443), "entries.0.protocol"},
		{apitypes.ServerEntryInput{Range: "192.0.2.1", Protocol: 6, Public: "no", Ports: []apitypes.PortSpan{{From: 9, To: 8}}}, "entries.0.ports"},
		{apitypes.ServerEntryInput{Range: "192.0.2.1", Protocol: 6, Public: "maybe"}, "entries.0.public"},
		{apitypes.ServerEntryInput{Range: "192.0.2.1", Protocol: 6, Public: "same", PublicAddress: "203.0.113.80"}, "entries.0.public_address"},
		{with(func(e *apitypes.ServerEntryInput) { e.Range = "192.0.2.0/30" }), "entries.0.range"},
		{with(func(e *apitypes.ServerEntryInput) { e.Range = "2001:db8::1" }), "entries.0.range"},
		{with(func(e *apitypes.ServerEntryInput) { e.PublicAddress = "" }), "entries.0.public_address"},
		{with(func(e *apitypes.ServerEntryInput) { e.PublicPort = 0 }), "entries.0.public_port"},
		{with(func(e *apitypes.ServerEntryInput) { e.Protocol, e.Ports, e.PublicPort = 0, nil, 0 }), "entries.0.protocol"},
		{with(func(e *apitypes.ServerEntryInput) { e.Ports = []apitypes.PortSpan{{From: 1, To: 2}} }), "entries.0.ports"},
	} {
		_, _, err := b.EnterpriseServers.Create(b.ctx, b.operator, apitypes.EnterpriseServerInput{Name: "Payroll", Entries: []apitypes.ServerEntryInput{x.entry}}, true)
		p, _ := err.(apitypes.Problem)
		if p.Code != "invalid" || len(p.Fields) == 0 || p.Fields[0].Field != x.field {
			t.Errorf("%+v: %v, want a mistake in %s", x.entry, err, x.field)
		}
	}
	same := inside("192.0.2.1", 6, 443)
	same.Public = "same"
	for _, in := range []apitypes.EnterpriseServerInput{{Name: ""}, {Name: "!!"}, {Name: "x", From: time.Unix(9e8, 0), To: time.Unix(9e8, 0)}, {Name: "x", Entries: []apitypes.ServerEntryInput{same, inside("192.0.2.1", 6, 443)}}} {
		_, _, err := b.EnterpriseServers.Create(b.ctx, b.operator, in, true)
		b.wants(err, "invalid")
	}
}

// TestTwoServersCannotClaimTheSame: the same range, protocol and ports in the same time. A closer entry is no clash: the rule decides there.
func TestTwoServersCannotClaimTheSame(t *testing.T) {
	b := newBench(t)
	to := time.Now().Add(time.Hour)
	b.server(apitypes.EnterpriseServerInput{Name: "Payroll", To: to, Entries: []apitypes.ServerEntryInput{inside("192.0.2.20", 6, 443, 8080), inside("192.0.2.0/24", 0), outside("192.0.2.30", 8443, "203.0.113.80", 443)}})
	for _, x := range []struct {
		entry apitypes.ServerEntryInput
		from  time.Time
		want  string
	}{
		{entry: inside("192.0.2.20", 6, 8080, 9000), want: "taken"}, {entry: inside("192.0.2.0/24", 0), want: "taken"}, {entry: inside("::ffff:192.0.2.20", 6, 443), want: "taken"},
		{entry: inside("192.0.2.30", 6, 8443), want: "taken"}, {entry: outside("192.0.2.31", 9443, "203.0.113.80", 443), want: "taken"},
		{entry: inside("192.0.2.20", 6, 9000)}, {entry: inside("192.0.2.20", 6)}, {entry: inside("192.0.2.20", 17, 443)}, {entry: inside("192.0.2.0/25", 0)},
		{entry: inside("192.0.2.20", 6, 443), from: to}, {entry: outside("192.0.2.31", 9443, "203.0.113.80", 443), from: to},
	} {
		_, _, err := b.EnterpriseServers.Create(b.ctx, b.operator, apitypes.EnterpriseServerInput{Name: "Backup", From: x.from, Entries: []apitypes.ServerEntryInput{x.entry}}, true)
		b.wants(err, x.want)
		if x.want != "" && !strings.Contains(err.Error(), "Payroll") {
			t.Errorf("the answer does not name the other server: %v", err)
		}
		if p, ok := errors.AsType[apitypes.Problem](err); ok && regexp.MustCompile(`\bin (to|from)\b`).MatchString(p.Next) {
			t.Errorf("the advice names fields that nobody sees: %s", p.Next)
		}
	}
	_, _, err := b.EnterpriseServers.Create(b.ctx, b.operator, apitypes.EnterpriseServerInput{Name: "PAYROLL"}, false)
	b.wants(err, "taken")
	_, _, err = b.EnterpriseServers.Create(b.ctx, b.operator, apitypes.EnterpriseServerInput{Name: "Twice", Entries: []apitypes.ServerEntryInput{outside("192.0.2.40", 1, "203.0.113.90", 443), outside("192.0.2.41", 1, "203.0.113.90", 443)}}, false)
	b.wants(err, "taken")
}

// TestAnAddressThatLeftAServerIsFree: its old flows stay with the server that had it, and another server can have it from now on.
func TestAnAddressThatLeftAServerIsFree(t *testing.T) {
	b := newBench(t)
	a := b.server(apitypes.EnterpriseServerInput{Name: "A", Entries: []apitypes.ServerEntryInput{outside("192.0.2.20", 8443, "203.0.113.80", 443)}})
	b.change(a, apitypes.EnterpriseServerInput{Name: "A", Entries: []apitypes.ServerEntryInput{inside("192.0.2.99", 0)}})
	for _, e := range []apitypes.ServerEntryInput{outside("192.0.2.20", 8443, "203.0.113.80", 443), outside("192.0.2.20", 8443, "203.0.113.81", 443)} {
		_, _, err := b.EnterpriseServers.Create(b.ctx, b.operator, apitypes.EnterpriseServerInput{Name: "B", Entries: []apitypes.ServerEntryInput{e}}, true)
		b.wants(err, "")
	}
	x := b.server(apitypes.EnterpriseServerInput{Name: "B", Entries: []apitypes.ServerEntryInput{inside("192.0.2.20", 6, 8443)}})
	for when, want := range map[time.Duration]int64{-time.Hour: a.Id, time.Second: x.Id} {
		if got := b.find("192.0.2.20", 8443, time.Now().Add(when)); int64(got) != want {
			t.Errorf("in %v the address belongs to %d, want %d", when, got, want)
		}
	}
}

// TestAPublicAddressKeepsItsPast: what leaves the form is ended and not deleted, and the next one begins there. A server that ends takes its public
// addresses with it, and brings them back when it goes on.
func TestAPublicAddressKeepsItsPast(t *testing.T) {
	b := newBench(t)
	at := func(address string) []apitypes.ServerEntryInput {
		return []apitypes.ServerEntryInput{outside(address, 8443, "203.0.113.80", 443)}
	}
	past := time.Now().AddDate(0, 0, -5)
	x := b.server(apitypes.EnterpriseServerInput{Name: "Portal", Entries: at("192.0.2.20")})
	x = b.change(x, apitypes.EnterpriseServerInput{Name: "Partner portal", Entries: at("192.0.2.21")})
	rows := func() string {
		return b.texts("SELECT concat_ws(' ', name, host(server_address), lower_inf(valid), upper_inf(valid)) FROM published_server WHERE deleted_at IS NULL ORDER BY id")
	}
	if got := rows(); got != "Partner portal 192.0.2.20 t f\nPartner portal 192.0.2.21 f t" || entriesOf(x) != "192.0.2.21 tcp 8443 other 203.0.113.80" {
		t.Errorf("%s\n%s", got, entriesOf(x))
	}
	if b.find("192.0.2.20", 8443, past) != uint32(x.Id) || b.find("192.0.2.21", 8443, past) != 0 || b.find("192.0.2.21", 8443, time.Now().Add(time.Second)) != uint32(x.Id) || b.find("192.0.2.20", 8443, time.Now().Add(time.Second)) != 0 {
		t.Error("the mapping of before does not hold for its time")
	}
	// The server gets a begin and an end. Its public address follows, and so it does when the end is taken away.
	in := apitypes.EnterpriseServerInput{Name: "Partner portal", Entries: at("192.0.2.21"), From: past.UTC().Truncate(time.Second), To: time.Now().Add(time.Hour).UTC().Truncate(time.Second)}
	x = b.change(x, in)
	if got := b.texts("SELECT host(server_address) FROM published_server WHERE upper(valid) = $1 AND lower(valid) > $2", in.To, in.From); got != "192.0.2.21" {
		t.Errorf("%q ends with the server", got)
	}
	in.To = time.Now().Add(-time.Second).UTC().Truncate(time.Microsecond)
	_, err := b.db.Exec(b.ctx, "UPDATE published_server SET valid = tstzrange(CASE WHEN lower_inf(valid) THEN NULL ELSE lower(valid) - interval '1 hour' END, upper(valid) - CASE WHEN lower_inf(valid) THEN interval '1 hour' ELSE '0' END)")
	must(t, err)
	if x = b.change(x, in); entriesOf(x) != "192.0.2.21 tcp 8443 other 203.0.113.80" || b.find("192.0.2.21", 8443, time.Now()) != 0 {
		t.Errorf("the server has ended, and its form has %s", entriesOf(x))
	}
	in.To = time.Time{}
	if x = b.change(x, in); entriesOf(x) != "192.0.2.21 tcp 8443 other 203.0.113.80" || b.find("192.0.2.21", 8443, time.Now()) != uint32(x.Id) {
		t.Errorf("the server goes on, and its form has %s", entriesOf(x))
	}
	if got := b.count("SELECT count(*) FROM published_server WHERE deleted_at IS NULL"); got != 2 {
		t.Errorf("%d public addresses, want the one of before and the one of now", got)
	}
}

func withServers() []subject {
	name := func(n int) string { return fmt.Sprintf("Example %d", n) }
	return []subject{
		life("published-server", func(b *bench) *Set[apitypes.PublishedServerInput, apitypes.PublishedServer] {
			return b.PublishedServers
		},
			func(_ *bench, n int) apitypes.PublishedServerInput {
				return apitypes.PublishedServerInput{Name: name(n), Protocol: 6, PublicAddress: fmt.Sprintf("203.0.113.%d", n), PublicPort: 443, ServerAddress: "192.0.2.215", ServerPort: 8443}
			},
			func(in apitypes.PublishedServerInput) apitypes.PublishedServerInput { in.ServerPort = 443; return in }),
		life("server", func(b *bench) *Set[apitypes.EnterpriseServerInput, apitypes.EnterpriseServer] {
			return b.EnterpriseServers
		},
			func(_ *bench, n int) apitypes.EnterpriseServerInput {
				return apitypes.EnterpriseServerInput{Name: name(n), Entries: []apitypes.ServerEntryInput{outside(fmt.Sprintf("192.0.2.%d", n), 8443, fmt.Sprintf("203.0.113.%d", n), 443)}}
			},
			func(in apitypes.EnterpriseServerInput) apitypes.EnterpriseServerInput {
				in.Note = "Ask first"
				return in
			}),
	}
}
