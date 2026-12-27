//go:build load

package load

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// pages.json says what each page asks. make load-pages writes it from the pages themselves, and a person can change it.
//
//go:embed pages.json
var pagesFile []byte

type page struct {
	Name      string     `json:"name"`
	Questions []question `json:"questions"`
}

// question is one request of a page. Those of one step go out at once, and those of the next one when all of them are answered.
type question struct {
	Step   int             `json:"step"`
	Method string          `json:"method"`
	Path   string          `json:"path"`
	Body   json.RawMessage `json:"body"`
}

// what names a question in the report.
func (q question) what() string {
	var b struct {
		Kind    string   `json:"kind"`
		GroupBy []string `json:"group_by"`
		Measure string   `json:"measure"`
		Order   string   `json:"order"`
		View    string   `json:"view"`
	}
	if q.Path != "/query" || json.Unmarshal(q.Body, &b) != nil {
		return q.Path
	}
	return strings.TrimSpace(strings.Join([]string{b.Kind, strings.Join(b.GroupBy, ","), b.Measure, b.Order, b.View}, " "))
}

// load is one page that one person opened.
type load struct {
	page    string
	seconds float64
	slowest string
	longest float64 // seconds of the slowest question
}

// slow is how long a page may take, and most how many percent of the pages must keep it.
const (
	slow = 2.0
	most = 95
)

// TestPT06Pages is PT-06. 25 people at once, on 10 days and one billion records: 95 of 100 pages take under 2 seconds. Each person opens
// every page, in an order of its own and with other sites, hosts and labels, and the next page as soon as the last one is there. Real
// people read in between, so this is harder than 25 people at work. flod goes on to store flows: see arrive.
func TestPT06Pages(t *testing.T) {
	var pages []page
	if err := json.Unmarshal(pagesFile, &pages); err != nil {
		t.Fatal(err)
	}
	n := newNetwork(t)
	h := past(t, n)
	f := h.serve(t, n)
	names := h.names(t, n)
	people := make([]*person, max(1, size(t, "PEOPLE", 25)))
	for i := range people {
		people[i] = f.person(t, i+1)
	}
	rounds := max(1, size(t, "ROUNDS", 3))

	var mu sync.Mutex
	var loads []load
	var work sync.WaitGroup
	took := map[string]*used{"ClickHouse": {pid: server(t)}, "flo-api, with the people of this test,": {pid: os.Getpid()}}
	for _, u := range took {
		u.look()
	}
	stop := func() {}
	if os.Getenv("PAGETIMES") == "" {
		stop = h.arrive(t)
	}
	began := time.Now()
	for i, p := range people {
		work.Go(func() {
			dice := rand.New(rand.NewPCG(1, uint64(i)))
			for range rounds {
				for _, at := range dice.Perm(len(pages)) {
					at0 := time.Now()
					defer func(n string) {}(pages[at].Name)
					l, err := p.open(t.Context(), pages[at], names, dice)
					if err != nil {
						t.Errorf("%s: %v", pages[at].Name, err)
						continue
					}
					if os.Getenv("PAGETIMES") != "" {
						fmt.Printf("PAGETIME\t%s\t%d\t%d\n", pages[at].Name, at0.UnixMicro(), time.Now().UnixMicro())
					}
					mu.Lock()
					loads = append(loads, l)
					mu.Unlock()
				}
			}
		})
	}
	work.Wait()
	long := time.Since(began)
	stop()
	cost := &table{Title: "PT-06: what the pages took", Columns: []string{"Program", "Processors, as a mean", "MB of memory at the end"}}
	for _, name := range slices.Sorted(maps.Keys(took)) {
		u := took[name]
		u.look()
		cost.add(name, u.mean(), u.highest>>20)
	}
	say(t, cost)
	result(t, h, pages, loads, len(people), long)
}

// open asks all that a page asks, and takes the time until the last answer.
func (p *person) open(ctx context.Context, x page, names map[string][]string, dice *rand.Rand) (load, error) {
	var pairs []string
	for name, values := range names {
		pairs = append(pairs, "{"+name+"}", values[dice.IntN(len(values))])
	}
	fill := strings.NewReplacer(pairs...)
	out := load{page: x.Name}
	began := time.Now()
	for step := 1; step <= x.Questions[len(x.Questions)-1].Step; step++ {
		var mu sync.Mutex
		var fault error
		var work sync.WaitGroup
		for _, q := range x.Questions {
			if q.Step != step {
				continue
			}
			work.Go(func() {
				var body any
				if len(q.Body) > 0 {
					body = json.RawMessage(fill.Replace(string(q.Body)))
				}
				path := fill.Replace(q.Path)
				at := time.Now()
				status, text, err := p.ask(ctx, q.Method, path, body)
				took := time.Since(at).Seconds()
				if err == nil && status != http.StatusOK {
					err = fmt.Errorf("%s %s %s after %.1f s: %d %.300s", q.Method, path, q.what(), took, status, text)
				}
				mu.Lock()
				defer mu.Unlock()
				fault = cmp.Or(fault, err)
				if took > out.longest {
					out.longest, out.slowest = took, q.what()
				}
			})
		}
		work.Wait()
		if fault != nil {
			return out, fault
		}
	}
	out.seconds = time.Since(began).Seconds()
	return out, nil
}

func result(t *testing.T, h *history, pages []page, loads []load, people int, took time.Duration) {
	t.Helper()
	out := &table{Title: fmt.Sprintf("PT-06: %d people at once, on %d days and %s records. %d pages in %.0f s", people, h.days, word(h.stored), len(loads), took.Seconds()),
		Columns: []string{"Page", "Loads", "Half, s", "95 of 100, s", "Highest, s", "Its slowest question, as a mean", "s"}}
	all := []float64{}
	for _, x := range pages {
		var times []float64
		var slowest [][2]any
		sums, counts := map[string]float64{}, map[string]float64{}
		for _, l := range loads {
			if l.page == x.Name {
				times = append(times, l.seconds)
				sums[l.slowest] += l.longest
				counts[l.slowest]++
			}
		}
		for name := range sums {
			slowest = append(slowest, [2]any{name, sums[name]})
		}
		slices.SortFunc(slowest, func(a, b [2]any) int { return cmp.Compare(b[1].(float64), a[1].(float64)) })
		all = append(all, times...)
		if len(times) == 0 {
			out.add(x.Name, 0, nil, nil, nil, nil, nil)
			continue
		}
		name := slowest[0][0].(string)
		out.add(x.Name, len(times), share(times, 50), share(times, most), share(times, 100), name, sums[name]/counts[name])
	}
	out.add("All pages", len(all), share(all, 50), share(all, most), share(all, 100), nil, nil)
	say(t, out)
	if v, ok := share(all, most).(float64); !ok || v >= slow {
		t.Errorf("%d of 100 pages take up to %s s: the test wants under %.0f", most, word(share(all, most)), slow)
	}
}

// names are the things that stand for the names in pages.json. Each load takes one of them.
func (h *history) names(t *testing.T, n *network) map[string][]string {
	t.Helper()
	s := n.store.Current()
	out := map[string][]string{}
	add := func(name string, id uint32) { out[name] = append(out[name], fmt.Sprint(id)) }
	for _, x := range s.Sites {
		if x.Kind == model.FieldSite && len(x.Code) > 0 && !strings.HasSuffix(x.Code, "99") { // S99 has no router
			add("site", x.ID)
		}
	}
	for _, x := range s.Groups {
		add("group", uint32(x.ID))
	}
	for _, x := range s.Labels {
		add("label", x.ID)
	}
	for _, x := range s.Organizations {
		add("organization", x.ID)
	}
	boards, err := n.store.Dashboards.List(t.Context(), audit.System, settings.Filter{Limit: 1000})
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range boards.Items {
		if b.Builtin {
			out["dashboard"] = append(out["dashboard"], fmt.Sprint(b.Id))
		}
	}
	// The 200 busiest hosts of the last hour.
	var host proto.ColStr
	err = h.flows.Do(t.Context(), ch.Query{Body: fmt.Sprintf("SELECT replaceOne(toString(host), '::ffff:', '') AS host FROM host_5m WHERE time >= %d GROUP BY host ORDER BY sum(bytes) DESC LIMIT 200", h.to.Unix()-3600),
		Result: proto.Results{{Name: "host", Data: &host}}, OnResult: func(context.Context, proto.Block) error {
			for i := range host.Rows() {
				out["host"] = append(out["host"], host.Row(i))
			}
			return nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"site", "group", "label", "organization", "dashboard", "host"} {
		if len(out[name]) == 0 {
			t.Fatalf("the network of the history has no %s", name)
		}
	}
	return out
}
