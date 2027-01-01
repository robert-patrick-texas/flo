package model

import (
	"encoding"
	"math"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/tunnels"
)

const at = 1_798_279_200_000 // 2026-12-26 10:00:00 UTC

func TestSpan(t *testing.T) {
	for _, c := range []struct {
		name     string
		r        Record
		from, to int64
	}{
		{"a minute", Record{Start: at, End: at + 60_000}, at, at + 60_000},
		{"one packet", Record{Start: at, End: at}, at, at},
		{"the end before the start", Record{Start: at + 5_000, End: at}, at + 5_000, at + 5_000},
		{"three hours: only the last one", Record{Start: at - 3*3_600_000, End: at}, at - 3_600_000, at},
		{"a clock that is ahead", Record{Start: at, End: at + 60_000, ClockShift: -90_000}, at - 90_000, at - 30_000},
	} {
		if from, to := c.r.Span(); from != c.from || to != c.to {
			t.Errorf("%s: %d to %d, want %d to %d", c.name, from, to, c.from, c.to)
		}
	}
}

func TestShiftFor(t *testing.T) {
	for _, c := range []struct {
		name  string
		r     Record
		clock int64
		shift int64
		bad   bool
	}{
		{"a good clock", Record{Start: at - 60_000, End: at, Received: at + 1_000}, 1_000, 0, false},
		{"a clock that was off until now", Record{Start: at - 60_000, End: at, Received: at + 1_000}, 4_500, 4_500, false},
		{"exactly 5 seconds is still good", Record{Start: at - 60_000, End: at, Received: at + 1_000}, 5_000, 0, false},
		{"two minutes behind", Record{Start: at - 180_000, End: at - 120_000, Received: at}, 120_000, 120_000, false},
		{"a late record keeps its time", Record{Start: at - 7_200_000, End: at - 7_140_000, Received: at}, 0, 0, false},
		{"times of 1970", Record{Start: 0, End: 1_000, Received: at}, 0, at - 1_000, true},
		{"an end in the future", Record{Start: at, End: at + 600_000, Received: at}, 0, -600_000, true},
	} {
		shift, bad := c.r.ShiftFor(c.clock, ClockIsOff(c.clock, strings.Contains(c.name, "was off")))
		if shift != c.shift || bad != c.bad {
			t.Errorf("%s: %d and %v, want %d and %v", c.name, shift, bad, c.shift, c.bad)
		}
	}
}

// Every value of a list has a word, the word leads back to it, and 0 has none.
func TestWords(t *testing.T) {
	for _, zero := range []any{new(Mark), new(Role), new(Scope), new(Initiator), new(Direction), new(SiteKind)} {
		v := reflect.ValueOf(zero).Elem()
		if _, err := zero.(encoding.TextMarshaler).MarshalText(); err == nil {
			t.Errorf("%T: 0 has a word", zero)
		}
		n := 0
		for i := uint64(1); i < 20; i++ {
			v.SetUint(i)
			text, err := zero.(encoding.TextMarshaler).MarshalText()
			if err != nil {
				break
			}
			v.SetUint(0)
			if err := zero.(encoding.TextUnmarshaler).UnmarshalText(text); err != nil || v.Uint() != i {
				t.Errorf("%T: %s leads to %d, want %d (%v)", zero, text, v.Uint(), i, err)
			}
			n++
		}
		if n < 2 {
			t.Errorf("%T has %d words", zero, n)
		}
	}
}

func TestClass(t *testing.T) {
	var c Class
	if err := c.UnmarshalText([]byte("extranet;watched")); err != nil || c != ClassExtranet|ClassWatched {
		t.Fatalf("got %v, %v", c, err)
	}
	if c.First() != ClassWatched || c.String() != "watched;extranet" || !c.Restricted() {
		t.Errorf("first %v, text %q, restricted %v", c.First(), c, c.Restricted())
	}
	if r := c.ForReader(); r != ClassExtranet || r.Restricted() {
		t.Errorf("a reader sees %v", r)
	}
	if err := c.UnmarshalText([]byte("friend")); err == nil {
		t.Error("friend is a class")
	}
}

func TestCoverageOfARouter(t *testing.T) {
	good := RouterMinute{Reporting: true, Records: 90}
	for _, c := range []struct {
		name    string
		domains []RouterMinute
		want    float64
	}{
		{"silent", []RouterMinute{{}}, 0},
		{"no domain yet", nil, 0},
		{"quiet, and not silent", []RouterMinute{{Reporting: true}}, 1},
		{"records lost, and records without a template", []RouterMinute{{Reporting: true, Records: 90, LostRecords: 6, NoTemplate: 4}}, 0.9},
		{"packets that could not be read", []RouterMinute{{Reporting: true, Records: 90, Broken: 10}}, 0.9},
		{"a full spool", []RouterMinute{{Reporting: true, Records: 90, NotStored: 90}}, 0},
		{"an interface without a role", []RouterMinute{{Reporting: true, Records: 90, NotSet: 45}}, 0.5},
		{"also metered on leaving", []RouterMinute{{Reporting: true, Records: 90, Extra: 45}}, 1},
		{"metered on leaving only", []RouterMinute{good, {Reporting: true, Records: 90, Extra: 45, Unmetered: true}}, 0},
		{"not sampled", []RouterMinute{{Reporting: true, Records: 90, Sampling: 1}}, 1},
		{"sampled", []RouterMinute{{Reporting: true, Records: 90, Sampling: 100}}, 0.01},
		{"a line card without traffic weighs nothing", []RouterMinute{good, {Reporting: true}}, 1},
		{"one of two line cards is silent", []RouterMinute{good, {}}, 0.5},
		{"one of two line cards loses a half", []RouterMinute{{Reporting: true, Records: 60}, {Reporting: true, Records: 20, LostRecords: 20}}, 0.8},
	} {
		if got := RouterCoverage(c.domains); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// TestCoverageOfTheSites: a data center counts for all sites, a line of its own to the Internet for its own site only. Two routers of a
// field site weigh the same, a lost record in a hundred million is not complete although 32 bits would round it to 1, and a site
// without a counting router has a row for Out only when it sent. What a site behind a firewall sends is measured by the routers there, and
// what it gets as for any other site. The places that are no site have none.
func TestCoverageOfTheSites(t *testing.T) {
	const center, own, bare, quiet, dmz = FirstNumber, FirstNumber + 1, FirstNumber + 2, FirstNumber + 3, FirstNumber + 4
	good, silent := []RouterMinute{{Reporting: true, Records: 10}, {Reporting: true}}, []RouterMinute{{}}
	nearly := []RouterMinute{{Reporting: true, Records: 100_000_000, LostRecords: 1}}
	got := SiteCoverage(600, []Site{{ID: SiteOutside}, {ID: center}, {ID: own}, {ID: bare}, {ID: quiet}, {ID: dmz, Gateways: []uint32{center}}}, []RouterRows{
		{RouterPart{Site: center, Out: true, In: true, Behind: []uint32{dmz}}, nearly}, {PartOf(center, DataCenter, false, false), silent}, {PartOf(own, FieldSite, true, true), good}, {PartOf(own, FieldSite, true, false), silent}, {PartOf(bare, FieldSite, false, true), good},
	}, map[uint32]bool{SiteOutside: true, bare: true})
	most := math.Nextafter32(1, 0)
	want := []CoverageMinute{{600, center, In, 1, 1, most}, {600, center, Out, 1, 1, most}, {600, own, In, 2, 2, most}, {600, own, Out, 2, 1, 0.5},
		{600, bare, In, 1, 1, most}, {600, bare, Out, 0, 0, 0}, {600, quiet, In, 1, 1, most},
		{600, dmz, In, 1, 1, most}, {600, dmz, Out, 1, 1, most}}
	if !slices.Equal(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestResolve(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 2, 15, 0, 0, 0, zone) // the day after the clock change: that day had 25 hours
	for _, c := range []struct {
		in    TimeRange
		hours float64
	}{
		{TimeRange{Last: "90m"}, 1.5},
		{TimeRange{Preset: apitypes.TimeRangePresetYesterday}, 25},
		{TimeRange{Preset: apitypes.TimeRangePresetToday}, 15},
		{TimeRange{Preset: apitypes.TimeRangePresetTodayAndYesterday}, 40},
		{TimeRange{From: now.Add(-2 * time.Hour)}, 2},
	} {
		from, to, err := Resolve(c.in, now, zone)
		if err != nil || to.Sub(from).Hours() != c.hours {
			t.Errorf("%+v: %v hours, want %v (%v)", c.in, to.Sub(from).Hours(), c.hours, err)
		}
	}
	for _, long := range []string{"3661d", "9999d", "99999999999h", "213504d", "5124096h"} {
		if _, _, err := Resolve(TimeRange{Last: long}, now, zone); err == nil || !strings.Contains(err.Error(), "Choose 3660 days at most") {
			t.Errorf("last %s: %v", long, err)
		}
	}
	if _, _, err := Resolve(TimeRange{Last: "3660d"}, now, zone); err != nil {
		t.Error(err)
	}
	for _, bad := range []TimeRange{{}, {Last: "h"}, {Last: "0h"}, {Last: "-1h"}, {Last: "1w"}, {From: now, To: now}} {
		if _, _, err := Resolve(bad, now, zone); err == nil {
			t.Errorf("%+v is a period", bad)
		}
	}
}

// A day begins with its first moment, also where the clocks skip midnight. Until its first minute is full, today is the day before.
func TestDays(t *testing.T) {
	for _, c := range []struct {
		zone, now string
		preset    apitypes.TimeRangePreset
		from, to  string
	}{
		{"America/Santiago", "2026-09-06 14:00", "today", "2026-09-06 01:00", "2026-09-06 14:00"},
		{"America/Santiago", "2026-09-06 14:00", "yesterday", "2026-09-05 00:00", "2026-09-06 01:00"},
		{"America/Santiago", "2026-09-07 14:00", "yesterday", "2026-09-06 01:00", "2026-09-07 00:00"},
		{"Atlantic/Azores", "2026-03-29 14:00", "today", "2026-03-29 01:00", "2026-03-29 14:00"},
		{"Africa/Cairo", "2026-04-24 14:00", "today", "2026-04-24 01:00", "2026-04-24 14:00"},
		{"America/New_York", "2026-12-26 00:00", "today", "2026-12-25 00:00", "2026-12-26 00:00"},
		{"America/New_York", "2026-12-26 00:00", "yesterday", "2026-12-24 00:00", "2026-12-25 00:00"},
		{"America/New_York", "2026-12-26 00:01", "today", "2026-12-26 00:00", "2026-12-26 00:01"},
	} {
		zone, err := time.LoadLocation(c.zone)
		if err != nil {
			t.Fatal(err)
		}
		const form = "2006-01-02 15:04"
		now, err := time.ParseInLocation(form, c.now, zone)
		if err != nil {
			t.Fatal(err)
		}
		from, to, err := Resolve(TimeRange{Preset: c.preset}, now, zone)
		if err != nil || from.Format(form) != c.from || to.Format(form) != c.to {
			t.Errorf("%s, %s: %s is %v to %v, want %s to %s (%v)", c.zone, c.now, c.preset, from, to, c.from, c.to, err)
		}
	}
}

// A kill between the write and the rename leaves the file beside. The next write takes it away.
func TestWriteFileLeavesNothingBeside(t *testing.T) {
	path := filepath.Join(t.TempDir(), "counters.json")
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), ".counters.json.new"), []byte("half of a longer fi"), 0o400); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(path, []byte("whole"), 0o640); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(filepath.Dir(path))
	data, rerr := os.ReadFile(path)
	if err != nil || rerr != nil || len(files) != 1 || string(data) != "whole" {
		t.Errorf("the folder has %v (%v), and the file %q (%v)", files, err, data, rerr)
	}
}

func TestSlug(t *testing.T) {
	for name, want := range map[string]string{"Voice and video": "voice-and-video", "  Microsoft 365! ": "microsoft-365", "A--B": "a-b", "A B": "a-b", "": ""} {
		if got := Slug(name); got != want {
			t.Errorf("%q gives %q, want %q", name, got, want)
		}
	}
}

func TestTrafficClockNeverGoesBack(t *testing.T) {
	c := new(TrafficClock)
	c.See(at)
	c.See(at - 5_000)
	if c.Now().UnixMilli() != at {
		t.Errorf("the clock shows %v", c.Now())
	}
}

func TestSettingsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	to := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	in := &Settings{Version: 7, ASFile: "as.csv", Ranges: []Range{{Number: 1000, Prefix: netip.MustParsePrefix("192.0.2.0/24"), Site: SiteUnknown, Scope: ScopePrivate, Class: ClassExtranet | ClassWatched}},
		Interfaces: []Interface{{ID: 101, Role: RoleHosts, Indexes: []IndexPeriod{{Index: 3, To: &to}, {Index: 5}}}}}
	if err := WriteSettings(path, in); err != nil {
		t.Fatal(err)
	}
	out, err := ReadSettings(path)
	in.ASFile = filepath.Join(filepath.Dir(path), "as.csv")
	if err != nil || !reflect.DeepEqual(in, out) {
		t.Fatalf("wrote %+v, read %+v (%v)", in, out, err)
	}
	if err := os.WriteFile(path, []byte(`{"format": 99}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSettings(path); err == nil || !strings.Contains(err.Error(), "format 99") {
		t.Errorf("a file of another format gave %v", err)
	}
	if oldestSettingsFormat < SettingsFormat-1 || oldestSettingsFormat > SettingsFormat {
		t.Errorf("a release reads its own format and the one before: %d is neither", oldestSettingsFormat)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".settings*")); len(left) > 0 {
		t.Errorf("these files stayed: %v", left)
	}
}

// The page for people and the list for programs name the same fields, with the same ends.
func TestFieldsAreThoseOfThePage(t *testing.T) {
	page, err := os.ReadFile("../../contract/query.md")
	if err != nil {
		t.Fatal(err)
	}
	_, table, _ := strings.Cut(string(page), "| Field | Value | Ends | Records | Meaning |")
	table, _, _ = strings.Cut(table, "\n\n")
	ends := map[string]bool{}
	for line := range strings.Lines(table) {
		cells := strings.Split(line, "|")
		if len(cells) < 6 {
			continue
		}
		for _, name := range regexp.MustCompile("`([a-z_]+)`").FindAllStringSubmatch(cells[1], -1) {
			ends[name[1]] = strings.TrimSpace(cells[3]) == "yes"
		}
	}
	for _, f := range Fields {
		if got, ok := ends[f.Name]; !ok || got != f.Ends {
			t.Errorf("%s: the page says %v (there: %v), and fields.go says %v", f.Name, got, ok, f.Ends)
		}
		delete(ends, f.Name)
	}
	if len(ends) > 0 {
		t.Errorf("fields.go lacks %v", ends)
	}
}

func TestFindField(t *testing.T) {
	for name, want := range map[string]string{"far.site": "far site", "app": " app", "near.group": "near group", "near.app": "", "far.": "", "nothing": ""} {
		end, f, ok := FindField(name)
		got := end + " " + f.Name
		if !ok {
			got = ""
		}
		if got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

// contract/csv.md names the same columns as csv.go, and marks the same ones as needed.
func TestCSVColumnsAreThoseOfThePage(t *testing.T) {
	page, err := os.ReadFile("../../contract/csv.md")
	if err != nil {
		t.Fatal(err)
	}
	row := regexp.MustCompile("(?m)^\\| `([a-z-]+)` \\| (.*) \\|$")
	found := 0
	for _, m := range row.FindAllStringSubmatch(string(page), -1) {
		want, ok := CSVColumns[m[1]]
		if !ok {
			continue // the second table: what the values are
		}
		found++
		text := ""
		for i, c := range want {
			if i > 0 {
				text += ", "
			}
			if c = "`" + c + "`"; i < CSVNeeded[m[1]] {
				c = "**" + c + "**"
			}
			text += c
		}
		if m[2] != text {
			t.Errorf("%s: the page says %s, and csv.go says %s", m[1], m[2], text)
		}
	}
	if found != len(CSVColumns) || len(CSVNeeded) != len(CSVColumns) {
		t.Errorf("the page has %d kinds, csv.go has %d and %d", found, len(CSVColumns), len(CSVNeeded))
	}
}

// The API has the same words as the model. Each list stands in both, because one is generated.
func TestTheAPIHasTheSameWords(t *testing.T) {
	for _, c := range []struct {
		name  string
		words []string
		valid func(string) bool
	}{
		{"role", roleWords, func(w string) bool { return apitypes.InterfaceRole(w).Valid() }},
		{"mark", markWords, func(w string) bool { return apitypes.FlowRecordMark(w).Valid() }},
		{"initiator", initiatorWords, func(w string) bool { return apitypes.FlowRecordInitiator(w).Valid() }},
		{"kind of site", siteKindWords, func(w string) bool { return apitypes.SiteKind(w).Valid() }},
		{"kind of connection", []string{"", ConnectionVPN, ConnectionZeroTrust, ConnectionPartner}, func(w string) bool { return apitypes.ConnectionKind(w).Valid() }},
		{"use of a tunnel", []string{"", TunnelAny, TunnelMain, TunnelBackup}, func(w string) bool { return apitypes.TunnelInputUse(w).Valid() }},
		{"wrap of a tunnel", []string{"", tunnels.ESP.String(), tunnels.ESPInUDP.String(), tunnels.UDP.String(), tunnels.TLS.String(), tunnels.Control.String()}, func(w string) bool { return apitypes.TunnelWrapWrap(w).Valid() }},
	} {
		for _, w := range c.words[1:] {
			if !c.valid(w) {
				t.Errorf("the API has no %s %q", c.name, w)
			}
		}
	}
	for _, k := range []EventKind{EventTemplate, EventRestart, EventSilent, EventBack, EventSampled, EventEgress, EventClock, EventNewIndex, EventDomain} {
		if !apitypes.RouterEventKind(k).Valid() {
			t.Errorf("the API has no event %q", k)
		}
	}
}
