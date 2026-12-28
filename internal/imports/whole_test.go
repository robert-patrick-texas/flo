package imports

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// Only a file of ranges can say which ranges are watched.
func TestAFileOfAnotherKindKeepsTheWatchList(t *testing.T) {
	b := newBench(t)
	b.network()
	b.load("ranges", "prefix,class\n203.0.113.200/32,threat\n203.0.113.64/27,watched\n")
	for kind, file := range map[string]string{"sites": sitesFile, "circuits": linesFile, "routers": routersFile, "sites, only the first line": "code\n"} {
		kind, _, _ = strings.Cut(kind, ",")
		if p := b.planOf(b.admin, kind, file, true).Plan; p.Removed != 0 {
			t.Errorf("the file of %s removes %+v", kind, p.Rows)
		}
	}
	p := b.planOf(b.admin, "ranges", "prefix,class\n203.0.113.200/32,threat\n", true).Plan
	if p.Removed != 1 || p.Rows[0].Object != "watched range 203.0.113.64/27" {
		t.Errorf("a whole file of ranges removes %+v", p.Rows)
	}
	if p := b.planOf(b.admin, "ranges", "prefix,site\n198.18.1.0/24,S01\n", true).Plan; p.Removed != 2 {
		t.Errorf("a whole file without watched ranges removes %+v", p.Rows)
	}
}

// All mistakes of a file stand in one plan: those of the reader, and those that the data in flo shows.
func TestAllMistakesAtOnce(t *testing.T) {
	b := newBench(t)
	b.network()
	many := ""
	for n := range 6000 {
		many += fmt.Sprintf("Huge,198.18.%d.%d\n", n/128, n%128*2)
	}
	for _, x := range []struct{ kind, file, want string }{
		{"routers", "name,address,site,position\nr1,192.0.2.300,S01,\nr2,192.0.2.1,S01,\nr3,192.0.2.7,S01,edge\nr4,192.0.2.8,S99,\n", "2 address, 3 address, 4 position, 5 site"},
		{"ranges", "prefix,site\n192.0.2.5/25,S01\n198.18.1.0/24,NOPE\n198.18.2.0/24,NOPE\n", "2 prefix, 3 site, 4 site"},
		{"sites", "code,kind\nS01,office\n", "2 kind"}, // the sites that it does not name are still used, and that is not said now
		{"published-servers", "application,protocol,public_address,public_port,server_address,server_port,site\nA,tcp,x,443,192.0.2.5,443,\nB,tcp,198.51.100.80,443,192.0.2.5,443,S99\n", "2 public_address, 3 site"},
		// What the form refuses too. The mistake has the name of the column.
		{"published-servers", "application,protocol,public_address,public_port,server_address,server_port\nA,tcp,198.51.100.80,0,192.0.2.5,8443\nB,47,198.51.100.80,8,192.0.2.5,8\nC,tcp,198.51.100.81,443,2001:db8::5,443\nD,0,198.51.100.82,0,192.0.2.5,0\n", "2 public_port, 3 public_port, 4 server_address, 5 protocol"},
		{"published-servers", "application,protocol,public_address,public_port,server_address,server_port\n" + strings.Repeat("A", 300) + ",tcp,198.51.100.80,443,192.0.2.5,443\n", "2 application"},
		{"organizations", "code,name,parent\nc3,Example,c3\n", "2 parent"},
		{"labels", "label,range\n" + many, "2 range"},
		{"labels", "label,range\nA,192.0.2.0/25\nB,192.0.2.0/25\n,192.0.2.128/25\n", "3 range, 4 label"},
	} {
		i := b.planOf(b.admin, x.kind, x.file, true)
		var got []string
		for _, m := range i.Plan.Mistakes {
			got = append(got, fmt.Sprint(m.Line, " ", m.Field))
		}
		if strings.Join(got, ", ") != x.want || i.State != "refused" {
			t.Errorf("%s: %s, want %s: %+v", x.kind, got, x.want, i.Plan.Mistakes)
		}
	}
	if b.count("SELECT count(*) FROM router") != 2 {
		t.Error("a file with mistakes was imported")
	}
}

func TestOneIndexForTwoInterfaces(t *testing.T) {
	d := readCSV("interfaces", []byte("router,name,index\nr1,Te1,771\nr1,Te2,771\nr2,Te1,771\nr1,Te3,\nr1,Te4,\n"))
	if len(d.Mistakes) != 1 || d.Mistakes[0].Line != 3 || d.Mistakes[0].Field != "index" || !strings.Contains(d.Mistakes[0].Message, "line 2 too") {
		t.Errorf("%+v", d.Mistakes)
	}
}

// An interface has one circuit, and two of them can change places in one file.
func TestTwoCircuitsOnOneInterface(t *testing.T) {
	b := newBench(t)
	b.network()
	const head = "name,router,interface,rate_in,rate_out\n"
	i := b.planOf(b.admin, "circuits", head+"C4,s01-wan-r01,Te0/0/0,1G,1G\n", false)
	if i.State != "refused" || i.Plan.Mistakes[0].Line != 2 || !strings.Contains(i.Plan.Mistakes[0].Message, "S01 main and C4") {
		t.Errorf("%s %+v", i.State, i.Plan.Mistakes)
	}
	b.load("circuits", head+"C4,s01-wan-r01,Te0/0/1,1G,1G\n")
	b.load("circuits", head+"S01 main,s01-wan-r01,Te0/0/1,1G,1G\nC4,s01-wan-r01,Te0/0/0,1G,1G\n")
	if i := b.planOf(b.admin, "circuits", head+"C5,s01-wan-r01,Te0/0/0,1G,1G\nS01 main,s01-wan-r01,Te0/0/1,1G,1G\n", true); i.State != "planned" {
		t.Errorf("C5 cannot take the place of C4: %+v", i.Plan.Mistakes)
	}
}

func TestNamesInAnotherCase(t *testing.T) {
	b := newBench(t)
	b.network()
	i := b.load("sites", "code,region\nS03,WEST\nS04,South\nS05,south\n")
	if b.count("SELECT count(*) FROM region") != 3 || len(i.Plan.Effect.Warnings) != 1 || !strings.HasSuffix(i.Plan.Effect.Warnings[0], ": South.") {
		t.Errorf("%q", i.Plan.Effect.Warnings)
	}
	for kind, file := range map[string]string{"sites": "code,region\nS01,WEST\n", "routers": "name,address,site,location\ns01-wan-r01,192.0.2.1,S01,ROOM 1\n"} {
		if p := b.planOf(b.admin, kind, file, false).Plan; p.Same != 1 || p.Changed != 0 {
			t.Errorf("%s: %+v", kind, p.Rows)
		}
	}
	b.load("routers", "name,address,site,location\nr9,192.0.2.9,S01,ROOM 1\n")
	b.load("circuits", "name,router,interface,rate_in,rate_out\ns01 MAIN,,,1G,1G\n")
	if b.count("SELECT count(*) FROM location") != 1 || b.count("SELECT count(*) FROM circuit") != 1 {
		t.Error("a name in another case made a second thing")
	}
}

// A file of ranges follows the rules of the form.
func TestTheWordsOfARange(t *testing.T) {
	for column, value := range map[string]string{"expires": "0000-01-01", "tags": "a=" + strings.Repeat("x", 201), "function": strings.Repeat("x", 65), "reason": strings.Repeat("x", 501)} {
		if d := readCSV("ranges", []byte("prefix,"+column+"\n198.18.1.0/24,"+value+"\n")); len(d.Mistakes) != 1 || d.Mistakes[0].Line != 2 || d.Mistakes[0].Field != column {
			t.Errorf("%s: %+v", column, d.Mistakes)
		}
	}
	for _, function := range []string{"\"a\nb\"", "a\u202eb"} {
		if d := readCSV("ranges", []byte("prefix,function\n198.18.1.0/24,"+function+"\n")); len(d.Mistakes) != 1 {
			t.Errorf("%q: %+v", function, d.Mistakes)
		}
	}
	tags := ""
	for n := range 51 {
		tags += fmt.Sprintf("k%d=v;", n)
	}
	if d := readCSV("ranges", []byte("prefix,tags\n198.18.1.0/24,"+tags+"\n")); len(d.Mistakes) != 1 {
		t.Errorf("51 tags: %+v", d.Mistakes)
	}
}

func TestARangeThatHasExpired(t *testing.T) {
	b := newBench(t)
	b.load("sites", sitesFile)
	i := b.planOf(b.admin, "ranges", "prefix,site,expires\n198.18.7.0/24,S01,2025-06-30\n198.18.8.0/24,S01,2099-06-30\n", false)
	if w := i.Plan.Effect.Warnings; len(w) != 1 || !strings.HasSuffix(w[0], "no effect: 198.18.7.0/24.") {
		t.Errorf("%q", w)
	}
}

// A download that was cut short waits for an admin.
func TestASData(t *testing.T) {
	b := newBench(t)
	var id int64
	must(t, b.db.QueryRow(b.ctx, "INSERT INTO source (kind, name, address, every_minutes) VALUES ('as-data', 'ASN', '/example/as.csv', 60) RETURNING id").Scan(&id))
	read := func(ranges int) *apitypes.Import {
		in := &model.Import{}
		for n := range ranges {
			in.AS = append(in.AS, model.ASRange{Prefix: netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 18, byte(n), 0}), 24), AS: uint32(64500 + n%20), Name: fmt.Sprint("Example ", n%20)})
		}
		s := &Source{ID: id, Kind: "as-data", Name: "ASN"}
		said := &stored{Import: in}
		_, good, err := b.take(b.ctx, s, said, false)
		must(t, err)
		must(t, b.ran(b.ctx, id, good, "", nil))
		return b.newest()
	}
	if i := read(100); i.State != "applied" {
		t.Fatalf("%s %q", i.State, i.NeedsApproval)
	}
	if s, err := b.store.Sources.List(b.ctx, audit.System, settings.Filter{By: map[string]any{"kind": "as-data"}}); err != nil || s.Items[0].Objects != 20 {
		t.Errorf("%v %+v", err, s)
	}
	i := read(10)
	if i.State != "planned" || !strings.Contains(i.NeedsApproval, "90 of 100 ranges") || i.Plan.Rows[0].Before["ranges"] != "100" || b.count("SELECT count(*) FROM as_name") != 20 {
		t.Fatalf("%s %q %+v", i.State, i.NeedsApproval, i.Plan.Rows)
	}
	_, err := b.Apply(b.ctx, b.admin, i.Id, apitypes.ImportChoice{})
	must(t, err)
	if b.count("SELECT count(*) FROM as_name") != 10 {
		t.Error("an admin said yes, and the old list is still in use")
	}
	files, _ := filepath.Glob(filepath.Join(b.folder, asPrefix+"*")) // the flows may still need the older one
	for _, f := range files {
		must(t, os.Remove(filepath.Join(b.folder, filepath.Base(f))))
	}
	if i := read(9); i.State != "applied" {
		t.Errorf("without a file in use: %s %q", i.State, i.NeedsApproval)
	}
}

func TestTheLastGoodRunOfFiles(t *testing.T) {
	b := newBench(t)
	b.planOf(b.admin, "sites", sitesFile, false)
	const good = "SELECT count(*) FROM source WHERE kind = 'csv' AND last_good_at IS NOT NULL AND last_run_at IS NOT NULL"
	if b.count(good) != 0 {
		t.Error("a plan is no run")
	}
	if b.load("sites", sitesFile); b.count(good) != 1 {
		t.Error("the files were imported, and nothing says so")
	}
}

// The first file of a firewall makes the source that holds what it says.
func TestAFileOfAFirewall(t *testing.T) {
	b := newBench(t)
	b.o.Files = map[string]func(context.Context, []byte) (*model.Import, error){"palo-alto": func(_ context.Context, content []byte) (*model.Import, error) {
		if string(content) != "{}" {
			t.Errorf("the file came as %q", content)
		}
		return &model.Import{Ranges: []model.SourceRange{{Prefix: netip.MustParsePrefix("198.51.100.0/26"), Scope: new(model.ScopeFirewallNAT)}}}, nil
	}}
	b.load("palo-alto", "{}")
	b.load("palo-alto", "\ufeff{}") // from an editor that marks a file as UTF-8
	if got := b.text("SELECT string_agg(s.name || ' ' || s.address || e.prefix, ', ') FROM range_entry e JOIN source s ON s.id = e.source_id"); got != "palo-alto (files) 198.51.100.0/26" {
		t.Errorf("the firewall brought %q", got)
	}
}

// An editor can put the mark of UTF-8 before the JSON of hirdir. flo keeps it in the file, and reads what is behind it.
func TestABundleWithTheMarkOfAnEditor(t *testing.T) {
	b := newBench(t)
	content := "\ufeff" + example(t, "01")
	i := b.planOf(b.admin, "hirdir", content, false)
	if i.State != "planned" {
		t.Errorf("it is %s: %+v", i.State, i.Plan)
	}
	if _, got, err := b.File(b.ctx, b.admin, i.Id); err != nil || string(got) != content {
		t.Errorf("the file came back changed: %v", err)
	}
}
