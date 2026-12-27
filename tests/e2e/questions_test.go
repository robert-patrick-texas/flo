//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/api"
	"github.com/robert-patrick-texas/flo/internal/auth"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/demo"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// A question of docs/design/requirements.md, as the page of flo asks it and as a person types it.
type question struct {
	words string // of the requirements
	path  string // where the page sends it
	body  string // what the page sends, but for the time
	flo   string // what the person types, but for the period
	when  string // the period: "" is yesterday
	list  string // the field of the answer that holds its rows
	// Which column of the command line shows which field of a row. "a/b" is one as a share of the other. A field with "=" before it finds the
	// row, and without one the rows stand in the same order.
	same map[string]string
}

// ranked are the amounts of a ranking. The IDs say which row of the page is meant.
func ranked(keys ...string) map[string]string {
	out := map[string]string{"in": "in", "out": "out"}
	for i, k := range keys {
		out[k+"_id"] = fmt.Sprintf("=key.%d.id", i)
	}
	return out
}

func with(m map[string]string, more ...string) map[string]string {
	for i := 0; i < len(more); i += 2 {
		m[more[i]] = more[i+1]
	}
	return m
}

const ranking = "/query" // every chart asks there

// questions has every one, in the order of the page. {S03} and the like stand for the ID of the thing.
var questions = []question{
	{"Who and what uses the capacity of this site?", ranking, `{"view":"counted","kind":"ranking","group_by":["near.host"],"limit":8,"measure":"bytes","selection":[{"field":"site","values":["{S03}"]}]}`,
		"top hosts --site S03 --limit 8", "", "rows", map[string]string{"host": "=key.0.id", "in": "in", "out": "out"}},
	{"Who and what uses the capacity of this site?", ranking, `{"view":"counted","kind":"ranking","group_by":["app"],"limit":8,"measure":"bytes","selection":[{"field":"site","values":["{S03}"]}]}`,
		"top apps --site S03 --limit 8", "", "rows", ranked("app")},
	{"What changed when this circuit filled up?", ranking, `{"view":"interface","kind":"ranking","group_by":["near.host"],"limit":12,"order":"change","measure":"bytes","compare":{"with":"day-before"},"selection":[{"field":"circuit","values":["{S03 main}"]}]}`,
		"compare hosts --circuit 'S03 main' --with yesterday --limit 12", "busy", "rows", map[string]string{"host": "=key.0.id", "both": "in+out", "before": "before_in+before_out"}},
	{"Which sites talk to each other most?", ranking, `{"view":"counted","kind":"cross","group_by":["src.site","dst.site"],"limit":50,"measure":"bytes","direction":"both"}`,
		"top src.site,dst.site --limit 12", "", "rows", ranked("src_site", "dst_site")},
	{"What crosses each data center?", ranking, `{"view":"interface","kind":"cross","group_by":["near.site","data_center"],"limit":100,"measure":"bytes"}`,
		"top sites,data-centers --limit 50", "", "rows", ranked("site", "data_center")},
	{"Which traffic uses the main circuit, and which the backup?", "/capacity/circuits", `{}`,
		"capacity --limit 2000", "", "items", map[string]string{"id": "=circuit.id", "backup": "circuit.backup", "in": "in.p95/in.rate", "out": "out.p95/out.rate", "peak_in": "in.peak/in.rate"}},
	{"Which traffic uses the main circuit, and which the backup?", ranking, `{"view":"interface","kind":"ranking","group_by":["app"],"limit":8,"measure":"bytes","selection":[{"field":"circuit","values":["{S01 backup}"]}]}`,
		"top apps --circuit 'S01 backup' --limit 8", "", "rows", ranked("app")},
	{"Where do the two directions take different routes?", "/path/differences", `{}`,
		"path", "", "items", map[string]string{"near": "near.name", "far": "far.name", "bytes": "bytes"}},

	{"How much traffic goes from site to site?", ranking, `{"view":"counted","kind":"cross","group_by":["src.site","dst.site"],"limit":100,"measure":"bytes","direction":"both"}`,
		"top src.site,dst.site --limit 500", "", "rows", ranked("src_site", "dst_site")},
	// What goes to the Internet by way of a data center. In the demo, no site reaches another one through a data center: sites,data-centers with
	// near.site_kind:field and far.site_kind:field would show that.
	{"How much crosses a data center with no need to?", "/internet/exits", `{}`,
		"internet exits --limit 100", "", "items", map[string]string{"site": "site.name", "through": "through.name", "internet_bytes": "internet_bytes", "internet_share": "internet_share"}},
	{"Which applications drive the size of circuits?", ranking, `{"view":"interface","kind":"ranking","group_by":["app"],"limit":8,"measure":"bits_per_second","selection":[{"field":"circuit","values":["{S20 main}"]}]}`,
		"top apps --circuit 'S20 main' --measure bits_per_second --limit 8", "", "rows", ranked("app")},
	{"Which sites would gain from their own Internet exit?", "/internet/exits", `{}`,
		"internet exits --limit 100", "week", "items", map[string]string{"site": "site.name", "internet_p95": "internet_p95", "circuit_share": "circuit_share", "largest_provider": "providers.0.provider.name", "provider_share": "providers.0.share"}},
	{"What would a routing change affect?", ranking, `{"view":"interface","kind":"ranking","group_by":["near.site"],"limit":20,"measure":"bytes","selection":[{"field":"router","values":["{dc1-hub-r01}"]}]}`,
		"top sites --router dc1-hub-r01 --limit 20", "", "rows", ranked("site")},
	{"What would a routing change affect?", "/path", `{"near":"site/{S03}","far":"site/{DC1}"}`,
		"path S03 DC1", "", "out.hops", map[string]string{"router": "router.name", "bytes": "bytes", "share": "share"}},
	{"Which organization uses the network, and to reach what?", ranking, `{"view":"counted","kind":"cross","group_by":["near.organization","app"],"limit":100,"measure":"bytes"}`,
		"top organizations,apps --limit 60", "", "rows", ranked("organization", "app")},
	{"Which organization uses the network, and to reach what?", ranking, `{"view":"counted","kind":"cross","group_by":["near.organization","far.site"],"limit":100,"measure":"bytes"}`,
		"top organizations,far.site --limit 60", "", "rows", ranked("organization", "far_site")},

	{"Which hosts contact unusually many others?", "/security/fan-out", `{"order":"hosts"}`,
		"security fan-out", "", "items", map[string]string{"host": "host.address", "hosts": "hosts", "usual_hosts": "usual", "ports": "ports", "answered": "answered"}},
	{"Which contact a network for the first time?", "/security/new-destinations", `{}`,
		"security new-destinations", "", "items", map[string]string{"host": "host.address", "network": "network.name", "bytes": "bytes"}},
	{"Which send unusually much?", "/security/fan-out", `{"order":"bytes"}`,
		"security fan-out --order bytes", "", "items", map[string]string{"host": "host.address", "bytes": "bytes", "usual_bytes": "usual_bytes"}},
	{"Which applications use unexpected ports?", "/security/rare-ports", `{}`,
		"security rare-ports", "week", "items", map[string]string{"port": "port", "hosts": "hosts", "client": "client.address", "bytes": "bytes"}},

	{"Where does traffic grow?", ranking, `{"view":"counted","kind":"ranking","group_by":["near.site"],"limit":12,"order":"grew","measure":"bytes","compare":{"with":"previous"}}`,
		"compare sites --with previous --order grew --limit 12", "", "rows", map[string]string{"site_id": "=key.0.id", "both": "in+out", "before": "before_in+before_out"}},
	{"Which sites need a larger circuit?", "/capacity/circuits", `{}`,
		"capacity --order soonest --limit 2000", "week", "items", map[string]string{"id": "=circuit.id", "full_on": "full_on", "business_in": "in.business_p95/in.rate", "minutes_over_80_in": "in.minutes_over_80"}},
	{"How much depends on each cloud provider?", ranking, `{"view":"counted","kind":"ranking","group_by":["far.provider"],"limit":20,"measure":"bytes"}`,
		"top providers --limit 20", "", "rows", ranked("far_provider")},
}

// TestPT12Questions is PT-12. Each question of docs/design/requirements.md has an answer on the demo network, and flo prints the same numbers as
// the page has.
func TestPT12Questions(t *testing.T) {
	page, err := os.ReadFile("../../docs/design/requirements.md")
	if err != nil {
		t.Fatal(err)
	}
	_, part, _ := bytes.Cut(page, []byte("| Reader | Questions |"))
	part, _, _ = bytes.Cut(part, []byte("\n\n"))
	asked := regexp.MustCompile(`[A-Z][^.?|]*\?`).FindAllString(string(part), -1)
	have := []string{}
	for _, q := range questions {
		if !slices.Contains(have, q.words) {
			have = append(have, q.words)
		}
	}
	if !slices.Equal(asked, have) {
		t.Fatalf("the page has the questions\n%q\nand this test has\n%q", asked, have)
	}

	f := showDemo(t)
	for _, q := range questions {
		t.Run(q.words, func(t *testing.T) {
			from, to := f.period(q.when)
			web := f.ask(t, q.path, f.named(t, q.body), from, to)
			rows, _ := at(web, q.list).([]any)
			typed := f.flo(t, q.flo, from, to)
			if q.list == "out.hops" { // one table has both ways
				typed = slices.DeleteFunc(typed, func(r map[string]string) bool { return r["way"] != "out" })
			}
			if len(typed) == 0 || len(rows) == 0 {
				t.Fatalf("no answer: the page has %d rows, and flo %s prints %d", len(rows), q.flo, len(typed))
			}
			numbers := 0
			for i, r := range typed {
				row := q.row(rows, i, r)
				if row == nil {
					t.Errorf("the page has no row for line %d of flo %s: %v", i+1, q.flo, r)
					continue
				}
				for column, field := range q.same {
					got, ok := r[column]
					if !ok {
						t.Fatalf("flo %s has no column %s: %v", q.flo, column, r)
					}
					want := value(row, strings.TrimPrefix(field, "="))
					if !equal(got, want) {
						t.Errorf("line %d of flo %s has %s %q, and the page %s %v", i+1, q.flo, column, got, field, want)
					}
					if _, err := strconv.ParseFloat(got, 64); err == nil {
						numbers++
					}
				}
			}
			if numbers == 0 {
				t.Errorf("no number was compared: %v", typed[0])
			}
			t.Logf("flo %s: %d lines, %d numbers. The first: %v", q.flo, len(typed), numbers, typed[0])
		})
	}
}

// row finds the row of the page for a line of the command line.
func (q question) row(rows []any, i int, line map[string]string) any {
	found := false
	for _, r := range rows {
		same := true
		for column, field := range q.same {
			if key, ok := strings.CutPrefix(field, "="); ok {
				found = true
				same = same && equal(line[column], value(r, key))
			}
		}
		if found && same {
			return r
		}
	}
	if found || i >= len(rows) {
		return nil
	}
	return rows[i]
}

// at follows a path such as key.0.id.
func at(v any, path string) any {
	for step := range strings.SplitSeq(path, ".") {
		switch x := v.(type) {
		case map[string]any:
			v = x[step]
		case []any:
			i, err := strconv.Atoi(step)
			if err != nil || i >= len(x) {
				return nil
			}
			v = x[i]
		default:
			return nil
		}
	}
	return v
}

// value is a field, the sum of two, or one as a share of another. nil is not known.
func value(row any, field string) any {
	for _, op := range []string{"+", "/"} {
		one, two, ok := strings.Cut(field, op)
		if !ok {
			continue
		}
		a, okA := at(row, one).(float64)
		b, okB := at(row, two).(float64)
		switch {
		case op == "+" && (okA || okB):
			return a + b
		case op == "/" && okA && okB && b != 0:
			return a / b
		}
		return nil
	}
	return at(row, field)
}

func equal(printed string, v any) bool {
	switch v := v.(type) {
	case nil:
		return printed == ""
	case float64:
		n, err := strconv.ParseFloat(printed, 64)
		return err == nil && (n == v || math.Abs(n-v) <= 1e-12*math.Abs(v))
	default:
		return printed == fmt.Sprint(v)
	}
}

// demoFlo is a flo-api that shows the demo network, and the programs that ask it.
type demoFlo struct {
	dir  string
	web  *http.Client
	zone *time.Location
	now  time.Time
	ids  map[string]string
}

func showDemo(t *testing.T) *demoFlo {
	t.Helper()
	db, flows := testdb.EmptyPostgres(t), testdb.EmptyClickHouse(t)
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	f := &demoFlo{dir: t.TempDir(), zone: zone, now: time.Now(), ids: map[string]string{}}
	where := os.Getenv("FLO_TEST_POSTGRES")
	if where == "" {
		where = "host=/var/run/postgresql"
	}
	place := demo.Place{Postgres: where + " dbname=" + db.Config().ConnConfig.Database, Folder: filepath.Join(f.dir, "demo"), Zone: zone,
		Flows: chdb.Options{Address: os.Getenv("FLO_TEST_CLICKHOUSE"), Database: databaseName(t, flows), User: "default"}}
	if err := demo.Fill(t.Context(), place, demo.Usual(func(line string) { t.Log(line) })); err != nil {
		t.Fatal(err)
	}
	world, err := demo.Open(t.Context(), place)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(world.Close)
	socket := filepath.Join(f.dir, "api.sock")
	if err := os.WriteFile(filepath.Join(f.dir, "config.toml"), fmt.Appendf(nil, "api.socket = %q\nsettings.directory = %q\nquery.export_directory = %q\ntime.zone = %q\n", socket, place.Folder, f.dir, zone), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	options := func() *config.Config { return c }
	server, err := api.New(api.Options{DB: world.DB, Flows: world.Flows, Settings: world.Store, Questions: world.Questions(options), Config: options, RootID: uint32(os.Getuid()),
		Auth: auth.New(world.DB, func() auth.Limits { return auth.LimitsFrom(c) }), Log: slog.New(slog.NewTextHandler(t.Output(), &slog.HandlerOptions{Level: slog.LevelWarn}))})
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- server.Serve(ctx, listener) }()
	t.Cleanup(func() {
		stop()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	})
	f.web = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", socket)
	}}}
	return f
}

// period gives yesterday, the last seven whole days, or the hours in which the main circuit of S03 was fullest: see busyHost in package demo.
func (f *demoFlo) period(when string) (from, to time.Time) {
	y, m, d := f.now.In(f.zone).Date()
	to = time.Date(y, m, d, 0, 0, 0, 0, f.zone)
	switch when {
	case "week":
		return to.AddDate(0, 0, -7), to
	case "busy":
		for from = to.AddDate(0, 0, -1); from.YearDay()%3 != 0; from = from.AddDate(0, 0, -1) {
		}
		return from.Add(13 * time.Hour), from.Add(17 * time.Hour)
	}
	return to.AddDate(0, 0, -1), to
}

// named puts the IDs in the place of the names: a page has them from its pickers.
func (f *demoFlo) named(t *testing.T, body string) string {
	t.Helper()
	return regexp.MustCompile(`\{[A-Za-z][^{}":]*\}`).ReplaceAllStringFunc(body, func(name string) string {
		if f.ids[name] == "" {
			answer := f.ask(t, "/search/parse", fmt.Sprintf(`{"text":%q}`, wordFor(strings.Trim(name, "{}"))), time.Time{}, time.Time{})
			id, _ := at(answer, "terms.0.values.0").(string)
			if id == "" {
				t.Fatalf("the demo has no %s: %v", name, answer)
			}
			f.ids[name] = id
		}
		return f.ids[name]
	})
}

func wordFor(name string) string {
	switch {
	case strings.Contains(name, " "):
		return `circuit:"` + name + `"`
	case strings.Contains(name, "-"):
		return "router:" + name
	}
	return "site:" + name
}

// ask sends a question as a page does.
func (f *demoFlo) ask(t *testing.T, path, body string, from, to time.Time) map[string]any {
	t.Helper()
	if !from.IsZero() {
		body = strings.TrimSuffix(body, "}") + fmt.Sprintf(`,"time":{"from":%q,"to":%q}}`, from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339))
		body = strings.Replace(body, "{,", "{", 1)
	}
	r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://flo/api/v1"+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	resp, err := f.web.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	text, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(text, &out); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST %s %s: %s %s", path, body, resp.Status, text)
	}
	return out
}

// flo runs the command, and gives the lines of its CSV by the name of each column.
func (f *demoFlo) flo(t *testing.T, typed string, from, to time.Time) (out []map[string]string) {
	t.Helper()
	var args []string
	for i, part := range strings.Split(typed, "'") { // each second part stood in quotes
		if i%2 == 1 {
			args = append(args, part)
		} else {
			args = append(args, strings.Fields(part)...)
		}
	}
	args = append(args, "--config", f.dir, "--from", from.UTC().Format(time.RFC3339), "--to", to.UTC().Format(time.RFC3339), "-o", "csv")
	c := exec.CommandContext(t.Context(), filepath.Join(bin, "flo"), args...)
	var stdout, stderr bytes.Buffer
	c.Stdout, c.Stderr = &stdout, &stderr
	if err := c.Run(); err != nil {
		t.Fatalf("flo %s: %v\n%s", typed, err, &stderr)
	}
	lines, err := csv.NewReader(&stdout).ReadAll()
	if err != nil || len(lines) == 0 {
		t.Fatalf("flo %s prints no table: %v\n%s", typed, err, &stderr)
	}
	for _, line := range lines[1:] {
		row := map[string]string{}
		for i, name := range lines[0] {
			row[name] = line[i]
		}
		out = append(out, row)
	}
	return out
}
