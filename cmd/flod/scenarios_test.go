package main

import (
	"encoding/json"
	"math"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// flogen gives the program that plays scenarios, and their folder. FLO_TEST_FLOGEN and FLO_TEST_SCENARIOS name others than
// those of this tree.
func flogen(t *testing.T) (program, scenarios string) {
	t.Helper()
	program, scenarios = os.Getenv("FLO_TEST_FLOGEN"), os.Getenv("FLO_TEST_SCENARIOS")
	if program != "" && scenarios != "" {
		return program, scenarios
	}
	scenarios = "../../testdata/scenarios"
	if _, err := os.Stat(scenarios); err != nil {
		t.Skip("there are no scenarios in this tree yet")
	}
	program = filepath.Join(t.TempDir(), "flogen")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", program, "../../cmd/flogen").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return program, scenarios
}

// TestScenarios plays each hard case and each usual flow to a flod, and holds what it measured against the truth: every
// packet and record of every router, what was left out on purpose, the coverage of every site and minute, and the events.
func TestScenarios(t *testing.T) {
	program, folder := flogen(t)
	files, err := filepath.Glob(filepath.Join(folder, "*.toml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("%d scenarios, %v", len(files), err)
	}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".toml")
		small := strings.HasPrefix(name, "case-") || strings.HasPrefix(name, "flow-")
		// The first needs the clock of the system, and takes minutes: TestClocks has the case. The second is 40 seconds of
		// steady traffic, for the test that stops the database.
		small = small && name != "case-clock-ahead" && name != "case-outage"
		if only := os.Getenv("FLO_TEST_SCENARIO"); (only == "" && !small) || (only != "" && only != name) {
			continue // FLO_TEST_SCENARIO=hour plays one of the large ones
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			play(t, program, file)
		})
	}
}

// flo doctor reads the clock from the status, so it is no fault beside it.
func namesItsClockOnce(t *testing.T, flod control.Collector) {
	t.Helper()
	if s, err := flod.Status(t.Context()); err != nil || s.Clock != "traffic" || strings.Contains(strings.Join(s.Faults, "\n"), "collector.clock") {
		t.Errorf("%+v (%v)", s, err)
	}
}

func play(t *testing.T, program, file string) {
	p := newPlace(t, "127.0.0.1:0", 0, 32)
	text, err := os.ReadFile(filepath.Join(p.dir, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.dir, "config.toml"), []byte(strings.Replace(string(text), "[collector]", "[collector]\nclock = \"traffic\"", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(p.dir, "published")
	flogen := func(args ...string) {
		if text, err := exec.CommandContext(t.Context(), program, append(args, file, "--out", out, "--loopback")...).CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, text)
		}
	}
	flogen("files")
	flod, stop := p.start(t)
	namesItsClockOnce(t, flod)
	to := address(t, flod)
	flogen("send", "--to", to+","+to)
	data, err := os.ReadFile(filepath.Join(out, "truth.json"))
	if err != nil {
		t.Fatal(err)
	}
	var truth model.Truth
	if err := json.Unmarshal(data, &truth); err != nil {
		t.Fatal(err)
	}
	settings, err := model.ReadSettings(filepath.Join(out, model.SettingsFile))
	if err != nil {
		t.Fatal(err)
	}
	c := check{T: t, truth: &truth, routers: map[string]model.Router{}, sites: map[string]uint32{}}
	want := model.Amount{}
	for _, s := range settings.Sites {
		c.sites[s.Code] = s.ID
	}
	for _, r := range settings.Routers {
		c.routers[r.Name] = r
	}
	for _, s := range truth.Sent {
		if _, ok := c.routers[s.Router]; ok {
			want.Add(s.Amount)
		}
	}
	size, since := int64(0), time.Now()
	waitFor(t, "the end of the journal", func() bool {
		if info, err := os.Stat(p.journal); err == nil && info.Size() != size {
			size, since = info.Size(), time.Now()
		}
		return time.Since(since) > 500*time.Millisecond
	})
	stop()
	c.told = readJournal(t, p.journal)
	if got := (model.Amount{Bytes: c.bytes, Packets: c.told.packets, Flows: c.flows}); got != want {
		t.Errorf("%+v is stored, and %+v was sent", got, want)
	}
	c.sent()
	c.expected()
}

// check holds what flod told against the truth.
type check struct {
	*testing.T
	told
	truth   *model.Truth
	routers map[string]model.Router
	sites   map[string]uint32
}

// sent compares the packets and records of each router and domain.
func (c check) sent() {
	open := "" // the last packet of a run closes the minutes before it. Its own minute stays open, for all domains of its router
	for _, s := range c.truth.Sent {
		r, ok := c.routers[s.Router]
		if !ok {
			if !slices.ContainsFunc(c.senders, func(x model.Sender) bool { return x.Address.IsValid() && x.Address != netip.Addr{} }) {
				c.Errorf("%s is not registered, and does not wait in the list", s.Router)
			}
			continue
		}
		got := c.sumOf(func(m model.RouterMinute) bool { return m.Router == r.ID && m.Domain == s.Domain })
		if got.Packets+1 == s.Packets && (open == "" || open == s.Router) {
			got.Packets, open = s.Packets, s.Router
		}
		if c.promises(model.EventSetting, s.Router) { // nothing of it counts
			got.Records, got.Broken = got.Records+got.Broken, 0
		}
		if c.promises(model.EventTwice, s.Router) && got.Copies > 0 { // packets of a second monitor
			got.Copies = s.Copied
		}
		if got.Packets != s.Packets || got.Records != s.Amount.Flows || got.Copies != s.Copied || got.NoTemplate+got.Broken+got.NotStored != 0 {
			c.Errorf("%s, domain %d: sent %+v\nand flo says %+v", s.Router, s.Domain, s, got)
		}
		if (s.Dropped == 0) != (got.LostRecords == 0) || (got.LostPackets > 0 && got.LostPackets != s.Dropped) {
			c.Errorf("%s, domain %d: %d packets were left out, and flo says %d packets and %d records are lost", s.Router, s.Domain, s.Dropped, got.LostPackets, got.LostRecords)
		}
	}
}

// promises says whether flo must give an event about a router.
func (c check) promises(kind model.EventKind, router string) bool {
	return slices.ContainsFunc(c.truth.Expect, func(e model.Expect) bool { return e.Kind == kind && e.Router == router })
}

// expected compares the events, and the coverage of what each site sent: exactly 1 where nothing is wrong.
func (c check) expected() {
	wrong := map[coverage]float64{}
	kinds := map[model.EventKind]map[uint32]bool{}
	for _, e := range c.truth.Expect {
		site := c.sites[e.Site] // also one whose router nobody registered
		if e.Share != nil && site != 0 {
			sum, n := 0.0, 0.0
			for m := e.From.Unix(); m < e.To.Unix(); m += 60 {
				k := coverage{site, model.Out, m}
				wrong[k] = *e.Share
				sum, n = sum+c.shares[k], n+1
			}
			if got := sum / n; math.Abs(got-*e.Share) > 0.05 {
				c.Errorf("the coverage of %s is %.3f from %s to %s, want %.3f", e.Site, got, e.From, e.To, *e.Share)
			}
		}
		if kinds[e.Kind] == nil {
			kinds[e.Kind] = map[uint32]bool{}
		}
		kinds[e.Kind][c.routers[e.Router].ID] = true
	}
	// The packet after a missing one says that it is missing. So a loss in the last second of a fault can stand in the minute
	// after it, and it is one packet there.
	for _, e := range c.truth.Expect {
		k := coverage{c.sites[e.Site], model.Out, e.To.Unix()}
		if _, known := wrong[k]; e.Kind == "router" && !known && c.shares[k] > 0.98 {
			wrong[k] = 1
		}
	}
	for k, share := range c.shares {
		if _, known := wrong[k]; !known && k.direction == model.Out && share != 1 && k.time >= c.truth.From.Unix() && k.time < c.truth.To.Unix() {
			c.Errorf("the coverage of site %d at %d is %v, and nothing is wrong there", k.site, k.time, share)
		}
	}
	seen := map[model.EventKind]map[uint32]bool{}
	for _, e := range c.events {
		if e.Time >= c.truth.To.Unix() {
			continue // nobody sends any more, so all routers go silent
		}
		if !kinds[e.Kind][e.Router] && e.Kind != model.EventBack {
			c.Errorf("an event that nobody expects: %+v", e)
		}
		if seen[e.Kind] == nil {
			seen[e.Kind] = map[uint32]bool{}
		}
		seen[e.Kind][e.Router] = true
	}
	for kind, routers := range kinds {
		for router := range routers {
			if kind != "" && kind != "router" && !seen[kind][router] { // the others have no event, only a share
				c.Errorf("no event %q of router %d", kind, router)
			}
		}
	}
}
