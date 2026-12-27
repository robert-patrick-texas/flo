package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// numbered serves a list of n things, cut into pages as the API does.
func numbered(n int, thing string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		limit, from := 200, 0
		if v := r.URL.Query().Get("limit"); v != "" {
			limit, _ = strconv.Atoi(v) // the test sees a wrong page
		}
		from, _ = strconv.Atoi(r.URL.Query().Get("cursor"))
		var items []string
		for i := from; i < min(from+limit, n); i++ {
			items = append(items, fmt.Sprintf(thing, i+1))
		}
		next := ""
		if from+limit < n {
			next = fmt.Sprintf(`,"next":"%d"`, from+limit)
		}
		fmt.Fprintf(w, `{"items":[%s],"total":%d%s}`, strings.Join(items, ","), n, next)
	}
}

func TestAListOfSettingsIsWhole(t *testing.T) {
	own := routes{"GET /routers": numbered(2345, `{"id":%[1]d,"name":"r%[1]d"}`)}
	out, _, code := runOver(t, own, "", "", "routers", "list", "-o", "jsonl")
	if n := strings.Count(out, "\n"); code != ExitOK || n != 2345 || !strings.Contains(out, `"router":"r2345"`) {
		t.Errorf("%d routers of 2345, and %d", n, code)
	}
	own = routes{"GET /alerts": numbered(312, `{"id":%d}`)}
	out, _, _ = runOver(t, own, "", "", "alerts", "list", "--limit", "5")
	holds(t, "a list that is cut", out, "These are the first 5 of 312. For more, give a larger --limit.")
	out, errOut, _ := runOver(t, own, "", "", "alerts", "list", "--limit", "312", "-o", "csv")
	if n := strings.Count(out, "\n"); n != 313 || errOut != "" {
		t.Errorf("%d lines for 312 alerts, and on standard error %q", n, errOut)
	}
}

// pagesOfRecords serves n records of a kind, and remembers the sizes of the pages.
func pagesOfRecords(t *testing.T, n int, sizes *[]int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Limit  int64
			Cursor string
		}
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			t.Error(err)
		}
		*sizes = append(*sizes, q.Limit)
		from, _ := strconv.Atoi(q.Cursor) // no cursor: from the start
		to := min(n, from+int(q.Limit))
		next := ""
		if to < n {
			next = fmt.Sprintf(`"next":"%d",`, to)
		}
		fmt.Fprintf(w, `{"items":[%s],%s"info":{"coverage":{"status":"complete","share":1}},"one_way":0}`, strings.TrimSuffix(strings.Repeat(`{"bytes":1,"bytes_in":1},`, to-from), ","), next)
	}
}

func TestRecordsComePageByPage(t *testing.T) {
	for _, c := range []struct {
		command, route string
		limit, stored  int
		rows           int
		sizes          string
		more           bool
	}{
		{"flows", "POST /flows", 2500, 9000, 2500, "[1000 1000 500]", true},
		{"flows", "POST /flows", 2500, 1200, 1200, "[1000 1000]", false},
		{"conversations", "POST /conversations", 700, 700, 700, "[500 200]", false},
	} {
		var sizes []int64
		out, errOut, code := runOver(t, routes{c.route: pagesOfRecords(t, c.stored, &sizes)}, "", "", c.command, "--limit", strconv.Itoa(c.limit), "-o", "jsonl")
		if n := strings.Count(out, "\n"); code != ExitOK || n != c.rows || fmt.Sprint(sizes) != c.sizes || strings.Contains(errOut, "There are more.") != c.more {
			t.Errorf("%s: %d rows in pages of %v, and %d: %s", c.command, n, sizes, code, errOut)
		}
	}
}

func TestExport(t *testing.T) {
	const waits, done = `{"id":7,"state":"running","progress":0.5}`, `{"id":7,"state":"done","progress":1,"rows":2}`
	dir := t.TempDir()
	file := filepath.Join(dir, "hosts.csv")
	var asked apitypes.ExportRequest
	own := routes{"POST /exports": keeps(t, &asked, says(202, waits)), "GET /exports/7": says(200, waits, done), "GET /exports/7/file": says(200, "host,in\n192.0.2.1,5\n192.0.2.2,4\n")}
	_, errOut, code := runOver(t, own, "", "", "top", "hosts", "--export", file)
	got, err := os.ReadFile(file)
	if code != ExitOK || err != nil || string(got) != "host,in\n192.0.2.1,5\n192.0.2.2,4\n" || asked.Format != "csv" || asked.Query.GroupBy[0] != "near.host" {
		t.Errorf("it ended with %d (%s, %v) and wrote %q for %+v", code, errOut, err, got, asked)
	}
	holds(t, "standard error", errOut, "is written: 2 rows.")
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("others can read the file: %v %v", info.Mode(), err)
	}
	if _, errOut, code = runOver(t, own, "", "", "flows", "--export", file); code != ExitUsage || !strings.Contains(errOut, "is there already") {
		t.Errorf("over a file that is there: %d, %s", code, errOut)
	}
	if _, _, code = runOver(t, own, "", "", "flows", "--export", filepath.Join(dir, "x"), "-o", "jsonl"); code != ExitUsage {
		t.Errorf("an export as JSON Lines ended with %d", code)
	}
	own["GET /exports/7"] = says(200, `{"id":7,"state":"failed","error":"The disk is full."}`)
	if _, errOut, code = runOver(t, own, "", "", "flows", "--export", filepath.Join(dir, "x")); code != ExitFailed || !strings.Contains(errOut, "The disk is full.") {
		t.Errorf("a failed export ended with %d: %s", code, errOut)
	}
	own["GET /exports/7"] = says(200, done)
	own["GET /exports/7/file"] = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "1000")
		_, _ = w.Write([]byte("half")) // and the connection ends
	}
	if _, errOut, code = runOver(t, own, "", "", "flows", "--export", filepath.Join(dir, "x")); code != ExitFailed || !strings.Contains(errOut, "did not arrive whole") {
		t.Errorf("a file cut in half ended with %d: %s", code, errOut)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*")); len(left) != 1 {
		t.Errorf("a failed export leaves %v", left)
	}
}

// A job tells how far it is, and one that fails is never taken as done.
func TestAJobThatFails(t *testing.T) {
	own := routes{"GET /jobs/41": says(200, `{"id":41,"state":"running","progress":0.31}`, `{"id":41,"state":"failed","error":"s01-wan-r01 does not answer."}`)}
	out, errOut, code := runOver(t, own, "", "", "routers", "discover", "s01-wan-r01")
	if code != ExitFailed || out != "" {
		t.Errorf("it gave %q and %d", out, code)
	}
	holds(t, "standard error", errOut, "Job 41: 30% done", "job 41 ended as failed. s01-wan-r01 does not answer.")
}
