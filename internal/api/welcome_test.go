package api

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/demo"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// noPasswords lets the options of a demo be read: the files of the passwords are on a server only.
var noPasswords = []string{`clickhouse.password_file = ""`, `clickhouse.read_password_file = ""`}

func stepsOf(b *bench) (map[string]apitypes.WelcomeStep, apitypes.Welcome) {
	b.t.Helper()
	all, out := made[apitypes.Welcome](b, b.admin, "GET", "/welcome", nil), map[string]apitypes.WelcomeStep{}
	for _, x := range all.Steps {
		out[x.Key] = x
	}
	return out, all
}

// TestTheFirstPage: an empty flo names one next step, and each step leads to a page. A network with flows has what it needs.
func TestTheFirstPage(t *testing.T) {
	b := newBench(t, noPasswords...)
	steps, all := stepsOf(b)
	next := 0
	for _, x := range all.Steps {
		if x.State == "next" {
			next++
		}
		if x.Title == "" || x.Detail == "" || !strings.HasPrefix(x.Page, "/") {
			t.Errorf("a step without its words: %+v", x)
		}
	}
	if next != 1 || steps["places"].State != "next" || steps["flows"].State != "later" || all.Demo {
		t.Errorf("an empty flo: %+v", all)
	}
	if steps["alerts"].Page != "/alerts?view=rules" || steps["links"].Page != "/admin/settings?show=links" { // where the step is done
		t.Errorf("the steps lead to %s and %s", steps["alerts"].Page, steps["links"].Page)
	}
	b.wants(b.operator, "GET", "/welcome", nil, 403, "refused")
	b.wants(b.operator, "PUT", "/demo", apitypes.DemoSwitch{Enabled: true}, 403, "refused")
	b.wants(b.admin, "PUT", "/demo", apitypes.DemoSwitch{Enabled: true}, 422, "not_possible") // nobody has filled it
}

// TestARouterThatSendsFirst: routers often send before anybody has added a site. There is still one next step, and Flows says that a sender
// waits.
func TestARouterThatSendsFirst(t *testing.T) {
	b := newBench(t, noPasswords...)
	at := b.clock.Now().UTC().Add(-time.Minute).Format("2006-01-02 15:04:00")
	must(t, b.flows.Do(t.Context(), ch.Query{Body: "INSERT INTO sender_1m (time, collector, address, domain, format, packets) VALUES ('" + at + "', 1, toIPv6('::ffff:192.0.2.77'), 0, 'netflow-v9', 10)"}))
	steps, all := stepsOf(b)
	var next []string
	for _, x := range all.Steps {
		if x.State == "next" {
			next = append(next, x.Key)
		}
	}
	if len(next) != 1 || next[0] != "places" || !steps["places"].Needed || steps["people"].Needed {
		t.Errorf("the next steps are %v: %+v", next, all.Steps)
	}
	if steps["flows"].Count != 1 || !strings.HasPrefix(steps["flows"].Detail, "1 sender waiting") {
		t.Errorf("Flows says %q", steps["flows"].Detail)
	}
}

// TestThePortsOfTheFirstPage: people send the flows to where the collector listens.
func TestThePortsOfTheFirstPage(t *testing.T) {
	b := newBench(t, append(noPasswords, `collector.listen = ["127.0.0.1:9995", "[::1]:9995", "127.0.0.1:9996"]`)...)
	steps, _ := stepsOf(b)
	if got := steps["flows"].Detail; !strings.HasSuffix(got, "to this server, UDP port 9995 or 9996.") {
		t.Errorf("Flows says %q", got)
	}
}

func TestTheFirstPageOfANetwork(t *testing.T) {
	w := newWorld(t)
	w.carry(flow{"198.18.1.10", "198.18.3.5", "S01 hosts", 443, 1000})
	steps, _ := stepsOf(w.bench)
	for key, want := range map[string]string{"places": "done", "ranges": "done", "routers": "done", "roles": "done", "circuits": "done", "people": "done", "alerts": "later", "links": "later", "flows": "problem"} {
		if string(steps[key].State) != want {
			t.Errorf("%s is %s, want %s: %s", key, steps[key].State, want, steps[key].Detail)
		}
	}
	if steps["circuits"].Detail != "1 circuit with its rate." || steps["people"].Detail != "2 people beside you can sign in." {
		t.Errorf("%q, %q", steps["circuits"].Detail, steps["people"].Detail)
	}
}

// TestTheFirstMinute: flows arrive before flo has measured a router for a whole minute, and that is no trouble. A router that stays silent is:
// the step names it, and says where flows go.
func TestTheFirstMinute(t *testing.T) {
	w := newWorld(t)
	w.carry(flow{"198.18.1.10", "198.18.3.5", "S01 hosts", 443, 1000})
	w.sql("INSERT INTO flow SELECT * REPLACE (toDateTime(%d) AS time) FROM flow", w.clock.Now().Add(-time.Minute).Unix())
	says := func(state, detail string) {
		t.Helper()
		var x apitypes.WelcomeStep
		eventually(t, "a new look at the flows", func() bool {
			w.later(0)
			steps, _ := stepsOf(w.bench)
			x = steps["flows"]
			return !strings.HasPrefix(x.Detail, "No flow for")
		})
		if string(x.State) != state || !strings.HasPrefix(x.Detail, detail) {
			t.Errorf("Flows is %s: %q", x.State, x.Detail)
		}
	}
	w.sql("ALTER TABLE router_1m DELETE WHERE router = %d", w.router["S02"])
	says("problem", "2 of 3 routers send flows. S02-r01 is silent. Flows go to this server, UDP port ")
	w.sql("TRUNCATE TABLE router_1m")
	says("next", "The first flows are here.")
}

// withDemo puts the demo before the routes of the bench, as WithDemo does, with two databases that go with the test.
func (b *bench) withDemo() (demo.Place, *demoSide) {
	b.t.Helper()
	db, flows := testdb.EmptyPostgres(b.t), testdb.EmptyClickHouse(b.t)
	var name string
	must(b.t, db.QueryRow(b.t.Context(), "SELECT current_database()").Scan(&name))
	where := os.Getenv("FLO_TEST_POSTGRES")
	if where == "" {
		where = "host=/var/run/postgresql"
	}
	p, err := demo.PlaceOf(b.config, false)
	must(b.t, err)
	p.Fullest = 99 // the disk of this test may be fuller than that of a server
	p.Postgres, p.Folder = where+" dbname="+name, b.t.TempDir()+"/demo"
	p.Flows.Address, p.Flows.Database, p.Flows.User, p.Flows.Password = os.Getenv("FLO_TEST_CLICKHOUSE"), databaseOf(b, flows), "default", ""
	d := b.s.demoFirst(b.routes)
	d.open = func(ctx context.Context) (*demo.World, error) { return demo.Open(ctx, p) }
	b.s.handler = d.handler
	b.t.Cleanup(d.close)
	return p, d
}

// TestTheDemoSwitch: while the demo is shown, every page shows it and says so, people stay who they are, and nothing of it reaches the real
// network.
func TestTheDemoSwitch(t *testing.T) {
	b := newBench(t, noPasswords...)
	p, d := b.withDemo()
	how := demo.Usual(func(string) {})
	how.Days, how.Rate = 1, 10
	must(t, demo.Fill(t.Context(), p, how))
	b.wants(b.admin, "GET", "/sites", nil, 200, "")
	stream := b.listenTo(b.reader)
	b.wants(b.admin, "GET", "/version", nil, 200, "")
	must(t, b.store.SetDemo(t.Context(), b.actor(b.admin), true)) // openDemo of the route reads the options, which name another place
	d.look()
	select {
	case <-stream:
	case <-time.After(10 * time.Second):
		t.Error("an open page does not hear of the switch")
	}
	if v := made[apitypes.Version](b, b.nobody, "GET", "/version", nil); !v.Demo {
		t.Error("the version does not say that it is the demo")
	}
	sites := made[listOf[apitypes.Site]](b, b.reader, "GET", "/sites", nil)
	if got := b.send(b.reader, "GET", "/sites", nil).header.Get(demoHeader); got != "1" {
		t.Errorf("an answer of the demo has the header %q", got)
	}
	for _, path := range []string{"/accounts", "/version"} { // flo user list asks both
		if got := b.send(b.admin, "GET", path, nil).header.Get(demoHeader); got != "" {
			t.Errorf("the answer of %s has the header %q", path, got)
		}
	}
	b.hearsOfItsOwn()
	b.theAuditIsReal()
	if sites.Total != 46 {
		t.Errorf("the demo has %d sites", sites.Total)
	}
	a := made[model.Answer](b, b.reader, "POST", "/query", model.Query{View: apitypes.QueryViewCounted, Kind: apitypes.QueryKindTotal, Time: model.TimeRange{Last: "24h"}})
	if !a.Info.Demo || a.Total.In == nil && a.Total.Out == nil {
		t.Errorf("an answer of the demo: %+v", a.Info)
	}
	if label := made[apitypes.Label](b, b.operator, "POST", "/labels", apitypes.LabelInput{Name: "Tried out", Ranges: []string{"198.18.1.0/28"}, Enabled: true}); label.UpdatedBy == "" && label.Id == 0 {
		t.Errorf("a label of the demo: %+v", label)
	}
	b.wants(b.reader, "POST", "/labels", apitypes.LabelInput{Name: "No", Ranges: []string{}, Enabled: true}, 403, "refused")
	b.wants(b.nobody, "GET", "/sites", nil, 401, "not_signed_in")
	b.wants(b.admin, "POST", "/imports", apitypes.ImportInput{Kind: "labels", Name: "labels.csv", Content: "a"}, 422, "demo")
	if _, all := stepsOf(b); !all.Demo || all.Steps[0].Count != 0 {
		t.Errorf("the first page speaks of the real network: %+v", all)
	}
	if people := made[listOf[apitypes.Account]](b, b.admin, "GET", "/accounts", nil); people.Total != 3 {
		t.Errorf("%d accounts", people.Total)
	}
	b.wants(b.admin, "PUT", "/demo", apitypes.DemoSwitch{Enabled: false}, 204, "")
	if got := made[listOf[apitypes.Site]](b, b.reader, "GET", "/sites", nil).Total; got != 0 {
		t.Errorf("the real network has %d sites", got)
	}
	if got := made[listOf[apitypes.Label]](b, b.reader, "GET", "/labels", nil).Total; got != 0 {
		t.Errorf("a label of the demo is in the real network")
	}
	if v := made[apitypes.Version](b, b.nobody, "GET", "/version", nil); v.Demo {
		t.Error("the version still says that it is the demo")
	}
}

// hearsOfItsOwn: while the demo is shown, a monitoring system still hears of the own network: a silent router there, and not the alerts of
// the demo.
func (b *bench) hearsOfItsOwn() {
	b.t.Helper()
	const own = "/status?network=own"
	if b.send(b.admin, "GET", own, nil).header.Get(demoHeader) != "" {
		b.t.Error("the state of the own network comes from the demo")
	}
	if own, shown := made[apitypes.Status](b, b.admin, "GET", own, nil), made[apitypes.Status](b, b.admin, "GET", "/status", nil); own.RoutersExpected != 0 || shown.RoutersExpected == 0 {
		b.t.Errorf("%d routers of the own network, and %d of the demo", own.RoutersExpected, shown.RoutersExpected)
	}
}

// shownDemo fills a small demo and shows it.
func (b *bench) shownDemo() *demoSide {
	b.t.Helper()
	p, d := b.withDemo()
	how := demo.Usual(func(string) {})
	how.Days, how.Rate = 1, 1
	must(b.t, demo.Fill(b.t.Context(), p, how))
	must(b.t, b.store.SetDemo(b.t.Context(), b.actor(b.admin), true))
	d.look()
	b.wants(b.reader, "GET", "/sites", nil, 200, "")
	return d
}

// TestNobodyWaitsForTheEndOfTheDemo: a question of the demo still runs when an admin turns it off, and the pages of the real network open.
func TestNobodyWaitsForTheEndOfTheDemo(t *testing.T) {
	b := newBench(t, noPasswords...)
	d := b.shownDemo()
	question, err := d.world.Flows.Acquire(t.Context())
	must(t, err)
	end := sync.OnceFunc(question.Release)
	defer end()
	b.wants(b.admin, "PUT", "/demo", apitypes.DemoSwitch{Enabled: false}, 204, "")
	late := time.AfterFunc(10*time.Second, func() {
		t.Error("the real network waits for a question of the demo")
		end()
	})
	defer late.Stop()
	if got := made[listOf[apitypes.Site]](b, b.reader, "GET", "/sites", nil).Total; got != 0 {
		t.Errorf("the real network has %d sites", got)
	}
}

// TestARequestOutlivesTheDemo: an admin turns the demo off while a request of it is on its way. Its databases stay open until it has its answer.
func TestARequestOutlivesTheDemo(t *testing.T) {
	b := newBench(t, noPasswords...)
	d := b.shownDemo()
	world := d.world
	_, done, err := d.shown(t.Context())
	must(t, err)
	b.wants(b.admin, "PUT", "/demo", apitypes.DemoSwitch{Enabled: false}, 204, "")
	b.wants(b.reader, "GET", "/sites", nil, 200, "") // this one ends the demo
	time.Sleep(50 * time.Millisecond)                // for a close that does not wait
	if err := world.DB.Ping(t.Context()); err != nil {
		t.Errorf("the request finds its database closed: %v", err)
	}
	done()
	eventually(t, "the end of the demo", func() bool { return world.DB.Ping(t.Context()) != nil })
}

// TestAWallInTheDemo goes on with the real network. The dashboards to choose from are those of the demo then, so nobody makes the token of a
// screen.
func TestAWallInTheDemo(t *testing.T) {
	b := newBench(t, noPasswords...)
	board := made[apitypes.Dashboard](b, b.operator, "POST", "/dashboards", apitypes.DashboardInput{Name: "Real one", Shared: true, Enabled: true, Content: apitypes.DashboardContent{Focus: apitypes.Focus{Time: apitypes.TimeRange{Last: "24h"}}, Panels: []apitypes.Panel{}}})
	screen := b.screen(board.Id)
	b.shownDemo()
	if got := made[apitypes.Dashboard](b, screen, "GET", "/dashboards/"+text(board.Id), nil); got.Name != "Real one" {
		t.Errorf("the screen shows %q", got.Name)
	}
	if r := b.send(screen, "GET", "/status", nil); r.header.Get(demoHeader) != "" || into[apitypes.Status](t, r).RoutersExpected != 0 {
		t.Errorf("the screen has a state of the demo: %s", r.body)
	}
	b.wants(b.admin, "POST", "/tokens", apitypes.TokenInput{Kind: "display", Name: "Wall", Role: "read-only", Days: 30, DashboardId: board.Id}, 422, "demo")
}

// TestANewPersonInTheDemo: somebody whose account was made while the demo is shown can change something there at once.
func TestANewPersonInTheDemo(t *testing.T) {
	b := newBench(t, noPasswords...)
	b.shownDemo()
	a := made[apitypes.Account](b, b.admin, "POST", "/accounts", apitypes.AccountInput{SignIn: "newcomer", Name: "Example newcomer", Role: "operator", Enabled: true})
	b.wants(b.admin, "PUT", "/accounts/"+text(a.Id)+"/password", apitypes.NewPassword{Password: password}, 204, "")
	b.wants(b.signIn("newcomer"), "POST", "/labels", apitypes.LabelInput{Name: "At once", Ranges: []string{"198.18.1.0/28"}, Enabled: true}, 201, "")
}

// TestADemoThatIsGone: when the demo cannot be shown any more, people see the real network, and the pages say so. A database that does not
// answer is not that: then nothing is shown.
func TestADemoThatIsGone(t *testing.T) {
	b := newBench(t, noPasswords...)
	_, d := b.withDemo()
	must(t, b.store.SetDemo(t.Context(), b.actor(b.admin), true))
	d.open = func(context.Context) (*demo.World, error) { return nil, errors.New("away") }
	b.wants(b.reader, "GET", "/sites", nil, 500, "failed")
	b.wants(b.admin, "GET", "/welcome", nil, 200, "")
	d.forget() // the fault is kept for a moment
	d.open = func(context.Context) (*demo.World, error) {
		return nil, demo.Missing("Another version of flo filled it.")
	}
	b.wants(b.reader, "GET", "/sites", nil, 200, "")
	if v := made[apitypes.Version](b, b.nobody, "GET", "/version", nil); v.Demo {
		t.Error("the pages show the real network, and say that it is the demo")
	}
}

// TestTheSwitchIsReadOnce: while the database hangs, those who ask at the same moment wait for one look at the switch, and not for one each.
func TestTheSwitchIsReadOnce(t *testing.T) {
	b := newBench(t, noPasswords...)
	_, d := b.withDemo()
	must(t, b.store.SetDemo(t.Context(), b.actor(b.admin), true))
	var looks atomic.Int32
	d.open = func(context.Context) (*demo.World, error) {
		looks.Add(1)
		time.Sleep(200 * time.Millisecond)
		return nil, errors.New("away")
	}
	var all sync.WaitGroup
	for range 8 {
		all.Go(func() {
			if _, _, err := d.shown(t.Context()); err == nil {
				t.Error("no fault")
			}
		})
	}
	all.Wait()
	if n := looks.Load(); n != 1 {
		t.Errorf("%d looks", n)
	}
}

// TestEveryRouteOfTheDemoIsThere: a word in the two lists that names no route would do nothing. And what stands below a path of the real
// network goes there too: else a page shows one network and changes the other.
func TestEveryRouteOfTheDemoIsThere(t *testing.T) {
	b := newBench(t, noPasswords...)
	top := func(r contract.Route) string { return strings.Split(r.Path, "/")[1] }
	have, real := map[string]bool{}, map[string]bool{}
	for _, r := range b.routes {
		have[r.Operation] = true
		real[top(r)] = real[top(r)] || slices.Contains(ofReal, r.Operation)
	}
	for _, r := range b.routes {
		if real[top(r)] && !slices.Contains(ofReal, r.Operation) {
			t.Errorf("%s goes to the demo, and other routes of /%s to the real network", r.Operation, top(r))
		}
	}
	for _, name := range append(append([]string{}, ofReal...), notInDemo...) {
		if !have[name] {
			t.Errorf("the contract has no route %s", name)
		}
	}
}

func databaseOf(b *bench, p *chpool.Pool) (name string) {
	b.t.Helper()
	var n proto.ColStr
	must(b.t, p.Do(b.t.Context(), ch.Query{Body: "SELECT currentDatabase() AS n", Result: proto.Results{{Name: "n", Data: &n}}, OnResult: func(context.Context, proto.Block) error {
		if n.Rows() > 0 {
			name = n.Row(0)
		}
		return nil
	}}))
	return name
}

// listenTo opens the live updates of a person, and says when the page should ask again.
func (b *bench) listenTo(who person) <-chan struct{} {
	b.t.Helper()
	r, err := http.DefaultClient.Do(b.request(who, "GET", "/live", nil))
	must(b.t, err)
	b.t.Cleanup(func() { _ = r.Body.Close() })
	in, heard := bufio.NewScanner(r.Body), make(chan struct{})
	in.Scan() // the first line comes when the stream is open
	go func() {
		for in.Scan() {
			if in.Text() == "event: settings" {
				close(heard)
				return
			}
		}
	}()
	return heard
}
