// Package healthcheck gives the state of flo to other programs: one line for Nagios and CheckMK, and figures for
// Prometheus.
package healthcheck

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/doctor"
)

// The exit codes of a Nagios plugin.
const (
	OK       = 0
	Warning  = 1
	Critical = 2
	Unknown  = 3
)

var words = map[int]string{OK: "OK", Warning: "WARNING", Critical: "CRITICAL", Unknown: "UNKNOWN"}

func codeOf(s doctor.State) int {
	switch s {
	case doctor.OK:
		return OK
	case doctor.Warning:
		return Warning
	case doctor.Fault:
		return Critical
	}
	return Unknown
}

// order is the worst first. A check that failed is worse than one that is right, and less than a warning that is sure.
var order = []int{Critical, Warning, Unknown, OK}

// most is how many findings stand in the line.
const most = 5

// Line gives one line with the worst first, and the exit code. The line goes to another system: it holds no line break and
// no "|", which begins the figures.
func Line(findings []doctor.Finding) (string, int) {
	bad := slices.DeleteFunc(slices.Clone(findings), func(f doctor.Finding) bool { return f.State == doctor.OK })
	slices.SortStableFunc(bad, func(a, b doctor.Finding) int {
		return cmp.Compare(slices.Index(order, codeOf(a.State)), slices.Index(order, codeOf(b.State)))
	})
	if len(findings) == 0 {
		return "FLO UNKNOWN - nothing was checked", Unknown
	}
	if len(bad) == 0 {
		return fmt.Sprintf("FLO OK - %d checks are right", len(findings)), OK
	}
	var parts []string
	for _, f := range bad[:min(most, len(bad))] {
		parts = append(parts, f.Check+": "+strings.TrimSuffix(clean(f.Text), "."))
	}
	if more := len(bad) - most; more > 0 {
		parts = append(parts, fmt.Sprintf("and %d more", more))
	}
	code := codeOf(bad[0].State)
	return "FLO " + words[code] + " - " + strings.Join(parts, "; "), code
}

func clean(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "|", "/")), " ")
}
