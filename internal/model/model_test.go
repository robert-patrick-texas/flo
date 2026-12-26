package model

import (
	"encoding"
	"math"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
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
		{"exactly 60 seconds is still good", Record{Start: at - 60_000, End: at, Received: at + 1_000}, 60_000, 0, false},
		{"two minutes behind", Record{Start: at - 180_000, End: at - 120_000, Received: at}, 120_000, 120_000, false},
		{"a late record keeps its time", Record{Start: at - 7_200_000, End: at - 7_140_000, Received: at}, 0, 0, false},
		{"times of 1970", Record{Start: 0, End: 1_000, Received: at}, 0, at - 1_000, true},
		{"an end in the future", Record{Start: at, End: at + 600_000, Received: at}, 0, -600_000, true},
	} {
		shift, bad := c.r.ShiftFor(c.clock)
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
	for _, c := range []struct {
		m    RouterMinute
		want float64
	}{
		{RouterMinute{Reporting: false, Records: 0}, 0},
		{RouterMinute{Reporting: true, Records: 0}, 1}, // quiet, and not silent
		{RouterMinute{Reporting: true, Records: 90, LostRecords: 6, NoTemplate: 4}, 0.9},
		{RouterMinute{Reporting: true, Records: 90, Sampling: 1}, 1},
		{RouterMinute{Reporting: true, Records: 90, Sampling: 100}, 0.01},
	} {
		if got := c.m.Coverage(); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%+v: %v, want %v", c.m, got, c.want)
		}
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
	for _, bad := range []TimeRange{{}, {Last: "h"}, {Last: "0h"}, {Last: "-1h"}, {Last: "99999999999h"}, {Last: "4000d"}, {Last: "1w"}, {From: now, To: now}} {
		if _, _, err := Resolve(bad, now, zone); err == nil {
			t.Errorf("%+v is a period", bad)
		}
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
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".settings*")); len(left) > 0 {
		t.Errorf("these files stayed: %v", left)
	}
}

// The page for people and the list for programs name the same fields, with the same marks.
func TestFieldsAreThoseOfThePage(t *testing.T) {
	page, err := os.ReadFile("../../contract/query.md")
	if err != nil {
		t.Fatal(err)
	}
	_, table, _ := strings.Cut(string(page), "| Field | Value | Ends | Records | Meaning |")
	table, _, _ = strings.Cut(table, "\n\n")
	marks := map[string][2]bool{}
	for line := range strings.Lines(table) {
		cells := strings.Split(line, "|")
		if len(cells) < 6 {
			continue
		}
		for _, name := range regexp.MustCompile("`([a-z_]+)`").FindAllStringSubmatch(cells[1], -1) {
			marks[name[1]] = [2]bool{strings.TrimSpace(cells[3]) == "yes", strings.TrimSpace(cells[4]) == "yes"}
		}
	}
	for _, f := range Fields {
		got, ok := marks[f.Name]
		if !ok || got != [2]bool{f.Ends, f.Records} {
			t.Errorf("%s: the page says %v (there: %v), and fields.go says %v", f.Name, got, ok, [2]bool{f.Ends, f.Records})
		}
		delete(marks, f.Name)
	}
	if len(marks) > 0 {
		t.Errorf("fields.go lacks %v", marks)
	}
}

func TestFindField(t *testing.T) {
	for name, want := range map[string]string{"far.site": "far site", "app": " app", "near.app": "", "far.": "", "nothing": ""} {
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
	} {
		for _, w := range c.words[1:] {
			if !c.valid(w) {
				t.Errorf("the API has no %s %q", c.name, w)
			}
		}
	}
	for _, k := range []EventKind{EventTemplate, EventRestart, EventSilent, EventBack, EventSampled, EventEgress, EventClock, EventNewIndex} {
		if !apitypes.RouterEventKind(k).Valid() {
			t.Errorf("the API has no event %q", k)
		}
	}
}
