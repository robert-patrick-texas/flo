package cli

import (
	"net/http"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo"
)

// A server is known by its name, and flo prints that name itself.
func TestAHostNameInPlaceOfAnAddress(t *testing.T) {
	paths := ""
	parsed := func(field, values string) routes {
		paths = ""
		return routes{"*": func(_ http.ResponseWriter, r *http.Request) { paths += r.URL.Path + "\n" },
			"POST /search/parse": says(200, `{"terms":[{"field":"`+field+`","op":"is","values":[`+values+`]}],"chips":[],"mistakes":[]}`)}
	}
	for command, path := range map[string]string{"server": "/servers/198.18.0.10\n", "explain": "/explain/address/198.18.0.10\n"} {
		if _, errOut, code := runOver(t, parsed("host", `"198.18.0.10"`), "", "", command, "s01-ws-010"); code != ExitOK || !strings.Contains(paths, path) {
			t.Errorf("flo %s ends with %d (%s) and asks %s", command, code, errOut, paths)
		}
		_, errOut, _ := runOver(t, parsed("host", `"198.18.0.10","2001:db8::10"`), "", "", command, "s01-ws-010")
		holds(t, command, errOut, "Name one of them: 198.18.0.10, 2001:db8::10")
		_, errOut, _ = runOver(t, parsed("site", `"101"`), "", "", command, "S01")
		holds(t, command, errOut, `"S01" is not an address or the name of a host`)
	}
}

// Two periods that share hours hide what grew, and an empty ranking says why it is empty.
func TestWhatAComparisonSays(t *testing.T) {
	answer := func(before string) routes {
		return routes{"POST /query": says(200, `{"info":{"from":"2026-12-20T00:00:00Z","to":"2026-12-27T00:00:00Z","coverage":{"status":"complete","share":1}},"rows":[],"rest":{"count":11},"total":{},
			"before":{"from":"`+before+`T00:00:00Z","to":"2026-12-26T00:00:00Z","coverage":{"status":"complete","share":1}}}`)}
	}
	out, _, _ := runOver(t, answer("2026-12-19"), "", "", "compare", "apps", "--last", "7d", "--with", "yesterday", "--order", "grew")
	holds(t, "compare", out, "The two periods share hours", "Nothing here grew.")
}

func TestAnEmptySearchBySizeSaysWhy(t *testing.T) {
	own := routes{"POST /search/parse": says(200, `{"terms":[{"field":"seconds","op":"over","values":["3600"]}],"chips":[],"mistakes":[]}`), "POST /flows": says(200, `{"items":[],"info":{"coverage":{"status":"complete"}}}`)}
	out, _, _ := runOver(t, own, "", "", "flows", "--search", ">1h")
	holds(t, "flows", out, "Nothing matches.", "For whole conversations: flo conversations")
}

// The version of this program is most wanted when the server is broken.
func TestTheVersionWithoutAServer(t *testing.T) {
	for _, form := range []string{"table", "json", "csv"} {
		out, errOut, code := runOver(t, routes{"GET /version": says(503, `{"status":503,"title":"no"}`)}, "", "", "version", "-o", form)
		if !strings.Contains(out, flo.Version()) || errOut == "" || code == ExitOK {
			t.Errorf("%s: %d, %q, %q", form, code, out, errOut)
		}
	}
}

// 0 is what a silent router has.
func TestARateIsNotZero(t *testing.T) {
	for v, want := range map[float64]string{0: "0", 0.0417: "0.04", 0.001: "<0.01", 12345.6: "12,346"} {
		if got := showRate(v); got != want {
			t.Errorf("%v is %q, want %q", v, got, want)
		}
	}
}

func TestTheHelpOfASourceNamesNoFile(t *testing.T) {
	for kind, want := range map[string]string{"as-data": "It takes no file", "hirdir": "Without a file"} {
		out, _, _ := runMock(t, "", "import", kind, "--help")
		holds(t, kind, out, want)
	}
}

// flo holds no name, and may hold that there is none for some hosts. An admin who mended a zone wants flo to ask about those again.
func TestClearingWhenNoHostHasAName(t *testing.T) {
	asked := ""
	own := routes{"POST /host-names/clear": func(w http.ResponseWriter, r *http.Request) {
		asked += r.URL.RawQuery + "\n"
		says(200, `{"names":0}`)(w, r)
	}}
	out, errOut, code := runOver(t, own, "", "", "names", "clear", "--yes")
	if code != ExitOK || asked != "dry_run=true\n\n" {
		t.Errorf("flo ends with %d (%s) and asks %q", code, errOut, asked)
	}
	holds(t, "names clear", out, "0 looked-up names", "no name")
}
