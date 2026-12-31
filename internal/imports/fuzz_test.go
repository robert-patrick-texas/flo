package imports

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// FuzzCSV: whatever a file holds, reading it ends, names a limited number of mistakes, and gives nothing with a wrong first line.
func FuzzCSV(f *testing.F) {
	for kind, text := range map[string]string{
		"sites":             "code,name,region,kind,latitude,longitude\nS01,Site 1,East,field,40.71,-74.01\n",
		"organizations":     "code,name,parent\nOPS,Operations,\n",
		"ranges":            "prefix,site,scope,organization,tags\n2001:db8:1::/48,S01,registered-internal,OPS,floor=2\n",
		"routers":           "name,address,site,position,interfaces_from\ns01-wan-r01,198.51.100.1,S01,site-edge,snmp\n",
		"labels":            "label,range\nGuests,198.51.100.0/24\n",
		"interfaces":        "router,name,role,addresses\ns01-wan-r01,Gi0/0/0,hosts,198.51.100.1;fe80::1\n",
		"circuits":          "name,router,interface,rate_in,rate_out\nS01 main,s01-wan-r01,Gi0/0/0,100M,100M\n",
		"published-servers": "application,protocol,public_address,public_port,server_address,server_port\nPortal,tcp,203.0.113.5,443,198.51.100.5,8443\n",
		"servers":           "server,address,protocol,ports,public\nPortal,2001:db8:d001::5,tcp,443 8000-8100,same\n",
	} {
		if d := readCSV(kind, []byte(text)); len(d.Mistakes) > 0 {
			f.Errorf("the example of %s: %+v", kind, d.Mistakes)
		}
		f.Add(kind, text)
	}
	f.Add("sites", "\ufeffcode,code\n\"")
	f.Fuzz(func(t *testing.T, kind, text string) {
		if readers[kind] == nil {
			return
		}
		d := readCSV(kind, []byte(text))
		if len(d.Mistakes) > maxMistakes {
			t.Errorf("%d mistakes", len(d.Mistakes))
		}
		head, _, _ := strings.Cut(text, "\n")
		if !strings.Contains(strings.ToLower(head), model.CSVColumns[kind][0]) && !slices.Contains([]string{"", "#", "\r"}, head[:min(1, len(head))]) && len(d.Mistakes) == 0 {
			t.Errorf("no mistake in a file that begins with %q", head)
		}
	})
}

// FuzzBundle: a bundle is read or refused, and never both.
func FuzzBundle(f *testing.F) {
	files, err := filepath.Glob(filepath.Join(examples, "valid", "*.json"))
	if err != nil || len(files) == 0 {
		f.Fatal(files, err)
	}
	for _, path := range files {
		whole, err := os.ReadFile(path)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(string(whole))
	}
	f.Add(`{"contract":"` + bundleFormat + `","mode":"full"}`)
	f.Fuzz(func(t *testing.T, text string) {
		if d, err := readBundle([]byte(text)); (d == nil) == (err == nil) {
			t.Errorf("it gives %v and %v", d, err)
		}
	})
}
