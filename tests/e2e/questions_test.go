//go:build e2e

package e2e

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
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

// ranked are the amounts of a ranking. The IDs say which row of the page is meant. A column has the name of its field, as in a file of --export.
func ranked(keys ...string) map[string]string {
	out := map[string]string{"in": "in", "out": "out"}
	for i, k := range keys {
		out[k+"_id"] = fmt.Sprintf("=key.%d.id", i)
	}
	return out
}

const ranking = "/query" // every chart asks there

// questions has every one, in the order of the page. {S03} and the like stand for the ID of the thing.
var questions = []question{
	{"Who and what uses the capacity of this site?", ranking, `{"view":"counted","kind":"ranking","group_by":["near.host"],"limit":8,"measure":"bytes","selection":[{"field":"site","values":["{S03}"]}]}`,
		"top hosts --site S03 --limit 8", "", "rows", map[string]string{"near.host_id": "=key.0.id", "in": "in", "out": "out"}},
	{"Who and what uses the capacity of this site?", ranking, `{"view":"counted","kind":"ranking","group_by":["app"],"limit":8,"measure":"bytes","selection":[{"field":"site","values":["{S03}"]}]}`,
		"top apps --site S03 --limit 8", "", "rows", ranked("app")},
	{"What changed when this circuit filled up?", ranking, `{"view":"interface","kind":"ranking","group_by":["near.host"],"limit":12,"order":"change","measure":"bytes","compare":{"with":"day-before"},"selection":[{"field":"circuit","values":["{S03 main}"]}]}`,
		"compare hosts --circuit 'S03 main' --with yesterday --limit 12", "busy", "rows", map[string]string{"near.host_id": "=key.0.id", "both": "in+out", "before": "before_in+before_out"}},
	{"Which sites talk to each other most?", ranking, `{"view":"counted","kind":"cross","group_by":["src.site","dst.site"],"limit":50,"measure":"bytes","direction":"both"}`,
		"top src.site,dst.site --limit 12", "", "rows", ranked("src.site", "dst.site")},
	{"What crosses each data center?", ranking, `{"view":"interface","kind":"cross","group_by":["near.site","data_center"],"limit":100,"measure":"bytes"}`,
		"top sites,data-centers --limit 50", "", "rows", ranked("near.site", "data_center")},
	{"Which traffic uses the main circuit, and which the backup?", "/capacity/circuits", `{}`,
		"capacity --limit 2000", "", "items", map[string]string{"id": "=circuit.id", "backup": "circuit.backup", "in": "in.p95/in.rate", "out": "out.p95/out.rate", "peak_in": "in.peak/in.rate"}},
	{"Which traffic uses the main circuit, and which the backup?", ranking, `{"view":"interface","kind":"ranking","group_by":["app"],"limit":8,"measure":"bytes","selection":[{"field":"circuit","values":["{S01 backup}"]}]}`,
		"top apps --circuit 'S01 backup' --limit 8", "", "rows", ranked("app")},
	{"Where do the two directions take different routes?", "/path/differences", `{}`,
		"path", "", "items", map[string]string{"near": "near.name", "far": "far.name", "bytes": "bytes"}},
	{"By which gateway does each site reach the Internet?", ranking, `{"view":"counted","kind":"ranking","group_by":["near.site","gateway"],"limit":500,"measure":"bytes","selection":[{"field":"far.scope","values":["internet"]}]}`,
		"top sites,gateways --search far.scope:internet --limit 500", "", "rows", ranked("near.site", "gateway")},
	{"By which gateway does each site reach the Internet?", "/path/gateways", `{"near":"site/{S05}","far":"site/1"}`, // it has a line of its own too
		"path S05 outside", "", "out.0.hops", map[string]string{"router": "router.name", "bytes": "bytes", "share": "share"}},
	{"Does each VPN carry what comes out of it?", "/connections/compare", `{}`,
		"connections", "", "items", map[string]string{"id": "=connection.id", "addresses": "addresses", "outside_in": "outside.in", "outside_out": "outside.out", "inside_in": "inside.in", "inside_out": "inside.out"}},

	{"How much traffic goes from site to site?", ranking, `{"view":"counted","kind":"cross","group_by":["src.site","dst.site"],"limit":100,"measure":"bytes","direction":"both"}`,
		"top src.site,dst.site --limit 500", "", "rows", ranked("src.site", "dst.site")},
	// What goes to the Internet by way of a data center. In the demo, no site reaches another one through a data center: sites,data-centers with
	// near.site_kind:field and far.site_kind:field would show that.
	{"How much crosses a data center with no need to?", "/internet/exits", `{}`,
		"internet exits --limit 100", "", "items", map[string]string{"site": "site.name", "through": "through.name", "internet_bytes": "internet_bytes", "internet_share": "internet_share"}},
	{"Which applications drive the size of circuits?", ranking, `{"view":"interface","kind":"ranking","group_by":["app"],"limit":8,"measure":"bits_per_second","selection":[{"field":"circuit","values":["{S20 main}"]}]}`,
		"top apps --circuit 'S20 main' --measure bits_per_second --limit 8", "", "rows", ranked("app")},
	{"Which sites would gain from their own Internet exit?", "/internet/exits", `{}`,
		"internet exits --limit 100", "week", "items", map[string]string{"site": "site.name", "internet_p95": "internet_p95", "circuit_share": "circuit_share", "largest_provider": "providers.0.provider.name", "provider_share": "providers.0.share"}},
	{"What would a routing change affect?", ranking, `{"view":"interface","kind":"ranking","group_by":["near.site"],"both_ends":true,"limit":20,"measure":"bytes","selection":[{"field":"router","values":["{dc1-hub-r01}"]}]}`,
		"top sites --router dc1-hub-r01 --limit 20", "", "rows", ranked("near.site")},
	{"What would a routing change affect?", "/path", `{"near":"site/{S03}","far":"site/{DC1}"}`,
		"path S03 DC1", "", "out.hops", map[string]string{"router": "router.name", "bytes": "bytes", "share": "share"}},
	{"Which organization uses the network, and to reach what?", ranking, `{"view":"counted","kind":"cross","group_by":["near.organization","app"],"limit":100,"measure":"bytes"}`,
		"top organizations,apps --limit 60", "", "rows", ranked("near.organization", "app")},
	{"Which organization uses the network, and to reach what?", ranking, `{"view":"counted","kind":"cross","group_by":["near.organization","far.site"],"limit":100,"measure":"bytes"}`,
		"top organizations,far.site --limit 60", "", "rows", ranked("near.organization", "far.site")},

	{"Which hosts contact unusually many others?", "/security/fan-out", `{"order":"hosts"}`,
		"security fan-out", "", "items", map[string]string{"host": "host.address", "hosts": "hosts", "usual_hosts": "usual", "ports": "ports", "answered": "answered"}},
	{"Which contact a network for the first time?", "/security/new-destinations", `{}`,
		"security new-destinations", "", "items", map[string]string{"host": "host.address", "network": "network.name", "bytes": "bytes"}},
	{"Which send unusually much?", "/security/fan-out", `{"order":"bytes"}`,
		"security fan-out --order bytes", "", "items", map[string]string{"host": "host.address", "bytes": "bytes", "usual_bytes": "usual_bytes"}},
	{"Which applications use unexpected ports?", "/security/rare-ports", `{}`,
		"security rare-ports", "week", "items", map[string]string{"port": "port", "hosts": "hosts", "client": "client.address", "bytes": "bytes"}},

	{"Where does traffic grow?", ranking, `{"view":"counted","kind":"ranking","group_by":["near.site"],"limit":12,"order":"grew","measure":"bytes","compare":{"with":"previous"}}`,
		"compare sites --with previous --order grew --limit 12", "", "rows", map[string]string{"near.site_id": "=key.0.id", "both": "in+out", "before": "before_in+before_out"}},
	{"Which sites need a larger circuit?", "/capacity/circuits", `{}`,
		"capacity --order soonest --limit 2000", "week", "items", map[string]string{"id": "=circuit.id", "full_on": "full_on", "business_in": "in.business_p95/in.rate", "minutes_over_80_in": "in.minutes_over_80"}},
	{"How much depends on each cloud provider?", ranking, `{"view":"counted","kind":"ranking","group_by":["far.provider"],"limit":20,"measure":"bytes"}`,
		"top providers --limit 20", "", "rows", ranked("far.provider")},
}

// TestPT12Questions is PT-12. Each question of docs/design/requirements.md has an answer on the demo network, and flo prints the same numbers as
// the page has.
func TestPT12Questions(t *testing.T) {
	t.Parallel()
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
	t.Run("Host pairs", func(t *testing.T) { hostPairs(t, f) })
	for _, q := range questions {
		t.Run(q.words, func(t *testing.T) {
			from, to := f.period(q.when)
			web := f.ask(t, q.path, f.named(t, q.body), from, to)
			rows, _ := at(web, q.list).([]any)
			typed := q.ofList(web, f.flo(t, q.flo, from, to))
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

// ofList leaves out the lines of flo path for another way or gateway than that of the list: one table has all of them.
func (q question) ofList(web any, typed []map[string]string) []map[string]string {
	if !strings.HasPrefix(q.list, "out.") {
		return typed
	}
	gateway := at(web, "out.0.gateway.name") // nil: the answer about the whole way names none
	return slices.DeleteFunc(typed, func(r map[string]string) bool { return r["way"] != "out" || !equal(r["gateway"], gateway) })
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
