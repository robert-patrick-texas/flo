package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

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
		var items []string
		for i := from; i < to; i++ {
			items = append(items, fmt.Sprintf(`{"bytes":1,"bytes_in":1,"near":{"port":%d}}`, i))
		}
		fmt.Fprintf(w, `{"items":[%s],%s"info":{"coverage":{"status":"complete","share":1}},"one_way":0}`, strings.Join(items, ","), next)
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

// Each page names the routers to add for its own rows.
func TestTheRoutersToAddOfAllPages(t *testing.T) {
	page := `{"items":[{"bytes_in":1}],%s"info":{"coverage":{"status":"complete","share":1}},"one_way":2}`
	first, second := fmt.Sprintf(page, `"next":"1","add_router":[{"kind":"router","id":"1","name":"dc1-r01"},{"kind":"router","id":"2","name":"dc2-r01"}],`), fmt.Sprintf(page, `"next":"2","add_router":[{"kind":"router","id":"1","name":"dc1-r01"}],`)
	own := routes{"POST /conversations": says(200, first, second, fmt.Sprintf(page, ""))}
	out, _, _ := runOver(t, own, "", "", "conversations", "--limit", "9")
	holds(t, "output", out, "select these routers too: dc1-r01, dc2-r01.")
}

func TestTimesInACSVAreExact(t *testing.T) {
	own := routes{"POST /flows": says(200, `{"items":[{"start":"2026-12-26T14:59:19.25Z","end":"2026-12-26T14:59:19.75Z"}],"info":{"coverage":{"status":"complete","share":1}}}`)}
	out, _, _ := runOver(t, own, "", "", "flows", "-o", "csv")
	holds(t, "CSV", out, "\n2026-12-26T14:59:19.25Z,2026-12-26T14:59:19.75Z,0.5,")
}

// A name or a description comes from the network. A line break in it must not make a row.
func TestALineBreakMakesNoRow(t *testing.T) {
	own := routes{"GET /interfaces": says(200, `{"items":[{"id":1,"router":{"name":"s01-wan-r01"},"name":"Te0/0/0","role":"not-set","description":"uplink\nlo0  Te9/9/9  99  wan"}],"total":1}`),
		"GET /explain/interface/1": says(200, `{"router":{"name":"s01-wan-r01"},"interface":{"name":"Te0\nROLE   wan"},"index":1,"role":"hosts"}`)}
	out, _, _ := runOver(t, own, "", "", "routers", "interfaces")
	if lines := strings.Split(out, "\n"); len(lines) != 5 || !strings.Contains(lines[1], "uplink lo0  Te9/9/9") { // titles, one row, and the note
		t.Errorf("one interface gives\n%s", out)
	}
	out, _, _ = runOver(t, own, "", "", "explain", "--interface", "s01-wan-r01:Te0/0/0")
	if strings.Count(out, "\nROLE") != 1 {
		t.Errorf("one role gives\n%s", out)
	}
}

func disabledThings(names ...string) string {
	var items []string
	for i, n := range names {
		items = append(items, fmt.Sprintf(`{"kind":"tag","id":%d,"name":%q,"at":"2026-10-31T20:00:00Z"}`, i+1, n))
	}
	return `{"done":[` + strings.Join(items, ",") + `],"kept":[]}`
}

// What came to the list after the person looked is not deleted with the rest: the command names what it showed.
func TestADeleteOfWhatItShowed(t *testing.T) {
	for _, in := range []string{"y\n", ""} {
		var asked apitypes.DisabledAction
		own := routes{"POST /disabled": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("dry_run") != "true" {
				if err := json.NewDecoder(r.Body).Decode(&asked); err != nil {
					t.Error(err)
				}
			}
			says(200, disabledThings("Old name"))(w, r)
		}}
		args := []string{"disabled", "delete", "--all", "--reason", "x"}
		if in == "" {
			args = append(args, "--yes")
		}
		if _, errOut, code := runOver(t, own, "", in, args...); code != ExitOK || len(asked.Things) != 1 || asked.Things[0].Kind != "tag" || asked.Things[0].Id != 1 {
			t.Errorf("%v ended with %d and asked %+v: %s", args, code, asked, errOut)
		}
	}
}

// A script reads the list on the screen, and later the file with all rows. The same thing has the same name in both.
func TestTheColumnsOfAListAndOfAFile(t *testing.T) {
	for command, want := range map[string]string{
		"flows":         "start,end,src_address,src_port,src_name,src_site,dst_address,dst_port,dst_name,dst_site,protocol,bytes,packets,category,router,mark,in_interface,out_interface,in_role,next_hop,tcp_flags,dscp,vrf,initiator,tags,router_app",
		"conversations": "start,end,near_address,near_port,near_name,near_site,far_address,far_port,far_name,far_site,protocol,category,initiator,bytes_in,bytes_out,packets_in,packets_out",
		"top sites":     "near.site_id,near.site,in,out",
		"top hosts":     "near.host_id,near.host,in,out",
	} {
		out, _, _ := runMock(t, "", append(strings.Fields(command), "--limit", "1", "-o", "csv")...)
		head := strings.Split(strings.SplitN(out, "\n", 2)[0], ",")
		for name := range strings.SplitSeq(want, ",") {
			if !slices.Contains(head, name) {
				t.Errorf("%s has no column %s: %q", command, name, head)
			}
		}
	}
}

func TestALengthHasNoTailOfDigits(t *testing.T) {
	begin := time.Date(2026, 12, 26, 14, 0, 0, 0, time.UTC)
	for ms := range 5000 {
		if got := plain(seconds(begin, begin.Add(time.Duration(ms)*time.Millisecond))); len(got) > len("1.727") {
			t.Fatalf("%d ms are %s seconds", ms, got)
		}
	}
}

// What a silent router would have sent is not known, so its loss is not 0%.
func TestTheLossOfASilentRouter(t *testing.T) {
	own := routes{"GET /routers": says(200, `{"items":[{"id":1,"name":"s01-wan-r01","health":{"state":"silent","lost":0}},{"id":2,"name":"s02-wan-r01","health":{"state":"reporting","lost":0}}],"total":2}`)}
	out, _, _ := runOver(t, own, "", "", "routers", "health", "-o", "csv")
	rows := strings.Split(out, "\n")
	if lost := slices.Index(strings.Split(rows[0], ","), "lost"); strings.Split(rows[1], ",")[lost] != "" || strings.Split(rows[2], ",")[lost] != "0" {
		t.Errorf("the loss of a silent router and of one that reports:\n%s", out)
	}
}

// 0.58 packets a second is not 0, and nobody needs 16 digits of it.
func TestTheRateOfASender(t *testing.T) {
	own := routes{"GET /senders": says(200, `{"items":[{"address":"192.0.2.77","format":"ipfix","packets_per_second":0.5833333333333334}]}`)}
	out, _, _ := runOver(t, own, "", "", "routers", "list", "--waiting")
	if fields := strings.Fields(strings.Split(out, "\n")[1]); !slices.Contains(fields, "0.58") {
		t.Errorf("the rate:\n%s", out)
	}
}
