package imports

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
)

// withVakr has some routers that vakr knows as its devices 1, 2 and so on.
func withVakr(t *testing.T, routers int) (b *bench, v *fakeVakr, id int64) {
	t.Helper()
	b, v = newBench(t), newVakr(t)
	b.load("sites", "code\nEXA\n")
	list := "name,address,site,interfaces_from\n"
	for n := range routers {
		list += fmt.Sprintf("r%d,192.0.2.%d,EXA,vakr\n", n+1, n+1)
		v.devices = append(v.devices, vakrRow(n+1, fmt.Sprintf("r%d", n+1), fmt.Sprintf("192.0.2.%d", n+1), nil))
		v.ports[uuid(n+1)] = []obj{vakrPortRow(10*(n+1), "Te0/0/0", "", 1)}
	}
	b.load("routers", list)
	must(t, second(b.db.Exec(b.ctx, "UPDATE router SET vakr_id = '00000000-0000-4000-8000-' || lpad(substr(name, 2), 12, '0')")))
	return b, v, b.source("vakr", v.URL, "vkk_made-up")
}

// After an upgrade many routers have new indexes at once. One rebuild corrects them all.
func TestOneRebuildForAllRouters(t *testing.T) {
	b, v, id := withVakr(t, 3)
	must(t, b.reads(id))
	must(t, second(b.db.Exec(b.ctx, "UPDATE interface SET role = 'wan'")))
	v.devices[1]["uptime"] = obj{"text": "2 h", "value": 7200}
	for n := range 3 {
		v.ports[uuid(n+1)][0]["if_index"] = 41
	}
	must(t, b.reads(id))
	if got := b.text("SELECT string_agg(concat_ws(' ', jsonb_array_length(input->'interfaces'), input->>'from'), ', ') FROM job WHERE kind = 'rebuild'"); got != "3 2026-12-26T08:00:00Z" {
		t.Errorf("the rebuilds are of %s", got)
	}
}

// A person who looks first sees all that a run found, and until then the clock applies nothing.
func TestLookFirst(t *testing.T) {
	b, v, id := withVakr(t, 2)
	must(t, second(b.db.Exec(b.ctx, "UPDATE router SET vakr_id = NULL WHERE name = 'r2'")))
	job, err := b.Run(b.ctx, b.admin, id, false)
	must(t, err)
	again, err := b.Run(b.ctx, b.admin, id, true) // the first has not begun
	must(t, err)
	if job != again || b.text("SELECT input->>'hold' FROM job WHERE id = $1", job) != "true" {
		t.Error("the wish to look first is lost")
	}
	must(t, second(b.readSource(b.ctx, []byte(b.text("SELECT input::text FROM job WHERE id = $1", job)), func(float64) {})))
	for range 2 { // and then by the clock
		i := b.newest()
		if i.State != "planned" || i.Plan.Added != 1 || !strings.Contains(i.NeedsApproval, "r2") || b.count("SELECT count(*) FROM interface") != 0 || b.count("SELECT count(*) FROM import WHERE state = 'dropped'") != 0 {
			t.Fatalf("%s %+v %q", i.State, i.Plan, i.NeedsApproval)
		}
		must(t, b.reads(id))
	}
	v.ports[uuid(1)] = append(v.ports[uuid(1)], vakrPortRow(11, "Te0/0/1", "", 2))
	must(t, b.reads(id))
	if i := b.newest(); i.State != "planned" || i.Plan.Added != 2 || b.count("SELECT count(*) FROM interface") != 0 {
		t.Errorf("%s %+v", i.State, i.Plan)
	}
}

// Text that flo writes in another form is no change, and a router that flo cannot take holds nobody up.
func TestRunsWithoutNews(t *testing.T) {
	b, v, id := withVakr(t, 2)
	v.ports[uuid(1)] = []obj{vakrPortRow(10, "Te0/0/0", "To the WAN  ", 1)}
	must(t, b.reads(id))
	n := b.count("SELECT count(*) FROM import")
	must(t, b.reads(id))
	if got := b.count("SELECT count(*) FROM import"); got != n {
		t.Errorf("a run without news makes %d imports", got-n)
	}
	must(t, second(b.db.Exec(b.ctx, "INSERT INTO interface (router_id, name) SELECT r.id, 'Vi' || n FROM router r, generate_series(1, 5000) n WHERE r.name = 'r1'")))
	v.ports[uuid(1)] = append(v.ports[uuid(1)], vakrPortRow(11, "Te0/0/1", "", 2))
	v.ports[uuid(2)] = append(v.ports[uuid(2)], vakrPortRow(21, "Te0/0/1", "", 2))
	must(t, b.reads(id))
	if b.count("SELECT count(*) FROM interface i JOIN router r ON r.id = i.router_id WHERE r.name = 'r2'") != 2 || !strings.Contains(b.text("SELECT last_error FROM source WHERE id = $1", id), "The router r1 would have 5002 interfaces") {
		t.Errorf("%d interfaces, and the source says %q", b.count("SELECT count(*) FROM interface"), b.text("SELECT coalesce(last_error, '') FROM source WHERE id = $1", id))
	}
}

// What has no speed in vakr is asked once a day, so the others get their turn.
func TestInterfacesWithoutSpeed(t *testing.T) {
	b, v, id := withVakr(t, 1)
	b.speeds.most = 2
	v.ports[uuid(1)] = nil
	for n, name := range []string{"Loopback0", "Vlan10", "Tunnel1", "Te0/0/0"} {
		v.ports[uuid(1)] = append(v.ports[uuid(1)], vakrPortRow(11+n, name, "", n+1))
		v.slow[uuid(11+n)] = name != "Te0/0/0"
	}
	asked := func() (n int) {
		v.asked = nil
		must(t, b.reads(id))
		for _, path := range v.asked {
			if strings.HasPrefix(path, "/api/v1/interfaces/") {
				n++
			}
		}
		return n
	}
	for run, want := range []int{2, 2, 0} {
		if got := asked(); got != want {
			t.Errorf("the run %d asks for %d interfaces, want %d", run+1, got, want)
		}
	}
	if got := b.text("SELECT speed::text FROM interface WHERE name = 'Te0/0/0'"); got != "10000000000" {
		t.Error(got)
	}
	for id := range b.speeds.without {
		b.speeds.without[id] = time.Now().Add(-askAgain - time.Minute)
	}
	if got := asked(); got != 2 {
		t.Errorf("a day later the run asks for %d", got)
	}
}

func TestATokenThatEnds(t *testing.T) {
	b, v, id := withVakr(t, 1)
	says := func() string { return b.text("SELECT coalesce(last_error, '') FROM source WHERE id = $1", id) }
	must(t, b.reads(id))
	if says() != "" {
		t.Errorf("a token for 300 days: %q", says())
	}
	v.ends = time.Now().Add(9 * 24 * time.Hour)
	must(t, b.reads(id))
	if !strings.Contains(says(), "The token of flo in vakr ends on "+v.ends.UTC().Format("2006-01-02")) || b.count("SELECT count(*) FROM source WHERE last_good_at IS NOT NULL AND id = $1", id) != 1 {
		t.Errorf("nobody learns that the token ends: %q", says())
	}
}

// A device that is gone from vakr, or an interface that it refuses, stops the counters of no other one.
func TestCountersWithoutOneRouter(t *testing.T) {
	b, v, _ := withVakr(t, 3)
	b.load("interfaces", "router,name,index\nr1,Te0/0/0,1\nr2,Te0/0/0,1\nr3,Te0/0/0,1\n")
	b.load("circuits", "name,router,interface,rate_in,rate_out\nc1,r1,Te0/0/0,1G,1G\nc2,r2,Te0/0/0,1G,1G\nc3,r3,Te0/0/0,1G,1G\n")
	delete(v.ports, uuid(1))
	v.refuses = uuid(20)
	sink := new(fake.Sink)
	err := b.counters(b.ctx, sink, time.Date(2026, 12, 26, 10, 13, 0, 0, time.UTC))
	if err == nil || !strings.Contains(err.Error(), "no counters for r1, r2.") {
		t.Errorf("nobody learns of it: %v", err)
	}
	if got := sink.Counters(); len(got) != 2 || got[0].Router != got[1].Router || int(got[0].Router) != b.count("SELECT id FROM router WHERE name = 'r3'") {
		t.Errorf("%+v", got)
	}
	v.Close()
	if err := b.counters(b.ctx, sink, time.Now()); err == nil || !strings.Contains(err.Error(), "does not answer") {
		t.Errorf("vakr is away: %v", err)
	}
}

// A check that fails ends its import, whatever the cause. It does not begin again.
func TestACheckThatFails(t *testing.T) {
	b := newBench(t)
	must(t, second(b.db.Exec(b.ctx, "DELETE FROM job")))
	for _, state := range []string{"failed", "cancelled"} {
		i, err := b.Create(b.ctx, b.admin, inputOf("sites", "code\nS01\n"))
		must(t, err)
		must(t, b.Begin(b.ctx))
		must(t, second(b.db.Exec(b.ctx, "UPDATE job SET state = $1, error = CASE WHEN $1 = 'failed' THEN 'flo-worker stopped while this job ran, 3 times.' END, ended_at = now() WHERE kind = 'import-check' AND state = 'waiting'", state)))
		for range 2 {
			must(t, b.Begin(b.ctx))
		}
		if i, err = b.Get(b.ctx, b.admin, i.Id); err != nil || i.State != "refused" || len(i.Plan.Mistakes) != 1 {
			t.Fatalf("%v %+v", err, i)
		}
		if n := b.count("SELECT count(*) FROM job WHERE unique_key = $1::bigint::text", i.Id); n != 1 {
			t.Errorf("%d checks of one file", n)
		}
	}
}

// Short and long names of one interface are one thing in a file too.
func TestOneInterfaceWithTwoNames(t *testing.T) {
	d := readCSV("interfaces", []byte("router,name,index,role\nr1,Gi0/0/1,1,hosts\nr1,GigabitEthernet0/0/1,1,wan\n"))
	if len(d.Mistakes) != 1 || d.Mistakes[0].Line != 3 {
		t.Errorf("%+v", d.Mistakes)
	}
}

// When a source is read: its time has come, or its last run is in the future because the clock was ahead. A provider list needs no address.
func TestWhenASourceIsRead(t *testing.T) {
	b := newBench(t)
	b.o.Sources["provider"], b.o.Sources["infoblox"] = nil, nil
	for name, x := range map[string]struct {
		kind, address, last string
		want                int
	}{
		"new":                    {"infoblox", "https://infoblox.example.com", "", 1},
		"read just now":          {"infoblox", "https://infoblox.example.com", "5 minutes", 0},
		"read two hours ago":     {"infoblox", "https://infoblox.example.com", "2 hours", 1},
		"read by a clock ahead":  {"infoblox", "https://infoblox.example.com", "-30 days", 1},
		"only files":             {"infoblox", "", "", 0},
		"a list at its provider": {"provider", "", "", 1},
	} {
		var id int64
		must(t, b.db.QueryRow(b.ctx, "INSERT INTO source (kind, name, address, every_minutes, last_run_at) VALUES ($1, $2, $3, 60, now() - nullif($4, '')::interval) RETURNING id", x.kind, name, x.address, x.last).Scan(&id))
		must(t, b.Begin(b.ctx))
		must(t, b.Begin(b.ctx))
		if n := b.count("SELECT count(*) FROM job WHERE kind = 'read-source' AND unique_key = $1::bigint::text", id); n != x.want {
			t.Errorf("%s: %d jobs", name, n)
		}
	}
}

// A bundle that root brings is not one that flo read by itself.
func TestWhoBroughtAFile(t *testing.T) {
	b := newBench(t)
	i, err := b.Create(b.ctx, b.admin, inputOf("hirdir", example(t, "01")))
	must(t, err)
	if i.By != b.admin.Name {
		t.Errorf("a person brought it, and the list says %q", i.By)
	}
	for _, who := range []model.Viewer{{Key: "root", Name: "root", Role: model.Admin}, {Key: "token:7", Name: "Report script", Role: model.Admin}} {
		by := audit.Actor{Viewer: who}
		if i, err = b.Create(b.ctx, by, inputOf("labels", "name,range\nPrinters,198.18.9.0/24\n")); err != nil || i.By != by.Shown() {
			t.Errorf("%v: %s brought it, and the list says %q", err, by.Shown(), i.By)
		}
	}
	must(t, second(b.db.Exec(b.ctx, "UPDATE import SET account_id = NULL, actor = NULL"))) // from before flo kept the name
	if i, err = b.Get(b.ctx, b.admin, i.Id); err != nil || i.By != "root" {
		t.Errorf("%v %q", err, i.By)
	}
	_, id := b.paired()
	if got := b.newest(); got.By != "flo" {
		t.Errorf("the run of the source %d is by %q", id, got.By)
	}
}
