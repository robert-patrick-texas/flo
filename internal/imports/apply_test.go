package imports

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

const (
	sitesFile   = "code,name,region,kind,latitude,longitude\nS01,Example One,West,field,35.5,-97.5\nS02,Example Two,West,,,\nDC1,Center,East,data-center,,\n"
	routersFile = "name,address,site,location,position,interfaces_from\ns01-wan-r01,192.0.2.1,S01,Room 1,site-edge,csv\ns02-wan-r01,192.0.2.2,s02,,,\n"
	portsFile   = "router,name,index,description,speed,role,class,addresses\ns01-wan-r01,Te0/0/0,1,To the WAN,1G,wan,,192.0.2.1;fe80::1\ns01-wan-r01,Te0/0/1,2,Users,10G,hosts,,198.18.1.1/24\n"
	linesFile   = "name,router,interface,rate_in,rate_out,carrier,backup,internet\nS01 main,s01-wan-r01,TenGigabitEthernet0/0/0,100M,50M,Example Carrier,no,\n"
)

func (b *bench) network() {
	b.t.Helper()
	for _, x := range [][2]string{{"sites", sitesFile}, {"routers", routersFile}, {"interfaces", portsFile}, {"circuits", linesFile}} {
		b.load(x[0], x[1])
	}
}

func TestANetworkFromFiles(t *testing.T) {
	b := newBench(t)
	b.network()
	s := b.published()
	if len(s.Sites) != 3 || len(s.Routers) != 2 || len(s.Interfaces) != 2 || len(s.Circuits) != 1 || len(s.Regions) != 2 {
		t.Fatalf("%+v", s)
	}
	c, i := s.Circuits[0], s.Interfaces[0]
	if c.Interface != i.ID || c.RateIn != 100_000_000 || c.RateOut != 50_000_000 || i.Role != model.RoleWAN || i.Speed != 1_000_000_000 || i.Indexes[0].Index != 1 || len(i.Addresses) != 2 {
		t.Errorf("%+v %+v", c, i)
	}
	if s.Sites[2].Kind != model.DataCenter || b.text("SELECT latitude::text FROM site WHERE code = 'S01'") != "35.5" || b.text("SELECT name FROM location") != "Room 1" {
		t.Error("a place is not as in the file")
	}
	// The same files again change nothing, and make no version.
	for _, x := range [][2]string{{"sites", sitesFile}, {"routers", routersFile}, {"interfaces", portsFile}, {"circuits", linesFile}} {
		if p := b.planOf(b.admin, x[0], x[1], true).Plan; p.Added+p.Changed+p.Removed != 0 || p.Same == 0 {
			t.Errorf("%s again: %+v", x[0], p)
		}
	}
	// A role that comes late is a reason to count again.
	b.load("interfaces", "router,name,index,role\ns02-wan-r01,Te1,7,hosts\n")
	if b.count("SELECT count(*) FROM job WHERE kind = 'rebuild' AND run_at > now()") == 0 {
		t.Error("nobody counts the flows again that came before the index was known")
	}
}

// What a plan says is what happens, and a plan alone changes nothing.
func TestAPlanChangesNothing(t *testing.T) {
	b := newBench(t)
	before := b.published().Version
	i := b.planOf(b.admin, "sites", sitesFile, false)
	if i.State != "planned" || i.Plan.Added != 3 || i.Plan.Rows[0].Object != "S01" || i.Plan.Rows[0].Line != 2 || i.Plan.Rows[0].After["region"] != "West" {
		t.Fatalf("%+v", i)
	}
	if b.count("SELECT count(*) FROM site") != 0 || b.published().Version != before {
		t.Error("the plan changed something")
	}
	i, err := b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{})
	must(t, err)
	if i.State != "applied" || i.SettingsVersion != int64(before)+1 || b.count("SELECT count(*) FROM site") != 3 {
		t.Errorf("%+v", i)
	}
	if _, err := b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{}); codeOf(err) != "not_planned" {
		t.Errorf("applied twice: %v", err)
	}
	i, err = b.RollBack(b.ctx, b.admin, i.Id)
	must(t, err)
	if i.State != "rolled-back" || b.count("SELECT count(*) FROM site WHERE deleted_at IS NULL") != 0 {
		t.Errorf("%+v", i)
	}
}

func TestARollbackKeepsWhatOthersDid(t *testing.T) {
	b := newBench(t)
	i := b.load("sites", sitesFile)
	_, _, err := b.store.Sites.Create(b.ctx, b.admin, apitypes.SiteInput{Code: "S09", Name: "By hand", Kind: "field", Enabled: true}, false)
	must(t, err)
	if _, err := b.RollBack(b.ctx, b.admin, i.Id); codeOf(err) != "changed_since" {
		t.Errorf("got %v", err)
	}
	if b.count("SELECT count(*) FROM site WHERE deleted_at IS NULL") != 4 {
		t.Error("a site is gone")
	}
}

// flo-api stops right after an import was saved, before it writes down the plan. The import still knows its version, so it has a way back.
func TestAnImportKeepsItsWayBack(t *testing.T) {
	b := newBench(t)
	i := b.planOf(b.admin, "sites", sitesFile, false)
	must(t, second(b.db.Exec(b.ctx, `CREATE FUNCTION stop() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE 'flo-api is gone'; END $$;
		CREATE TRIGGER stop BEFORE UPDATE OF plan ON import FOR EACH ROW EXECUTE FUNCTION stop()`)))
	if _, err := b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{}); err == nil {
		t.Fatal("nothing stopped")
	}
	i, err := b.RollBack(b.ctx, b.admin, i.Id)
	must(t, err)
	if i.State != "rolled-back" || b.count("SELECT count(*) FROM site WHERE deleted_at IS NULL") != 0 {
		t.Errorf("the import is %s", i.State)
	}
}

// A script that brings a file each hour, and applies none, does not fill the settings database.
func TestImportsThatWaitHaveALimit(t *testing.T) {
	b := newBench(t)
	first := b.planOf(b.operator, "labels", "label,range\nVoice,192.0.2.0/25\n", false)
	sites := b.planOf(b.admin, "sites", sitesFile, false)
	for range 20 {
		must(t, second(b.Create(b.ctx, b.operator, inputOf("labels", "label,range\nVoice,192.0.2.0/25\n"))))
	}
	if n := b.count("SELECT count(*) FROM import WHERE kind = 'labels' AND content IS NOT NULL"); n != 20 {
		t.Errorf("%d files are kept", n)
	}
	if _, err := b.Apply(b.ctx, b.operator, first.Id, apitypes.ImportChoice{}); err == nil || !strings.Contains(err.Error(), "out of date") {
		t.Errorf("the oldest one: %v", err)
	}
	must(t, second(b.Apply(b.ctx, b.admin, sites.Id, apitypes.ImportChoice{})))
}

// The plan of a label says how many ranges it has afterward: a file that adds one takes none away.
func TestThePlanOfALabel(t *testing.T) {
	b := newBench(t)
	b.load("labels", "label,range\nVoice,192.0.2.0/25\nVoice,192.0.2.128/26\n")
	i := b.planOf(b.operator, "labels", "label,range\nVoice,198.51.100.0/24\n", false)
	if r := i.Plan.Rows[0]; r.Before["ranges"] != "2" || r.After["ranges"] != "3" || r.After["ranges added"] != "198.51.100.0/24" {
		t.Errorf("%+v", r)
	}
}

// One mistake stops all of a file, also one that only the data in flo shows.
func TestOneMistakeStopsAll(t *testing.T) {
	b := newBench(t)
	b.load("sites", sitesFile)
	i := b.planOf(b.admin, "routers", "name,address,site\nr1,192.0.2.1,S01\nr2,192.0.2.2,S99\nr3,,S01\n", false)
	if i.State != "refused" || len(i.Plan.Mistakes) != 2 || i.Plan.Mistakes[0].Line != 3 || i.Plan.Mistakes[0].Field != "site" || i.Plan.Mistakes[1].Line != 4 {
		t.Fatalf("%s %+v", i.State, i.Plan.Mistakes)
	}
	if _, err := b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{}); codeOf(err) != "not_planned" {
		t.Errorf("a file with mistakes was applied: %v", err)
	}
	if b.count("SELECT count(*) FROM router") != 0 {
		t.Error("half a file was imported")
	}
}

// The data can change between the plan and the yes. Then nothing of the file is taken.
func TestAPlanThatNoLongerFits(t *testing.T) {
	b := newBench(t)
	b.load("sites", sitesFile)
	i := b.planOf(b.admin, "routers", "name,address,site\nr1,192.0.2.1,S01\nr2,192.0.2.2,S02\n", false)
	id := int64(b.count("SELECT id FROM site WHERE code = 'S02'"))
	must(t, b.store.Sites.Delete(b.ctx, b.admin, id, 1))
	if _, err := b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{}); codeOf(err) != "not_possible" {
		t.Errorf("got %v", err)
	}
	if b.count("SELECT count(*) FROM router") != 0 || b.text("SELECT state FROM import WHERE id = $1", i.Id) != "planned" {
		t.Error("half a file was imported")
	}
}

func TestAFileAsksBeforeItReplacesAnEdit(t *testing.T) {
	b := newBench(t)
	b.load("sites", sitesFile)
	b.load("ranges", "prefix,site,organization\n192.0.2.0/25,S01,\n")
	must(t, second(b.store.Change(b.ctx, b.admin, false, func(ctx context.Context, tx *settings.Tx) error {
		return tx.EditEntry(ctx, "192.0.2.0/25", func(e *apitypes.RangeEntryInput) { e.Site = "S02" })
	})))
	i := b.planOf(b.admin, "ranges", "prefix,site\n192.0.2.0/25,S01\n192.0.2.128/25,S01\n", false)
	if len(i.Plan.Questions) != 1 || i.Plan.Questions[0].WinnerValue != "S02" || i.Plan.Questions[0].LoserValue != "S01" || i.Plan.Added != 1 || i.Plan.Changed != 0 {
		t.Fatalf("%+v", i.Plan)
	}
	_, err := b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{})
	must(t, err)
	if got := b.text("SELECT site FROM range_entry WHERE prefix = '192.0.2.0/25'"); got != "S02" {
		t.Errorf("the edit is gone: %s", got)
	}
	i = b.planOf(b.admin, "ranges", "prefix,site\n192.0.2.0/25,S01\n", false)
	_, err = b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{ReplaceEdits: true})
	must(t, err)
	if got := b.text("SELECT site FROM range_entry WHERE prefix = '192.0.2.0/25'"); got != "S01" {
		t.Errorf("a person said yes, and the site is still %s", got)
	}
}

// An empty field keeps what is there, the word none clears it, and only a whole file takes rows away.
func TestRangesOfAFile(t *testing.T) {
	b := newBench(t)
	b.load("sites", sitesFile)
	b.load("organizations", "code,name,parent\nops-field,Field operations,ops\nops,Operations,\n")
	b.load("ranges", "prefix,site,scope,class,organization,function,tags,reason\n192.0.2.0/25,S01,private,,ops,voice,region=west;owner=it,first\n192.0.2.128/25,S01,,,,,,\n198.51.100.0/24,,,,ops,,,\n")
	b.load("ranges", "prefix,site,organization,tags\n192.0.2.0/25,,none,owner=facilities\n")
	r := b.rangeOf("192.0.2.0/25")
	if r == nil || r.Organization != 0 || r.Function != "voice" || r.Tags["owner"] != "facilities" || r.Tags["region"] != "west" || r.Scope != model.ScopePrivate {
		t.Fatalf("%+v", r)
	}
	i := b.planOf(b.admin, "ranges", "prefix,organization\n198.51.100.0/24,ops\n", false)
	if i.Plan.Same != 1 || !slices.ContainsFunc(i.Plan.Effect.Warnings, func(w string) bool {
		return strings.Contains(w, "outside the enterprise") && strings.Contains(w, "198.51.100.0/24")
	}) {
		t.Errorf("no warning about a public range of nobody: %+v", i.Plan.Effect)
	}
	i = b.planOf(b.admin, "ranges", "prefix,organization\n198.51.100.0/24,ops\n", true)
	if i.Plan.Removed != 2 || !strings.Contains(i.NeedsApproval, "2 of 3 ranges") || !strings.Contains(i.NeedsApproval, "S01") {
		t.Errorf("%+v %q", i.Plan, i.NeedsApproval)
	}
}

func TestWatchedRangesOfAFile(t *testing.T) {
	b := newBench(t)
	b.load("ranges", "prefix,class,reason,expires\n203.0.113.200/32,threat,an attack,2030-01-31\n")
	if b.count("SELECT count(*) FROM range_entry") != 0 || b.count("SELECT count(*) FROM watch_range WHERE class = 'threat' AND owner = 'ranges.csv' AND source = 'csv' AND reason = 'an attack'") != 1 {
		t.Error("a threat range is not where it belongs")
	}
	if b.count("SELECT count(*) FROM job WHERE kind = 'backward-search'") != 1 {
		t.Error("nobody looks for earlier contact")
	}
	// With another fact the range is known from elsewhere, and everybody sees it (D-32). The import says so.
	hidden := func(prefix string) bool {
		return slices.ContainsFunc(b.published().Ranges, func(r model.Range) bool { return r.Prefix == netip.MustParsePrefix(prefix) && r.WatchOnly })
	}
	i := b.load("ranges", "prefix,scope,class,reason\n203.0.113.32/28,internet,threat,case 17\n203.0.113.16/28,,threat,case 18\n")
	said := strings.Join(i.Plan.Effect.Warnings, " ")
	if !hidden("203.0.113.200/32") || !hidden("203.0.113.16/28") || hidden("203.0.113.32/28") || !strings.Contains(said, "Everybody sees these ranges") || !strings.Contains(said, "203.0.113.32/28") || strings.Contains(said, "203.0.113.16/28") {
		t.Errorf("the import says %q", said)
	}
	i = b.planOf(b.admin, "ranges", "prefix,class\n203.0.113.200/32,threat\n203.0.113.32/28,threat\n203.0.113.16/28,threat\n", true)
	if i.Plan.Same != 3 {
		t.Errorf("%+v", i.Plan)
	}
}

// A file waits for its check while its account goes. Nobody is there any more in whose name flo could go on.
func TestAFileOfAnAccountThatIsGone(t *testing.T) {
	b := newBench(t)
	for _, column := range []string{"disabled_at", "deleted_at"} {
		i, err := b.Create(b.ctx, b.admin, inputOf("sites", sitesFile))
		must(t, err)
		must(t, second(b.db.Exec(b.ctx, "UPDATE account SET "+column+" = now() WHERE id = $1", b.admin.Account)))
		if _, err := b.check(b.ctx, fmt.Appendf(nil, `{"import": %d}`, i.Id), func(float64) {}); codeOf(err) != "not_possible" {
			t.Errorf("%s: the check says %v", column, err)
		}
		must(t, second(b.db.Exec(b.ctx, "UPDATE account SET disabled_at = NULL, deleted_at = NULL WHERE id = $1", b.admin.Account)))
	}
}

func TestLabelsMoveInAWholeFile(t *testing.T) {
	b := newBench(t)
	b.load("labels", "label,range\nVoice,192.0.2.0/25\nVoice,192.0.2.128/26\nContractors,198.51.100.0/24\n")
	if i := b.planOf(b.operator, "labels", "label,range\nContractors,192.0.2.0/25\n", false); i.State != "refused" || i.Plan.Mistakes[0].Line != 2 {
		t.Errorf("a range has two labels: %+v", i.Plan)
	}
	i := b.planOf(b.operator, "labels", "label,range\nvoice,192.0.2.128/26\nContractors,192.0.2.0/25\nContractors,198.51.100.0/24\n", true)
	if i.State != "planned" || i.Plan.Removed != 1 || i.Plan.Changed != 1 {
		t.Fatalf("%s %+v", i.State, i.Plan)
	}
	if _, err := b.Apply(b.ctx, b.operator, i.Id, apitypes.ImportChoice{}); codeOf(err) != "refused" {
		t.Errorf("an operator took a third of the ranges away: %v", err)
	}
	_, err := b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{})
	must(t, err)
	if got := b.text("SELECT string_agg(l.name || ' ' || r.prefix, ', ' ORDER BY r.prefix) FROM label_range r JOIN label l ON l.id = r.label_id"); got != "Contractors 192.0.2.0/25, Voice 192.0.2.128/26, Contractors 198.51.100.0/24" {
		t.Error(got)
	}
}

func TestAnOperatorImportsLabelsOnly(t *testing.T) {
	b := newBench(t)
	if _, err := b.Create(b.ctx, b.operator, apitypes.ImportInput{Kind: "sites", Name: "sites.csv", Content: sitesFile}); codeOf(err) != "refused" {
		t.Errorf("got %v", err)
	}
	i := b.planOf(b.admin, "sites", sitesFile, false)
	if _, err := b.Get(b.ctx, b.operator, i.Id); codeOf(err) != "not_found" {
		t.Errorf("an operator reads an import of sites: %v", err)
	}
	if _, err := b.Apply(b.ctx, b.operator, i.Id, apitypes.ImportChoice{}); codeOf(err) != "refused" {
		t.Errorf("got %v", err)
	}
}

func TestOlderFlowsKeepTheOlderServer(t *testing.T) {
	b := newBench(t)
	b.load("sites", sitesFile)
	const head = "application,protocol,public_address,public_port,server_address,server_port,site\n"
	b.load("published-servers", head+"Portal,tcp,198.51.100.80,443,192.0.2.215,8443,DC1\n")
	b.load("published-servers", head+"Portal,tcp,198.51.100.80,443,192.0.2.216,8443,\n")
	if got := b.text("SELECT string_agg(host(server_address) || ' ' || upper_inf(valid), ', ' ORDER BY lower(valid)) FROM published_server"); got != "192.0.2.215 false, 192.0.2.216 true" {
		t.Error(got)
	}
}

// An operator ends a server with a time in to. A file that says something new about the server does not take that away.
func TestAnImportKeepsTheEndOfAServer(t *testing.T) {
	b := newBench(t)
	b.load("sites", sitesFile)
	const row = "application,protocol,public_address,public_port,server_address,server_port,site\nPortal,tcp,198.51.100.80,443,192.0.2.215,8443,"
	b.load("published-servers", row+"\n")
	end := time.Now().UTC().Add(7 * 24 * time.Hour).Truncate(time.Second)
	_, _, err := b.store.PublishedServers.Update(b.ctx, b.operator, int64(b.count("SELECT id FROM published_server")), 1, apitypes.PublishedServerInput{
		Name: "Portal", Protocol: 6, PublicAddress: "198.51.100.80", PublicPort: 443, ServerAddress: "192.0.2.215", ServerPort: 8443, To: end}, false)
	must(t, err)
	b.load("published-servers", row+"DC1\n")
	if n := b.count("SELECT count(*) FROM published_server p JOIN site s ON s.id = p.site_id WHERE s.code = 'DC1' AND upper(p.valid) = $1", end); n != 1 {
		t.Error("the server lost its end: " + b.text("SELECT valid::text FROM published_server"))
	}
}

// Without the word whole nothing goes. With it, what is still in use stops the import.
func TestAWholeFileRemoves(t *testing.T) {
	b := newBench(t)
	b.network()
	i := b.planOf(b.admin, "sites", "code\nS01\nS02\n", true)
	if i.State != "planned" || i.Plan.Removed != 1 {
		t.Fatalf("%+v", i.Plan)
	}
	i = b.planOf(b.admin, "sites", "code\nS02\nDC1\n", true)
	if i.State != "refused" || !strings.Contains(i.Plan.Mistakes[0].Message, "still used by") {
		t.Errorf("%s %+v", i.State, i.Plan.Mistakes)
	}
}

// The files that flogen writes for a network of 100 sites give the settings that flogen has.
func TestTheFilesOfAWholeNetwork(t *testing.T) {
	b := newBench(t)
	s, err := flogen.Load(filepath.Join("..", "..", "testdata", "scenarios", "import.toml"))
	must(t, err)
	r, dir := &flogen.Run{Scenario: s}, t.TempDir()
	must(t, r.Prepare())
	must(t, r.Network.WriteFiles(dir))
	for _, kind := range []string{"sites", "organizations", "routers", "interfaces", "circuits", "ranges", "labels"} {
		file, err := os.ReadFile(filepath.Join(dir, kind+".csv"))
		must(t, err)
		b.load(kind, string(file))
	}
	want, err := model.ReadSettings(filepath.Join(dir, model.SettingsFile))
	must(t, err)
	got := b.published()
	if len(got.Sites) != len(want.Sites) || len(got.Routers) != len(want.Routers) || len(got.Interfaces) != len(want.Interfaces) || len(got.Circuits) != len(want.Circuits) || len(got.Organizations) != len(want.Organizations) {
		t.Errorf("%d sites, %d routers, %d interfaces, %d circuits", len(got.Sites), len(got.Routers), len(got.Interfaces), len(got.Circuits))
	}
	facts := func(s *model.Settings) map[string]string {
		site := map[uint32]string{model.SiteOutside: "outside", model.SiteUnknown: "unknown"}
		for _, x := range s.Sites {
			site[x.ID] = x.Code
		}
		out := map[string]string{}
		for _, r := range s.Ranges {
			if r.Class.Restricted() { // the watch list adds its class to the usual one, and flogen writes it alone
				r.Class &^= model.ClassInternet
			}
			out[r.Prefix.String()] = site[r.Site] + " " + r.Scope.String() + " " + r.Class.String() + " " + r.Function
		}
		return out
	}
	have, n := facts(got), 0
	for prefix, says := range facts(want) {
		if have[prefix] != says {
			if n++; n < 10 {
				t.Errorf("%s is %q, want %q", prefix, have[prefix], says)
			}
		}
	}
}

func second[T any](_ T, err error) error { return err }
