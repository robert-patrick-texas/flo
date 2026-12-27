package imports

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const examples = "../../contract/netops/contract/examples"

func example(t *testing.T, name string) string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(examples, "valid", name+"-*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("%s: %v %v", name, files, err)
	}
	raw, err := os.ReadFile(files[0])
	must(t, err)
	return string(raw)
}

func TestABundleOfHirdir(t *testing.T) {
	d, err := readBundle([]byte(example(t, "09")))
	must(t, err)
	if len(d.Mistakes) > 0 || len(d.Sites) != 2 || d.Sites[0].Region != "East" || *d.Sites[0].Latitude != 35.4676 {
		t.Fatalf("%+v %+v", d.Sites, d.Mistakes)
	}
	// The circuit into the carrier's network lands on two routers, and has two rates.
	var names []string
	for _, c := range d.Circuits {
		names = append(names, c.Name)
		if strings.Contains(c.Name, "MPLS") && (c.RateIn != 200_000_000 || c.RateOut != 100_000_000 || *c.Internet) {
			t.Errorf("%+v", c)
		}
	}
	if got := strings.Join(names, ", "); got != "exa to exb at exa-rtr-01, exa to exb at exb-rtr-01, exa to the carrier's MPLS at exa-rtr-01, exa to the carrier's MPLS at exa-rtr-02" {
		t.Error(got)
	}
	r := d.Routers[0]
	if r.Address.IsValid() || len(r.Propose) != 2 || r.Propose[0].String() != "192.0.2.10" || r.Location != "Main" || r.HirdirID == "" {
		t.Errorf("%+v", r)
	}
}

// No file of the examples may stop flo or give half of something: each is read, or refused with words.
func TestEveryExampleOfTheFormat(t *testing.T) {
	refused := map[string]string{"02": "written for", "03": "written for", "04": "written for", "05": "only changes", "06": "only changes", "11": "written for"}
	for _, folder := range []string{"valid", "invalid"} {
		files, err := filepath.Glob(filepath.Join(examples, folder, "*.json"))
		if err != nil || len(files) < 10 {
			t.Fatal(files, err)
		}
		for _, path := range files {
			raw, err := os.ReadFile(path)
			must(t, err)
			d, err := readBundle(raw)
			name := filepath.Base(path)
			if err != nil && codeOf(err) != "not_possible" {
				t.Errorf("%s: %v", name, err)
			}
			if want, there := refused[name[:2]]; there && folder == "valid" && err != nil && !strings.Contains(err.Error(), want) {
				t.Errorf("%s: %v", name, err)
			}
			if folder == "valid" && err == nil && len(d.Mistakes) > 0 {
				t.Errorf("%s: %+v", name, d.Mistakes)
			}
			t.Logf("%s: %v", name, err)
		}
	}
	for name, field := range map[string]string{"dangling-site": "site_id", "duplicate-site-code": "code", "latitude-without-longitude": "latitude", "second-device-unknown": "device_id"} {
		raw, err := os.ReadFile(filepath.Join(examples, "invalid", name+".json"))
		must(t, err)
		if d, err := readBundle(raw); err == nil && (len(d.Mistakes) == 0 || !strings.Contains(d.Mistakes[0].Field, field)) {
			t.Errorf("%s: no mistake at %s: %+v", name, field, d.Mistakes)
		}
	}
	for _, bad := range []string{"", "{", "[]", "null", `{"contract":"netops/exchange/2","mode":"full"}`, example(t, "01")[:3000]} {
		if _, err := readBundle([]byte(bad)); codeOf(err) != "not_possible" {
			t.Errorf("%.20q: %v", bad, err)
		}
	}
}

// hirdir answers with whatever the test puts there.
type fakeTool struct {
	*httptest.Server
	body atomic.Value
	code atomic.Int64
}

func newTool(t *testing.T, token string) *fakeTool {
	f := new(fakeTool)
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Authorization") != "Bearer "+token:
			http.Error(w, "no", http.StatusUnauthorized)
		case r.URL.Path != bundlePath || r.URL.Query().Get("audience") != "flo":
			http.NotFound(w, r)
		case f.code.Load() != 0:
			http.Error(w, "busy", int(f.code.Load()))
		default:
			_, _ = w.Write([]byte(f.body.Load().(string)))
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (b *bench) source(kind, address, token string) int64 {
	b.t.Helper()
	s, _, err := b.store.Sources.Create(b.ctx, b.admin, apitypes.SourceInput{Kind: apitypes.SourceInputKind(kind), Name: "Example " + kind, Address: address, Secret: token, EveryMinutes: 60, Enabled: true}, false)
	must(b.t, err)
	return s.Id
}

// runs one source as flo-worker does.
func (b *bench) runs(id int64) error {
	b.t.Helper()
	must(b.t, b.Begin(b.ctx))
	raw := b.text("SELECT input::text FROM job WHERE kind = 'read-source' AND unique_key = $1::bigint::text ORDER BY id DESC LIMIT 1", id)
	_, err := b.readSource(b.ctx, []byte(raw), func(float64) {})
	return err
}

func (b *bench) newest() *apitypes.Import {
	b.t.Helper()
	i, err := b.Get(b.ctx, b.admin, int64(b.count("SELECT coalesce(max(id), 0) FROM import")))
	must(b.t, err)
	return i
}

func TestHirdirOverItsAddress(t *testing.T) {
	b := newBench(t)
	h := newTool(t, "made-up-token")
	h.body.Store(example(t, "01"))
	id := b.source("hirdir", h.URL, "made-up-token")
	// A person confirms the first routers, because hirdir knows only how they are managed.
	must(t, b.runs(id))
	i := b.newest()
	if i.State != "planned" || !strings.Contains(i.NeedsApproval, "exa-rtr-01 with the address 192.0.2.10") || b.count("SELECT count(*) FROM router") != 0 {
		t.Fatalf("%+v", i)
	}
	must(t, b.runs(id)) // the same plan again is no news
	if b.count("SELECT count(*) FROM import") != 1 {
		t.Error("each run adds an import")
	}
	if _, err := b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{}); err != nil {
		t.Fatal(err)
	}
	if b.count("SELECT count(*) FROM router WHERE hirdir_id IS NOT NULL AND source = 'hirdir'") != 2 || b.count("SELECT count(*) FROM circuit WHERE interface_id IS NULL AND rate_in = 500000000") != 2 {
		t.Error("the routers or the circuits are not there")
	}
	// From then on a change is routine: the key stays, and names change. The interface of a circuit is found when the router named it.
	must(t, second(b.db.Exec(b.ctx, "INSERT INTO interface (router_id, name) SELECT id, 'GigabitEthernet0/0/1' FROM router WHERE name = 'exa-rtr-01'")))
	h.body.Store(strings.NewReplacer(`"name": "exa-rtr-01"`, `"name": "exa-rtr-09"`, `"code": "exb"`, `"code": "exc"`).Replace(example(t, "01")))
	must(t, b.runs(id))
	if i := b.newest(); i.State != "applied" || b.count("SELECT count(*) FROM router WHERE name = 'exa-rtr-09'") != 1 || b.count("SELECT count(*) FROM site WHERE code = 'exc'") != 1 {
		t.Errorf("%s %+v", i.State, i.Plan)
	}
	if b.count("SELECT count(*) FROM circuit c JOIN interface i ON i.id = c.interface_id") != 1 {
		t.Error("the circuit has no interface")
	}
	// What is missing stays, and what is retired ends.
	h.body.Store(strings.Replace(example(t, "01"), `"name": "exb-rtr-01"`, `"record_status": "retired", "name": "exb-rtr-01"`, 1))
	must(t, b.runs(id))
	if i = b.newest(); i.State != "planned" || !strings.Contains(i.NeedsApproval, "It would retire 1 of 2 routers, and the limit is 5%.") || b.text("SELECT state FROM router WHERE name = 'exb-rtr-01'") != "accepted" {
		t.Fatalf("half of the routers end, and nobody is asked: %s %q", i.State, i.NeedsApproval)
	}
	_, err := b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{})
	must(t, err)
	if b.text("SELECT state FROM router WHERE name = 'exb-rtr-01'") != "retired" {
		t.Error("a retired router is not")
	}
}

// paired gives a hirdir whose bundle was applied once.
func (b *bench) paired() (h *fakeTool, id int64) {
	b.t.Helper()
	h = newTool(b.t, "made-up-token")
	h.body.Store(example(b.t, "01"))
	id = b.source("hirdir", h.URL, "made-up-token")
	must(b.t, b.runs(id))
	must(b.t, second(b.Apply(b.ctx, b.admin, b.newest().Id, apitypes.ImportChoice{})))
	return h, id
}

// hirdir keeps old records under a name that is in use again. They end nothing.
func TestAnOldRecordWithTheNameOfANewOne(t *testing.T) {
	b := newBench(t)
	h, id := b.paired()
	body := example(t, "01")
	for list, old := range map[string]string{
		`"devices": [`: `{"id":"0193a8e2-6c1f-7a10-8b2c-3d4e5f00aaaa","hid":"0193a8e2-6c1f-7a10-8b2c-3d4e5f00aaaa","record_status":"retired","name":"exa-rtr-01","management_addresses":[]},`,
	} {
		if !strings.Contains(body, list) {
			t.Fatalf("the example has no %s", list)
		}
		body = strings.Replace(body, list, list+old, 1)
	}
	h.body.Store(body)
	must(t, b.runs(id))
	if got := b.text("SELECT string_agg(name || ' ' || state, ', ' ORDER BY name) FROM router"); got != "exa-rtr-01 accepted, exb-rtr-01 accepted" {
		t.Error(got)
	}
	if b.count("SELECT count(*) FROM import WHERE state = 'planned'") != 0 {
		t.Errorf("an admin is asked about an old record: %q", b.newest().NeedsApproval)
	}
	code := b.text("SELECT min(code) FROM site")
	must(t, second(b.db.Exec(b.ctx, "UPDATE router SET state = 'retired'"))) // then nothing keeps a site
	plan, _, err := b.run(b.ctx, audit.System, origin{source: id, kind: "hirdir", name: "x"}, choice{}, &data{Import: model.Import{Sites: []model.ImportedSite{{Code: code, HirdirID: "another-key", Ended: true}}}}, true, nil)
	must(t, err)
	if plan.Changed != 0 {
		t.Errorf("an old site ends the one that has its code now: %+v", plan.Rows)
	}
}

// All sites and circuits that a source retires count for the limit too.
func TestRetiredSitesAndCircuits(t *testing.T) {
	b := newBench(t)
	_, id := b.paired()
	from := origin{source: id, kind: "hirdir", name: "x"}
	in := model.Import{Circuits: []model.ImportedCircuit{}}
	key := b.text("SELECT min(split_part(hirdir_id, '/', 1)) FROM circuit")
	in.Circuits = append(in.Circuits, model.ImportedCircuit{HirdirID: key, Ended: true})
	plan, _, err := b.run(b.ctx, audit.System, from, choice{}, &data{Import: in}, true, nil)
	must(t, err)
	if !strings.Contains(plan.Effect.NeedsApproval, "It would retire 2 of 2 circuits") {
		t.Errorf("%q", plan.Effect.NeedsApproval)
	}
	must(t, second(b.db.Exec(b.ctx, "UPDATE router SET state = 'retired'")))
	in = model.Import{Sites: []model.ImportedSite{{HirdirID: b.text("SELECT min(hirdir_id) FROM site"), Ended: true}}}
	plan, _, err = b.run(b.ctx, audit.System, from, choice{}, &data{Import: in}, true, nil)
	must(t, err)
	if !strings.Contains(plan.Effect.NeedsApproval, "It would retire 1 of 2 sites") {
		t.Errorf("%q", plan.Effect.NeedsApproval)
	}
}

// The name of a source can have any character, and a file above the limit is not called damaged.
func TestWordsAboutASource(t *testing.T) {
	b := newBench(t)
	plan, _, err := b.run(b.ctx, audit.System, origin{kind: "hirdir", name: "hirdir (100% of %s)"}, choice{}, &data{Import: model.Import{Routers: []model.ImportedRouter{{Name: "r1", HirdirID: "k", Propose: []netip.Addr{netip.MustParseAddr("192.0.2.1")}}}}}, true, nil)
	must(t, err)
	if got := strings.Join(plan.Effect.Warnings, " "); !strings.Contains(got, "Without a site in hirdir (100% of %s), so flo leaves them out: r1.") {
		t.Error(got)
	}
	path := filepath.Join(t.TempDir(), "bundle.json")
	must(t, os.WriteFile(path, nil, 0o600))
	must(t, os.Truncate(path, maxAnswer+1))
	if _, err := (hirdirReader{path: path}).read(b.ctx); err == nil || !strings.Contains(err.Error(), "more than 256 MB") {
		t.Errorf("got %v", err)
	}
}

// A source that is down changes nothing, and says what to do. Its token goes nowhere.
func TestASourceThatFails(t *testing.T) {
	b := newBench(t)
	h := newTool(t, "made-up-token")
	h.body.Store(example(t, "01")[:2000])
	id := b.source("hirdir", h.URL, "another-token")
	for _, says := range []string{"refuses the token"} {
		if err := b.runs(id); err == nil || !strings.Contains(err.Error(), says) || strings.Contains(err.Error(), "another-token") {
			t.Errorf("got %v", err)
		}
	}
	if !strings.Contains(b.text("SELECT last_error FROM source WHERE id = $1", id), "refuses the token") || b.count("SELECT count(*) FROM source WHERE last_good_at IS NULL AND id = $1", id) != 1 {
		t.Error("the page would not show it")
	}
	if b.count("SELECT count(*) FROM job WHERE state = 'waiting'") != 1 {
		t.Error("the job was made twice")
	}
	id = b.source("infoblox", h.URL, "x")
	if err := b.reads(id); err == nil {
		t.Error("a kind that nobody reads was read")
	}
}

// A source with a wrong path ends at once, and what flo says of it holds no secret: not of the file, and not of the address.
func TestASourceSaysNoSecret(t *testing.T) {
	b := newBench(t)
	folder := t.TempDir()
	pipe := filepath.Join(folder, "pipe")
	must(t, syscall.Mkfifo(pipe, 0o600))
	for name, content := range map[string]string{"key": "SECRET", "other": `{"contract": "SECRET"}`, "names": `{"SECRET": 1, "SECRET": 2}`, "form": `{"mode": ["SECRET"]}`} {
		must(t, os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600))
	}
	ctx, stop := context.WithTimeout(b.ctx, 20*time.Second)
	defer stop()
	for address, want := range map[string]string{
		"hirdir " + pipe: "is not a file", "hirdir " + folder + "/key": "not JSON from byte 0 on", "hirdir " + folder + "/other": "another format than " + bundleFormat,
		"hirdir " + folder + "/names": "not JSON from byte", "hirdir " + folder + "/form": "/mode has a value of another form",
		"hirdir http://127.0.0.1:1/x?token=SECRET": "127.0.0.1:1 does not answer", "vakr http://127.0.0.1:1/x?token=SECRET": "127.0.0.1:1 does not answer",
	} {
		kind, address, _ := strings.Cut(address, " ")
		id := b.source(kind, address, "")
		ended := make(chan error, 1)
		go func() {
			_, err := b.readSource(ctx, fmt.Appendf(nil, `{"source": %d}`, id), func(float64) {})
			ended <- err
		}()
		select {
		case err := <-ended:
			if said := b.text("SELECT last_error FROM source WHERE id = $1", id); err == nil || !strings.Contains(said, want) || strings.Contains(said+err.Error(), "SECRET") {
				t.Errorf("%s: %q, want %q", address, said, want)
			}
		case <-ctx.Done():
			t.Fatalf("%s holds the job for ever", address)
		}
		must(t, second(b.db.Exec(b.ctx, "UPDATE source SET deleted_at = now() WHERE id = $1", id))) // the next one has its name
	}
}

func (b *bench) reads(id int64) error {
	_, err := b.readSource(b.ctx, []byte(`{"source":`+b.text("SELECT $1::bigint::text", id)+`}`), func(float64) {})
	return err
}

// hirdir ranks below a CSV: its values stand in the list of conflicts, and fill only what nobody said.
func TestTheHigherSourceStays(t *testing.T) {
	b := newBench(t)
	b.load("sites", "code,name\nEXA,Named by us\n")
	h := newTool(t, "made-up-token")
	h.body.Store(example(t, "01"))
	id := b.source("hirdir", h.URL, "made-up-token")
	must(t, b.runs(id))
	i := b.newest()
	if !strings.Contains(i.NeedsApproval, "site EXA") {
		t.Errorf("nobody confirms the pair: %q", i.NeedsApproval)
	}
	_, err := b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{})
	must(t, err)
	if got := b.text("SELECT concat_ws(' ', name, source, latitude IS NOT NULL, hirdir_id IS NOT NULL) FROM site WHERE upper(code) = 'EXA'"); got != "Named by us csv t t" {
		t.Error(got)
	}
	if got := b.text("SELECT string_agg(concat_ws(' ', kind, object, field, winner_source, winner_value, loser_value), '; ' ORDER BY field) FROM conflict WHERE field = 'name'"); got != "site EXA name csv Named by us Example Alpha" {
		t.Error(got)
	}
}
