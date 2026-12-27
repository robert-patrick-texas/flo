package connect

import (
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	asCSV = "\ufeffas,prefix,name\n# made up\n64500,192.0.2.0/24,Example One\n64501,2001:db8::/32,'=Example Two\n64500,198.51.100.0/24,\n"
	asTSV = "192.0.2.0\t192.0.2.191\t64500\tUS\tEXAMPLE-ONE - Example One, Inc.\n192.0.2.192\t198.51.99.255\t0\tNone\tNot routed\n198.51.100.0\t198.51.100.255\t64501\tDE\tEXAMPLE-TWO\n2001:db8::\t2001:db8:ffff:ffff:ffff:ffff:ffff:ffff\t64501\tDE\tEXAMPLE-TWO\n"
)

func asText(rows []model.ASRange) (out []string) {
	for _, r := range rows {
		out = append(out, fmt.Sprint(r.Prefix, " ", r.AS, " ", r.Name))
	}
	return out
}

func TestReadAS(t *testing.T) {
	for _, c := range []struct {
		name, text string
		want       []string
	}{
		{"the CSV of flo", asCSV, []string{"192.0.2.0/24 64500 Example One", "2001:db8::/32 64501 =Example Two", "198.51.100.0/24 64500 Example One"}},
		{"iptoasn.com", asTSV, []string{"192.0.2.0/25 64500 EXAMPLE-ONE - Example One, Inc.", "192.0.2.128/26 64500 EXAMPLE-ONE - Example One, Inc.", "198.51.100.0/24 64501 EXAMPLE-TWO", "2001:db8::/32 64501 EXAMPLE-TWO"}},
	} {
		path := filepath.Join(t.TempDir(), "as.gz")
		if err := os.WriteFile(path, packed(t, []byte(c.text)), 0o600); err != nil {
			t.Fatal(err)
		}
		in, err := New(Source{Kind: "as-data", Name: "AS data", Address: path}, nil)
		if err != nil {
			t.Fatal(err)
		}
		got, err := in.ReadSource(t.Context())
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		same(t, c.name, asText(got.AS), c.want)
	}
}

func TestReadASRefuses(t *testing.T) {
	for name, c := range map[string]struct{ text, want string }{
		"empty":                 {"", "must name the columns prefix, as, name"},
		"only a head":           {"prefix,as\n", "has no row"},
		"a key and not a table": {"SECRET=\n", "a name that flo does not know"},
		"a missing column":      {"prefix,name\n192.0.2.0/24,x\n", "the column as is missing"},
		"a wrong prefix":        {"prefix,as\n192.0.2.0/24,1\nSECRET,1\n", "line 3: the prefix is not a range"},
		"a wrong AS":            {"prefix,as\n192.0.2.0/24,SECRET\n", "line 2: the column as has no AS number"},
		"a wide prefix":         {"prefix,as\n0.0.0.0/0,1\n", "line 2: the prefix holds half of all addresses"},
		"a long row":            {"prefix,as,name\n192.0.2.0/24,1," + strings.Repeat("x", 2*maxRow) + "\n", "the row after line 1 is longer than 64 KB"},
		"a column twice":        {"prefix,as,as\n192.0.2.0/24,1,2\n", "names the column as twice"},
		"a wrong range":         {asTSV + "SECRET\t192.0.2.1\t1\tUS\tx\n", "line 5 has no range of addresses"},
		"a line cut short":      {asTSV + "192.0.2.0\t192.0", "line 5 does not have five fields"},
	} {
		_, err := ReadAS(strings.NewReader(c.text))
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	few := &asRows{names: map[uint32]string{}, most: 2}
	if err := readASSheet(strings.NewReader(asCSV), few); err == nil || !strings.Contains(err.Error(), "more than 2 rows") {
		t.Errorf("too many rows: %v", err)
	}
}

// endless gives the same text again and again, and counts how much was read.
type endless struct {
	text string
	read int
}

func (e *endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = e.text[(e.read+i)%len(e.text)]
	}
	e.read += len(p)
	return len(p), nil
}

// A quote that never closes makes one row of the whole file.
func TestALongRowIsNotReadWhole(t *testing.T) {
	rest := &endless{text: "x"}
	_, err := ReadAS(io.MultiReader(strings.NewReader("prefix,as,name\n192.0.2.0/24,64500,\""), rest))
	if err == nil || !strings.Contains(err.Error(), "longer than 64 KB") || rest.read > 2*maxRow {
		t.Errorf("%v after %d bytes", err, rest.read)
	}
}

func TestAnASHasOneCleanName(t *testing.T) {
	r := &asRows{names: map[uint32]string{}, most: 10}
	for _, name := range []string{"", "First\x1b[31m ", "Second", strings.Repeat("é", 150)} {
		if err := r.add(1, name, netip.MustParsePrefix("192.0.2.0/24")); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.rows[3].Name; got != "First\ufffd[31m" || r.names[1] != got {
		t.Errorf("the name is %q", got)
	}
	if err := r.add(2, strings.Repeat("é", 150), netip.MustParsePrefix("198.51.100.0/24")); err != nil || len(r.names[2]) != maxASName {
		t.Errorf("a long name has %d bytes, %v", len(r.names[2]), err)
	}
}
