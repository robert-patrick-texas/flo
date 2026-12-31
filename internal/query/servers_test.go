package query

import (
	"context"
	"errors"
	"net/netip"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/servers"
)

// TestServersInTheSearch finds a server by its slug and its name, and offers it while a person types.
func TestServersInTheSearch(t *testing.T) {
	x := farm(t)
	q := querier(nil, settings(), withFarm(x, december(1, 0, 0)))
	for text, want := range map[string]string{"server:payroll": "server 501", "server:file-server": "server 502", "far.server:payroll": "far.server 501", "payroll": "server 501", "file server": "server 502", `server:"Old mail"`: "server 504",
		"server:payroll,archive": "server 501,503"} {
		p, err := q.Parse(t.Context(), operator, text)
		if err != nil || len(p.Mistakes) > 0 || len(p.Terms) != 1 || p.Terms[0].Field+" "+strings.Join(p.Terms[0].Values, ",") != want {
			t.Errorf("%q means %+v, want %s (%v)", text, p, want, err)
		}
	}
	if p, err := q.Parse(t.Context(), operator, "-server:payroll server:payrol"); err != nil || len(p.Terms) != 1 || p.Terms[0].Op != apitypes.TermOpNot || len(p.Mistakes) != 1 || !strings.Contains(p.Mistakes[0].Message, "Did you mean payroll?") {
		t.Errorf("%+v (%v)", p, err)
	}
	for text, want := range map[string]string{"payr": "server:payroll", "server:arch": "server:archive", "file ser": "server:file-server"} {
		if s, err := q.Suggest(t.Context(), reader, text); err != nil || len(s.Items) == 0 || s.Items[0].Text != want || s.Items[0].Ref.Kind != "server" {
			t.Errorf("%q offers %+v, want %s (%v)", text, s, want, err)
		}
	}
	away := querier(nil, settings(), func(o *Options) { o.Directory = noServers{o.Directory} })
	if _, err := away.Parse(t.Context(), operator, "server:payroll"); !errors.Is(err, errAway) {
		t.Errorf("without the settings database: %v", err)
	}
	if p, err := away.Parse(t.Context(), operator, "site:S01"); err != nil || len(p.Terms) != 1 {
		t.Errorf("a site needs no servers: %+v (%v)", p, err)
	}
}

// TestTheServerOfAnAddress is about now, whatever the port.
func TestTheServerOfAnAddress(t *testing.T) {
	q := querier(database(t), settings(), withFarm(farm(t), december(1, 0, 0)))
	for a, want := range map[string]string{"198.18.200.5": "Payroll", "198.18.200.99": "File server", "198.18.5.10": "", "203.0.113.5": ""} {
		if e, err := q.ExplainAddress(t.Context(), reader, ip(a)); err != nil || e.Server.Name != want || want != "" && e.Server.Kind != "server" {
			t.Errorf("%s is of %+v, want %q (%v)", a, e.Server, want, err)
		}
	}
}

var errAway = errors.New("the settings database is away")

type noServers struct{ model.Directory }

func (noServers) Servers(context.Context) (*servers.Table, uint64, error) { return nil, 0, errAway }

// TestQuestionsAboutServersThatFail: each one says what to do.
func TestQuestionsAboutServersThatFail(t *testing.T) {
	p, s, x := database(t), settings(), farm(t)
	var many []servers.Entry
	for i := range 1100 {
		a := netip.AddrFrom4([4]byte{198, 18, 200, byte(i % 250)})
		many = append(many, servers.Entry{Server: payroll, Range: netip.PrefixFrom(a, 32), Protocol: 6, Ports: []servers.PortRange{{From: uint16(1000 + i), To: uint16(1000 + i)}}, Own: true})
	}
	wide, err := servers.New(many)
	if err != nil {
		t.Fatal(err)
	}
	store(t, p, counted(talks(s, 20, time.Hour, 3)))
	chart := model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"near.server"}, Time: lastHours(3)}
	about := func(id string, by ...string) model.Query {
		in := model.Query{View: "counted", Kind: "total", GroupBy: by, Time: lastHours(3), Selection: []model.Term{is("server", id)}}
		if by != nil {
			in.Kind = "ranking"
		}
		return in
	}
	since := withFarm(x, december(1, 0, 0))
	for name, c := range map[string]struct {
		change func(*Options)
		in     model.Query
		says   string
	}{
		"no server at all":         {func(*Options) {}, chart, "no servers yet"},
		"nothing is counted":       {since, chart, "not counted the traffic of the servers yet"},
		"a deleted server":         {since, about("599"), `no server "599"`},
		"a host beside a server":   {since, about("501", "near.server", "near.host"), "together"},
		"too many entries":         {withFarm(wide, december(1, 0, 0)), about("501", "port"), "more than 1000 addresses"},
		"too many, and no numbers": {withFarm(wide, time.Time{}), about("501"), "more than 1000 addresses"},
	} {
		_, err := querier(p, s, c.change).Query(t.Context(), operator, c.in)
		if x := problem(err); !strings.Contains(x.Title, c.says) || x.Next == "" {
			t.Errorf("%s: %v, want %q", name, err, c.says)
		}
	}
	// The records answer for one server also when nothing is counted.
	if a := ask(t, querier(p, s, since), about("501")); a.Info.Resolution != "records" {
		t.Errorf("one server comes from %s", a.Info.Resolution)
	}
}

// TestTheConditionOfEntries: the list of addresses with their ports is for entries that differ in them. It takes the database a fifth longer than
// the same condition in parts, and most servers have one port.
func TestTheConditionOfEntries(t *testing.T) {
	entry := func(address string, protocol uint8, ports ...uint16) servers.Entry {
		e := servers.Entry{Range: prefix(address + "/32"), Protocol: protocol}
		for _, p := range ports {
			e.Ports = append(e.Ports, servers.PortRange{From: p, To: p})
		}
		return e
	}
	for name, x := range map[string]struct {
		list   []servers.Entry
		listed bool
	}{
		"one address":                 {[]servers.Entry{entry("192.0.2.1", 6, 443)}, false},
		"one address, two ports":      {[]servers.Entry{entry("192.0.2.1", 6, 443, 8443)}, false},
		"several with the same ports": {[]servers.Entry{entry("192.0.2.1", 6, 443), entry("192.0.2.2", 6, 443), entry("192.0.2.3", 6, 443)}, false},
		"another port":                {[]servers.Entry{entry("192.0.2.1", 6, 443), entry("192.0.2.2", 6, 25)}, true},
		"another protocol":            {[]servers.Entry{entry("192.0.2.1", 6, 53), entry("192.0.2.1", 17, 53)}, true},
	} {
		b := &builder{a: &args{}, t: flow}
		if sql := b.entries(x.list, "src"); strings.Contains(sql, "(src_addr, protocol, src_port)") != x.listed {
			t.Errorf("%s: %s", name, sql)
		}
	}
}

// TestManyDifferentEntries: as many entries as flo allows make a statement that the database takes, also for two periods.
func TestManyDifferentEntries(t *testing.T) {
	p, s := database(t), settings()
	var many []servers.Entry
	for i := range maxPieces {
		port := uint16(1000 + 3*i)
		many = append(many, servers.Entry{Server: payroll, Range: netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 18, 200, byte(i % 250)}), 32), Protocol: 6, Ports: []servers.PortRange{{From: port, To: port + 1}}, Own: true})
	}
	x, err := servers.New(many)
	if err != nil {
		t.Fatal(err)
	}
	list := talks(s, 200, 5*time.Hour, 3)
	store(t, p, counted(list))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s, withFarm(x, time.Time{}))
	for _, by := range []string{"port", "near.host"} {
		in := model.Query{View: "counted", Kind: "ranking", GroupBy: []string{by}, Time: lastHours(3), Selection: []model.Term{is("server", "501")}, Compare: apitypes.Compare{With: "previous"}}
		if got, want := both(ask(t, q, in).Total), ofServer(x, list, payroll, lastHours(3), nil); got != want {
			t.Errorf("by %s: %v, want %v", by, got, want)
		}
	}
	for i := range many { // each with a condition of its own
		many[i].Ports = []servers.PortRange{{From: uint16(1000 + i), To: 60000}}
	}
	if x, err = servers.New(many); err != nil {
		t.Fatal(err)
	}
	_, err = querier(p, s, withFarm(x, time.Time{})).Query(t.Context(), operator, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"port"}, Time: lastHours(3), Selection: []model.Term{is("server", "501")}, Compare: apitypes.Compare{With: "previous"}})
	if err != nil && !strings.Contains(problem(err).Title, "too long for one question") {
		t.Errorf("%v", err)
	}
	t.Logf("a condition for each entry: %v", err)
}

// TestWhenAServerIsCounted: the time before is not known, and the answer says so.
func TestWhenAServerIsCounted(t *testing.T) {
	p, s, x := database(t), settings(), farm(t)
	list := talks(s, 900, 60*time.Hour, 5)
	flows := counted(list)
	store(t, p, flows)
	summarize(t, p, flows, byServers(x), 1, 1)
	markCounted(t, p, 1, 1, 1, now, now.Add(-40*time.Minute), x.Mark()+1)
	healthy(t, p, december(24, 0, 0), at(15, 0), nil)
	q := querier(p, s, func(o *Options) {
		withFarm(x, december(25, 0, 0))(o)
		d := o.Directory.(fake.Directory)
		for i := range d.Named {
			switch d.Named[i].Number {
			case files:
				d.Named[i].CountedSince = december(26, 0, 0)
			case archive:
				d.Named[i].CountedSince = time.Time{}
			}
		}
		o.Directory = d
	})
	notes := func(a *model.Answer) string { return strings.Join(a.Info.Coverage.Notes, " ") }
	in := model.Query{View: "counted", Kind: "total", Time: model.TimeRange{From: december(24, 0, 0), To: at(14, 0)}, Selection: []model.Term{is("server", "501", "502")}}
	a := ask(t, q, in)
	if a.Info.From != december(25, 0, 0) || !strings.Contains(notes(a), "counted since December 25, 00:00") || !strings.Contains(notes(a), "File server (since December 26, 00:00)") || !strings.Contains(notes(a), "counts the stored days again") || a.Info.Coverage.Status != "incomplete" {
		t.Errorf("two servers from %s, %s: %s", a.Info.From, a.Info.Coverage.Status, notes(a))
	}
	in.Selection = []model.Term{is("server", "501")}
	when := model.TimeRange{From: december(25, 0, 0), To: at(14, 0)}
	if a := ask(t, q, in); both(a.Total) != ofServer(x, list, payroll, when, nil) || !strings.Contains(notes(a), "Payroll is counted since December 25") {
		t.Errorf("Payroll: %v: %s", both(a.Total), notes(a))
	}
	in.Selection = []model.Term{is("server", "503")} // not counted yet
	if a := ask(t, q, in); a.Info.Resolution != "records" || both(a.Total) != ofServer(x, list, archive, in.Time, nil) {
		t.Errorf("Archive from %s: %v", a.Info.Resolution, both(a.Total))
	}
	in.Selection, in.Kind, in.GroupBy, in.Time.To = nil, "ranking", []string{"near.server"}, at(15, 0)
	if a := ask(t, q, in); a.Info.To != at(14, 20) || !strings.Contains(notes(a), "only up to December 26, 14:20") || !strings.Contains(notes(a), "Archive (not yet)") || !strings.Contains(notes(a), "not known, and it stands under No server") {
		t.Errorf("a chart to %s: %s", a.Info.To, notes(a))
	}
	in.Time, in.Compare.With = model.TimeRange{Last: "3h"}, "previous"
	if a := ask(t, q, in); a.Info.To.Sub(a.Info.From) != a.Before.To.Sub(a.Before.From) || a.Info.To != at(14, 20) || len(a.Rows) == 0 || a.Rows[0].BeforeIn == nil {
		t.Errorf("%s to %s against %s to %s", a.Info.From, a.Info.To, a.Before.From, a.Before.To)
	}
}

// TestACountWhileFloReads: flo-worker counts new batches at every moment of a question. No flow is missing then, and none is there twice.
func TestACountWhileFloReads(t *testing.T) {
	p, s, x := database(t), settings(), farm(t)
	list := talks(s, 300, 5*time.Hour, 81)
	first := counted(list)
	store(t, p, first)
	summarize(t, p, first, byServers(x), 1, 1)
	markCounted(t, p, 1, 1, 1, now, now, x.Mark())
	healthy(t, p, at(8, 0), at(15, 0), nil)
	var calls, strike atomic.Int64
	var hit func()
	q := querier(p, s, func(o *Options) {
		withFarm(x, december(1, 0, 0))(o)
		limits := o.Limits
		o.Limits = func() Limits { // flo asks for them before each statement
			if calls.Add(1) == strike.Load() {
				hit()
			}
			return limits()
		}
	})
	when, missed := lastHours(6), 0
	for step := range 14 {
		batch := step + 2
		more := talks(s, 30, 5*time.Hour, uint64(100+step))
		flows := counted(more)
		storeBatch(t, p, flows, 1, batch)
		list = append(list, more...)
		done := false
		hit = func() {
			summarize(t, p, flows, byServers(x), 1, batch)
			markCounted(t, p, 1, batch, batch, now, now, x.Mark())
			done = true
		}
		calls.Store(0)
		strike.Store(int64(step + 1))
		a := ask(t, q, model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"app"}, Time: when, Selection: []model.Term{is("server", "501")}})
		if want := ofServer(x, list, payroll, when, nil); both(a.Total) != want {
			t.Errorf("counted before statement %d: %v, want %v", step+1, both(a.Total), want)
		}
		if !done {
			hit()
			missed++
		}
	}
	if missed == 14 {
		t.Error("no question met a count")
	}
	t.Logf("%d of 14 questions met a count", 14-missed)
}

// TestWhoUsesAServer: its addresses count together, and what they exchange is not its use.
func TestWhoUsesAServer(t *testing.T) {
	p, s := database(t), settings()
	x, err := servers.New([]servers.Entry{{Server: payroll, Range: prefix("198.18.200.5/32"), Own: true}, {Server: payroll, Range: prefix("198.18.200.6/32"), Protocol: 6, Own: true}})
	if err != nil {
		t.Fatal(err)
	}
	var flows []model.Flow
	for _, one := range []struct {
		src, dst string
		proto    uint8
		bytes    uint64
	}{{"198.18.1.10", "198.18.200.5", 6, 100}, {"198.18.1.10", "198.18.200.6", 6, 200}, {"198.18.2.10", "198.18.200.6", 6, 400}, {"198.18.2.11", "198.18.200.6", 17, 800}, {"198.18.200.5", "198.18.200.6", 6, 1600}, {"198.18.200.6", "198.18.2.10", 6, 3200}, {"198.18.200.6", "198.18.5.10", 17, 6400}} {
		y := between(s, one.src, one.dst, at(13, 0), one.bytes)
		y.proto = one.proto
		flows = append(flows, y.flows()[0])
	}
	store(t, p, flows)
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s, withFarm(x, december(1, 0, 0)))
	f := model.Focus{Time: lastHours(3), Selection: []model.Term{is("server", "501")}}
	all, err := q.Serving(t.Context(), reader, Serving{Focus: f, ServerOf: payroll, Limit: 5})
	if err != nil || len(all.Rows) != 1 || all.Rows[0].Clients != 2 || all.Rows[0].Sites != 2 || all.Rows[0].Bytes != 700 {
		t.Errorf("it is used by %+v (%v)", all, err)
	}
	needs, err := q.Serving(t.Context(), reader, Serving{Focus: f, ClientOf: payroll, By: []ServedBy{ByServer}, Limit: 5})
	if err != nil || len(needs.Rows) != 1 || needs.Rows[0].Server.Address != "198.18.2.10" || needs.Rows[0].Bytes != 3200 {
		t.Errorf("it needs %+v (%v)", needs, err)
	}
}

// TestTheServersOfNow: a change of a server shows in the next answer.
func TestTheServersOfNow(t *testing.T) {
	p, s := database(t), settings()
	list := talks(s, 200, 5*time.Hour, 9)
	store(t, p, counted(list))
	healthy(t, p, at(8, 0), at(15, 0), nil)
	var known fake.Directory
	q := querier(p, s, func(o *Options) { o.Directory = edited{o.Directory, &known} })
	for i, a := range []string{"198.18.1.10/32", "198.18.2.0/24", "198.18.1.10/32"} {
		x, err := servers.New([]servers.Entry{{Server: payroll, Range: prefix(a), Own: true}})
		if err != nil {
			t.Fatal(err)
		}
		known = fake.Directory{Table: *x, Named: []servers.Server{{Number: payroll, Name: "At " + a, Slug: "payroll"}}, Changes: uint64(i)}
		in := model.Query{View: "counted", Kind: "ranking", GroupBy: []string{"protocol"}, Time: lastHours(4), Selection: []model.Term{is("server", "501")}}
		if got, want := both(ask(t, q, in).Total), ofServer(x, list, payroll, lastHours(4), nil); got != want {
			t.Errorf("at %s: %v, want %v", a, got, want)
		}
		if e, err := q.ExplainAddress(t.Context(), operator, prefix(a).Addr()); err != nil || e.Server.Name != "At "+a {
			t.Errorf("the name is %q (%v)", e.Server.Name, err)
		}
		if r := q.Ref("server", payroll); r.Name != "At "+a || r.Id != "501" {
			t.Errorf("it is %+v", r)
		}
	}
}

// TestThePiecesOfAllServers: with thousands of servers they take a second, so flo makes them once for each change of the servers.
func TestThePiecesOfAllServers(t *testing.T) {
	known := &oneTable{table: farm(t), changes: 1}
	q := querier(nil, settings(), func(o *Options) { o.Directory = known })
	read := func() map[uint32][]servers.Piece {
		all, names, err := q.ServerPieces(t.Context())
		if err != nil || len(names) != 1 {
			t.Fatalf("%v (%v)", names, err)
		}
		return all
	}
	first := read()
	for _, id := range known.table.Servers() {
		if want := known.table.Pieces(id); len(want) == 0 || !reflect.DeepEqual(first[id], want) {
			t.Errorf("server %d has %+v, want %+v", id, first[id], want)
		}
	}
	if reflect.ValueOf(read()).Pointer() != reflect.ValueOf(first).Pointer() {
		t.Error("nothing changed, and flo made them again")
	}
	known.table, known.changes = new(servers.Table), 2
	if all := read(); len(all) != 0 {
		t.Errorf("after the change there are %+v", all)
	}
}

// oneTable gives the same table until something changes, as the settings database does.
type oneTable struct {
	fake.Directory
	table   *servers.Table
	changes uint64
}

func (c *oneTable) Servers(context.Context) (*servers.Table, uint64, error) {
	return c.table, c.changes, nil
}

func (c *oneTable) ServerNames(context.Context) ([]servers.Server, error) {
	return []servers.Server{{Number: payroll, Name: "Payroll", Slug: "payroll"}}, nil
}

// edited is a directory in which somebody changes a server.
type edited struct {
	model.Directory
	now *fake.Directory
}

func (c edited) Servers(ctx context.Context) (*servers.Table, uint64, error) {
	return c.now.Servers(ctx)
}

func (c edited) ServerNames(ctx context.Context) ([]servers.Server, error) {
	return c.now.ServerNames(ctx)
}
