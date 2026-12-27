package healthcheck

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// ContentType is that of the figures for Prometheus.
const ContentType = "text/plain; version=0.0.4; charset=utf-8"

// Metrics writes the figures of GET /metrics: the state that the pages show, and the last minute of the collector. c is nil
// when it is not known. Then its figures are not there: a 0 would look like a quiet network. No figure names a router, a
// site or an address, so the number of lines never grows.
func Metrics(w io.Writer, version string, s *apitypes.Status, c *model.CollectorMinute) error {
	var b strings.Builder
	add := func(name, help string, value float64) {
		fmt.Fprintf(&b, "# HELP flo_%s %s\n# TYPE flo_%s gauge\nflo_%s %s\n", name, help, name, name, strconv.FormatFloat(value, 'g', -1, 64))
	}
	known := func(name, help string, value *float64) {
		if value != nil {
			add(name, help, *value)
		}
	}
	fmt.Fprintf(&b, "# HELP flo_info The version of flo.\n# TYPE flo_info gauge\nflo_info{version=%q} 1\n", version)
	if s != nil {
		if !s.Newest.IsZero() {
			add("newest_flow_age_seconds", "Age of the newest flow that can be searched.", float64(s.AgeSeconds))
		}
		add("records_per_second", "Flow records a second, mean of the last full minute.", s.RecordsPerSecond)
		add("routers_reporting", "Routers that send.", float64(s.RoutersReporting))
		add("routers_expected", "Routers that should send.", float64(s.RoutersExpected))
		known("coverage_hour_ratio", "Share of the traffic of the past hour that the totals have.", s.CoverageHour)
		add("spool_records", "Flow records that wait for the flow database.", float64(s.SpoolRecords))
		add("spool_ratio", "How full the spool is.", s.SpoolShare)
		known("disk_days_left", "Days until the disk of the flow database is full.", s.DiskDaysLeft)
		add("senders_waiting", "Senders that are not registered.", float64(s.SendersWaiting))
		add("faults", "Faults that flo status names.", float64(len(s.Faults)))
	}
	if c != nil {
		for _, x := range []struct {
			name, help string
			value      float64
		}{
			{"collector_minute_timestamp_seconds", "Start of the minute that the next figures are of.", float64(c.Time)},
			{"collector_packets", "Packets that came in the minute.", float64(c.Packets)},
			{"collector_records", "Flow records that came in the minute.", float64(c.Records)},
			{"collector_records_peak_10s", "Flow records in the busiest 10 seconds of the minute.", float64(c.Peak10s)},
			{"collector_kernel_drops", "Packets that the kernel dropped in the minute: flod did not read them in time.", float64(c.KernelDrops)},
			{"collector_unknown_packets", "Packets in the minute from senders that are not registered.", float64(c.Unknown)},
			{"collector_broken_packets", "Packets in the minute that could not be read.", float64(c.Broken)},
			{"collector_records_not_stored", "Flow records of the minute that were given up, because the spool was full.", float64(c.NotStored)},
			{"collector_oldest_waiting_seconds", "Age of the oldest flow that waits for the flow database.", float64(c.OldestMs) / 1000},
			{"collector_write_seconds", "Mean time to write one batch.", float64(c.WriteMs) / 1000},
			{"collector_searchable_seconds", "Mean time from the arrival of a flow until it can be searched.", float64(c.SearchableMs) / 1000},
			{"host_cpu_ratio", "Share of the processor of the server that is in use.", float64(c.CPUPercent) / 100},
			{"host_memory_used_bytes", "Memory of the server that is in use.", float64(c.MemoryUsed)},
			{"host_memory_bytes", "Memory of the server.", float64(c.MemoryAll)},
			{"flow_disk_used_bytes", "Used space on the disk of the flows.", float64(c.DiskUsed)},
			{"flow_disk_bytes", "Size of the disk of the flows.", float64(c.DiskAll)},
		} {
			add(x.name, x.help, x.value)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}
