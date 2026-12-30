package imports

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func TestEveryKindOfFileHasAReader(t *testing.T) {
	for kind := range model.CSVColumns {
		if kind == "as-data" {
			continue
		}
		if readers[kind] == nil {
			t.Errorf("%s has no reader", kind)
		}
	}
}

// Each bad file names the line, and the column where there is one.
func TestAMistakeNamesItsLine(t *testing.T) {
	for _, x := range []struct {
		kind, file, field, says string
		line                    int64
	}{
		{"sites", "", "", "is empty", 1},
		{"sites", "name\nExample\n", "code", "is missing in the first line", 1},
		{"sites", "code,colour\nS01,red\n", "colour", "is not a column", 1},
		{"sites", "code,code\nS01,S01\n", "code", "twice", 1},
		{"sites", "code,name\nS01,Example\n,Other\n", "code", "is missing", 3},
		{"sites", "code,name\nS01,A\n# a remark\n\ns01,B\n", "code", "line 2 too", 5},
		{"sites", "code,latitude,longitude\nS01,95,0\n", "latitude", "from -90 to 90", 2},
		{"sites", "code,latitude,longitude\nS01,45,\n", "latitude", "go together", 2},
		{"sites", "code,latitude,longitude\nS01,NaN,0\n", "latitude", "not a number", 2},
		{"sites", "code,kind\nS01,office\n", "kind", "is not a", 2},
		{"sites", "code,name\nS01\n", "", "has 1 fields", 2},
		{"sites", "code,name\nS01,\"open\nS02,x\n", "", "is not CSV", 2},
		{"sites", "code,name\nS01,a\nS02,\xff\xfe\n", "", "UTF-8", 3},
		{"routers", "name,address,site\nr1,192.0.2.300,S01\n", "address", "is not an address", 2},
		{"routers", "name,address,site\nr1,192.0.2.1,S01\nr2,192.0.2.1,S01\n", "address", "line 2 too", 3},
		{"interfaces", "router,name,role\nr1,Te0,lan\n", "role", "is not a", 2},
		{"interfaces", "router,name,index\nr1,Te0,4294967296\n", "index", "whole number", 2},
		{"interfaces", "router,name,class\nr1,Te0,threat\n", "class", "extranet", 2},
		{"circuits", "name,router,interface,rate_in,rate_out\nc1,r1,Te0,fast,1G\n", "rate_in", "is not a rate", 2},
		{"circuits", "name,router,interface,rate_in,rate_out,backup\nc1,r1,Te0,1G,1G,maybe\n", "backup", "yes or no", 2},
		{"ranges", "prefix\n192.0.2.5/25\n", "prefix", "192.0.2.0/25", 2},
		{"ranges", "prefix,scope\n192.0.2.0/25,public\n", "scope", "is not a", 2},
		{"ranges", "prefix,class\n192.0.2.0/25,bad\n", "class", "is not a class", 2},
		{"ranges", "prefix,tags\n192.0.2.0/25,west\n", "tags", "key=value", 2},
		{"ranges", "prefix,expires\n192.0.2.0/25,30.06.2027\n", "expires", "2027-06-30", 2},
		{"ranges", "prefix\n192.0.2.0/25\n192.0.2.0-192.0.2.127\n", "prefix", "line 2 too", 3},
		{"labels", "label,range\nA,192.0.2.0/25\nB,192.0.2.0/25\n", "range", "line 2 too", 3},
		{"published-servers", "application,protocol,public_address,public_port,server_address,server_port\nPortal,tls,198.51.100.80,443,192.0.2.5,8443\n", "protocol", "tcp, udp", 2},
		{"hosts", "address,name\n192.0.2.7,a.example.com\n192.0.2.7,b.example.com\n", "address", "line 2 too", 3},
		{"hosts", "address,name\n192.0.2.7,a.example.com\n::ffff:192.0.2.7,a.example.com\n", "address", "line 2 too", 3},
		{"hosts", "address,name\n192.0.2.0/24,a.example.com\n", "address", "is not an address", 2},
		{"hosts", "address,name\n192.0.2.7,two words\n", "name", "is not a name of a host", 2},
		{"hosts", "address,name\n192.0.2.7,=1+1\n", "name", "is not a name of a host", 2},
		{"hosts", "address,name\n192.0.2.7,\n", "name", "is missing", 2},
		{"hosts", "address,name\n,a.example.com\n", "address", "is missing", 2},
		{"hosts", "address\n192.0.2.7\n", "name", "is missing in the first line", 1},
	} {
		d := readCSV(x.kind, []byte(x.file))
		if !slices.ContainsFunc(d.Mistakes, func(m apitypes.FieldProblem) bool {
			return m.Line == x.line && m.Field == x.field && strings.Contains(m.Message, x.says)
		}) {
			t.Errorf("%s %q: want line %d, %s %q, and got %+v", x.kind, x.file, x.line, x.field, x.says, d.Mistakes)
		}
	}
}

func TestAFileHasLimits(t *testing.T) {
	d := readCSV("sites", []byte("code\n"+strings.Repeat("!\n", 2*maxMistakes)))
	if len(d.Mistakes) > maxMistakes {
		t.Errorf("%d mistakes", len(d.Mistakes))
	}
	if d := readCSV("sites", make([]byte, MaxFile+1)); len(d.Mistakes) != 1 || len(d.Sites) != 0 {
		t.Error("a file that is too large was read")
	}
}

func TestValuesOfAFile(t *testing.T) {
	d := readCSV("circuits", []byte("\ufeffname,router,interface,rate_in,rate_out,backup\r\n'=c1,r1,Te0,100M,1.5g,yes\r\nc2,r1,Te1,64000,10G,\r\nc3,r1,Te2,1.5 Gbps,100Mbps,\r\nc4,r1,Te3,10.0 Gbit/s,64000 b/s,\r\n'#c5,r1,Te4,1M,1M,\r\n"))
	if len(d.Mistakes) > 0 || d.Circuits[0].Name != "=c1" || d.Circuits[0].RateIn != 100_000_000 || d.Circuits[0].RateOut != 1_500_000_000 || !*d.Circuits[0].Backup || d.Circuits[1].Backup != nil || d.Circuits[1].RateIn != 64_000 || d.Circuits[4].Name != "#c5" {
		t.Errorf("%+v %+v", d.Circuits, d.Mistakes)
	}
	if a, b := d.Circuits[2], d.Circuits[3]; a.RateIn != 1_500_000_000 || a.RateOut != 100_000_000 || b.RateIn != 10_000_000_000 || b.RateOut != 64_000 {
		t.Errorf("the rates of the form: %+v %+v", a, b)
	}
	for _, wrong := range []string{"bps", "G", "Gbps", "1 Xbps", "1 G G", "-1G"} {
		if d := readCSV("circuits", []byte("name,router,interface,rate_in,rate_out\nc1,r1,Te0,"+wrong+",1G\n")); len(d.Mistakes) != 1 {
			t.Errorf("%q is a rate: %+v", wrong, d.Circuits)
		}
	}
	if d := readCSV("routers", []byte("name,address,site\n192.0.2.77,192.0.2.77,S01\nr2,192.0.2.78,S01\n192.0.2.78,192.0.2.79,S01\n")); len(d.Mistakes) > 0 {
		t.Errorf("a router has an address as its name: %+v", d.Mistakes)
	}
	d = readCSV("ranges", []byte("prefix,site,scope,class,organization,tags,overrule,expires\n192.0.2.10-192.0.2.13,none,none,none,,region=west;owner=none,all,2027-06-30\n"))
	if len(d.Mistakes) > 0 || len(d.entries) != 2 {
		t.Fatalf("%+v %+v", d.entries, d.Mistakes)
	}
	e := d.entries[1]
	if e.Prefix.String() != "192.0.2.12/31" || *e.Site != "" || *e.Scope != 0 || *e.Class != 0 || e.Organization != nil || e.Tags["region"] != "west" || e.Tags["owner"] != "" || e.Overrule != "all" || e.Expires.Year() != 2027 {
		t.Errorf("%+v", e)
	}
}

// A reason or a tag of a watched range can say why it is watched, and everybody can read the ranges.
func TestNothingOfAWatchedRowGoesToTheRanges(t *testing.T) {
	d := readCSV("ranges", []byte("prefix,class,organization,tags,reason\n203.0.113.200/32,threat,,ticket=1234,seen in an attack\n203.0.113.64/27,extranet;watched,partner-a,case=77,look\n"))
	if len(d.Mistakes) > 0 || len(d.entries) != 1 || len(d.watched) != 2 {
		t.Fatalf("%+v %+v %+v", d.entries, d.watched, d.Mistakes)
	}
	if e := d.entries[0]; e.Prefix.String() != "203.0.113.64/27" || *e.Class != model.ClassExtranet || e.Reason != "" || len(e.Tags) != 0 {
		t.Errorf("%+v", e)
	}
	if w := d.watched[0]; w.class != "threat" || w.reason != "seen in an attack ticket=1234" {
		t.Errorf("%+v", w)
	}
}

// The names of interfaces are compared as the other tools do.
func TestNamesOfInterfaces(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "contract", "netops", "contract", "interface-names.json"))
	must(t, err)
	var rule struct {
		Types []struct {
			Canonical string   `json:"canonical"`
			Short     []string `json:"short"`
			Aliases   []string `json:"aliases"`
		} `json:"types"`
		Vectors []struct {
			Given string `json:"given"`
			Key   string `json:"key"`
		} `json:"vectors"`
	}
	must(t, json.Unmarshal(raw, &rule))
	n := 0
	for _, x := range rule.Types {
		for _, s := range slices.Concat(x.Short, x.Aliases) {
			n++
			if shortForms[s] != x.Canonical {
				t.Errorf("%s is %q here, and %s in the contract", s, shortForms[s], x.Canonical)
			}
		}
	}
	if n != len(shortForms) || len(rule.Vectors) == 0 {
		t.Errorf("%d short forms here, and %d in the contract", len(shortForms), n)
	}
	for _, v := range rule.Vectors {
		if got := nameKey(v.Given); got != v.Key {
			t.Errorf("%q gives %q, want %q", v.Given, got, v.Key)
		}
	}
}
