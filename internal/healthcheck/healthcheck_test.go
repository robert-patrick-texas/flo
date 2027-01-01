package healthcheck

import (
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/doctor"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func finding(s doctor.State, text string) doctor.Finding {
	return doctor.Finding{Check: "part", State: s, Text: text}
}

func TestLine(t *testing.T) {
	ok, warning, fault, unknown := finding(doctor.OK, "fine."), finding(doctor.Warning, "look."), finding(doctor.Fault, "broken."), finding(doctor.Unknown, "who knows.")
	for _, c := range []struct {
		findings []doctor.Finding
		line     string
		code     int
	}{
		{[]doctor.Finding{ok, ok}, "FLO OK - 2 checks are right", 0},
		{[]doctor.Finding{ok, warning}, "FLO WARNING - part: look", 1},
		{[]doctor.Finding{warning, unknown, fault}, "FLO CRITICAL - part: broken; part: look; part: who knows", 2},
		{[]doctor.Finding{ok, unknown}, "FLO UNKNOWN - part: who knows", 3},
		{[]doctor.Finding{unknown, warning}, "FLO WARNING - part: look; part: who knows", 1},
		{[]doctor.Finding{finding(doctor.Warning, "a | b\n  c.")}, "FLO WARNING - part: a / b c", 1},
		{nil, "FLO UNKNOWN - nothing was checked", 3},
		{[]doctor.Finding{warning, warning, warning, warning, warning, warning, fault}, "FLO CRITICAL - part: broken; part: look; part: look; part: look; part: look; and 2 more", 2},
	} {
		if line, code := Line(c.findings); line != c.line || code != c.code {
			t.Errorf("%q with %d, want %q with %d", line, code, c.line, c.code)
		}
	}
}

func TestMetrics(t *testing.T) {
	var b strings.Builder
	left := 41.5
	s := &apitypes.Status{Newest: time.Unix(1, 0), AgeSeconds: new(int64(42)), RecordsPerSecond: 8120, DiskDaysLeft: &left, ServersCounted: new(time.Unix(60, 0)), PairsCounted: new(time.Unix(120, 0))}
	if err := Metrics(&b, Figures{Version: "1.2.3", Commit: "abc1234", Status: s, Collector: &model.CollectorMinute{Records: 1 << 40, CPUPercent: 25}}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"flo_info{version=\"1.2.3\",commit=\"abc1234\"} 1\n", "\nflo_flow_database_up 1\n", "\nflo_newest_age_seconds 42\n", "\nflo_disk_days_left 41.5\n", "\nflo_servers_counted_timestamp_seconds 60\n", "\nflo_pairs_counted_timestamp_seconds 120\n", "until flo begins to remove data before its time. 0: the limit of the disk is reached.\n", "\nflo_collector_records 1.099511627776e+12\n", "\nflo_host_cpu_ratio 0.25\n"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("%q is not in\n%s", want, b.String())
		}
	}
	if strings.Contains(b.String(), "flow_limit") || strings.Contains(b.String(), "record_days") || strings.Contains(b.String(), "tunnels_counted") {
		t.Error("the limit is not measured and no tunnel is counted, and there is a figure for one of them")
	}
	if strings.Contains(b.String(), "coverage") {
		t.Error("the coverage is not known, and there is a figure for it")
	}
	for line := range strings.Lines(b.String()) {
		if !strings.HasPrefix(line, "# HELP flo_") && !strings.HasPrefix(line, "# TYPE flo_") && len(strings.Fields(line)) != 2 {
			t.Errorf("%q is no line that Prometheus reads", line)
		}
	}
	b.Reset()
	if err := Metrics(&b, Figures{Version: "1.2.3", DaysWanted: 10, Collector: &model.CollectorMinute{LimitBy: "max_size", LimitBytes: 90, LimitUsed: 80, RecordDays: 6}}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"\nflo_flow_limit_bytes 90\n", "\nflo_flow_limit_used_bytes 80\n", "\nflo_flow_record_days 6\n", "\nflo_flow_record_days_wanted 10\n"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("%q is not in\n%s", want, b.String())
		}
	}
	b.Reset()
	if err := Metrics(&b, Figures{Version: "1.2.3"}); err != nil || strings.Count(b.String(), "\n") != 6 || !strings.Contains(b.String(), "\nflo_flow_database_up 0\n") {
		t.Errorf("nothing is known, and it says (%v)\n%s", err, b.String())
	}
}
