package api

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// TestTheLinesOfTheGuide: what First week tells people to type stands in the guide too, under a mark with the same name, and the other way round.
func TestTheLinesOfTheGuide(t *testing.T) {
	raw, err := os.ReadFile("../../docs/operations/routers.md")
	must(t, err)
	guide := map[string]string{}
	for _, m := range regexp.MustCompile("(?s)<!-- lines: ([a-z-]+ (?:ios-xe|junos)) -->\n```text\n(.*?)\n```\n").FindAllStringSubmatch(string(raw), -1) {
		guide[m[1]] = m[2]
	}
	if n := strings.Count(string(raw), "<!-- lines: "); n != len(guide) {
		t.Errorf("%d marks, and %d blocks under them", n, len(guide))
	}
	for name, x := range typed {
		for maker, lines := range map[string]string{"ios-xe": x.IosXe, "junos": x.Junos} {
			if name == "fields" { // they are a part of the whole example
				if maker == "ios-xe" && !strings.Contains(guide["example ios-xe"], lines) {
					t.Error("the flow records of the guide are others")
				}
				for line := range strings.Lines(lines) {
					if !strings.Contains(guide["example "+maker], strings.TrimSpace(line)) {
						t.Errorf("the example of the guide lacks %q", line)
					}
				}
			} else if guide[name+" "+maker] != lines {
				t.Errorf("%s %s: flo says\n%s\nand the guide\n%s", name, maker, lines, guide[name+" "+maker])
			}
			delete(guide, name+" "+maker)
		}
	}
	delete(guide, "example ios-xe")
	delete(guide, "example junos")
	for name := range guide {
		t.Errorf("the guide has lines for %s, and flo has none", name)
	}
}

// TestTheLinesOfMissingFields: only these, under the record that they belong to.
func TestTheLinesOfMissingFields(t *testing.T) {
	want := "flow record FLO-V4\n match interface input\n collect routing next-hop address ipv4\nflow record FLO-V6\n match interface input\n collect routing next-hop address ipv6"
	if got := fieldLines([]string{"INPUT_SNMP", "IPV4_NEXT_HOP", "SOMETHING_NEW"}).IosXe; got != want {
		t.Errorf("%s", got)
	}
	for name, x := range wantedFields {
		if n := strings.Count(fieldLines([]string{name}).IosXe, "\n"); n != 3 {
			t.Errorf("%s has %d lines in both records, and not 2: %+v", name, n-1, x)
		}
	}
}

// TestACheckWithSeveralFindings says each one once, and what to type for all of them.
func TestACheckWithSeveralFindings(t *testing.T) {
	a, b := finding{"One", "Do this.", typed["clock"]}, finding{"Two", "Do this.", typed["timeouts"]}
	got := check("clock", "Right", &finding{text: "Not known"}, []finding{a, b, a})
	clock, timeouts := typed["clock"], typed["timeouts"]
	want := apitypes.RouterLines{IosXe: clock.IosXe + "\n" + timeouts.IosXe, Junos: clock.Junos + "\n" + timeouts.Junos}
	if got.State != "fix" || got.Text != "One. Two. One" || got.Next != "Do this." || got.Lines != want {
		t.Errorf("%+v", got)
	}
	if got := check("clock", "Right", &finding{text: "Not known"}, nil); got.State != "unknown" || got.Text != "Not known" {
		t.Errorf("%+v", got)
	}
	if got := check("clock", "Right", nil, nil); got.State != "good" || got.Lines != (apitypes.RouterLines{}) {
		t.Errorf("%+v", got)
	}
}
