package api

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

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
	b.wants(b.operator, "GET", "/welcome", nil, 403, "refused")
	b.wants(b.operator, "PUT", "/demo", apitypes.DemoSwitch{Enabled: true}, 403, "refused")
	b.wants(b.admin, "PUT", "/demo", apitypes.DemoSwitch{Enabled: true}, 422, "not_possible") // nobody has filled it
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

// withDemo puts the demo before the routes of the bench, as New does, with two databases that go with the test.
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
	p.Postgres, p.Folder = where+" dbname="+name, b.t.TempDir()+"/demo"
	p.Flows.Address, p.Flows.Database, p.Flows.User, p.Flows.Password = os.Getenv("FLO_TEST_CLICKHOUSE"), databaseOf(b, flows), "default", ""
	d := b.s.demoFirst(b.s.handler, b.routes)
	d.open = func(ctx context.Context) (*demo.World, error) { return demo.Open(ctx, p) }
	b.s.handler = d.handler
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { d.run(ctx); close(ended) }()
	b.t.Cleanup(func() { stop(); <-ended })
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
	if sites.Total != 46 {
		t.Errorf("the demo has %d sites", sites.Total)
	}
	a := made[model.Answer](b, b.reader, "POST", "/query", model.Query{View: apitypes.QueryViewCounted, Kind: apitypes.QueryKindTotal, Time: model.TimeRange{Last: "24h"}})
	if !a.Info.Demo || a.Total.In == nil && a.Total.Out == nil {
		t.Errorf("an answer of the demo: %+v", a.Info)
	}
	label := made[apitypes.Label](b, b.operator, "POST", "/labels", apitypes.LabelInput{Name: "Tried out", Ranges: []string{"198.18.1.0/28"}, Enabled: true})
	if label.UpdatedBy == "" && label.Id == 0 {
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

// TestADemoThatIsGone: when the demo cannot be shown any more, people see the real network, and the pages say so. A database that does not
// answer is not that: then nothing is shown.
func TestADemoThatIsGone(t *testing.T) {
	b := newBench(t, noPasswords...)
	_, d := b.withDemo()
	must(t, b.store.SetDemo(t.Context(), b.actor(b.admin), true))
	d.open = func(context.Context) (*demo.World, error) { return nil, errors.New("away") }
	b.wants(b.reader, "GET", "/sites", nil, 500, "failed")
	b.wants(b.admin, "GET", "/welcome", nil, 200, "")
	d.open = func(context.Context) (*demo.World, error) {
		return nil, demo.Missing("Another version of flo filled it.")
	}
	b.wants(b.reader, "GET", "/sites", nil, 200, "")
	if v := made[apitypes.Version](b, b.nobody, "GET", "/version", nil); v.Demo {
		t.Error("the pages show the real network, and say that it is the demo")
	}
}

// TestEveryRouteOfTheDemoIsThere: a word in the two lists that names no route would do nothing.
func TestEveryRouteOfTheDemoIsThere(t *testing.T) {
	b := newBench(t, noPasswords...)
	have := map[string]bool{}
	for _, r := range b.routes {
		have[r.Operation] = true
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
