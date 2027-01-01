package healthcheck

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// ContentType is that of the figures for Prometheus.
const ContentType = "text/plain; version=0.0.4; charset=utf-8"

// Figures are what GET /metrics gives. What is nil is not known.
type Figures struct {
	Version, Commit string
	Status          *apitypes.Status // the state that the pages show. nil: the flow database does not answer
	Collector       *model.CollectorMinute
	Alerts          *int64 // the open ones that the reader may see
	DaysWanted      int    // retention.flow_days
}

// Metrics writes the figures. One that is not known is not there: a 0 would look like a quiet network. No figure names a router,
// a site or an address, so the number of lines never grows.
func Metrics(w io.Writer, f Figures) error {
	s, c := f.Status, f.Collector
	var b strings.Builder
	add := func(name, help string, value float64) {
		fmt.Fprintf(&b, "# HELP flo_%s %s\n# TYPE flo_%s gauge\nflo_%s %s\n", name, help, name, name, strconv.FormatFloat(value, 'g', -1, 64))
	}
	known := func(name, help string, value *float64) {
		if value != nil {
			add(name, help, *value)
		}
	}
	fmt.Fprintf(&b, "# HELP flo_info The version of flo.\n# TYPE flo_info gauge\nflo_info{version=%q,commit=%q} 1\n", f.Version, f.Commit)
	if f.Alerts != nil {
		add("alerts_open", "Open alerts that this reader may see.", float64(*f.Alerts))
	}
	if s == nil {
		add("flow_database_up", "1 when the flow database answers.", 0)
	} else {
		add("flow_database_up", "1 when the flow database answers.", 1)
		if s.AgeSeconds != nil {
			add("newest_age_seconds", "Age of the newest flow that can be searched.", float64(*s.AgeSeconds))
		}
		add("records_per_second", "Flow records a second, mean of the last full minute.", s.RecordsPerSecond)
		add("routers_reporting", "Routers that send.", float64(s.RoutersReporting))
		add("routers_expected", "Routers that should send.", float64(s.RoutersExpected))
		known("coverage_ratio", "Share of the traffic of the past hour that the totals have.", s.CoverageHour)
		add("spool_records", "Flow records that wait for the flow database.", float64(s.SpoolRecords))
		add("spool_ratio", "How full the spool is.", s.SpoolShare)
		known("disk_days_left", "Days until flo begins to remove data before its time. 0: the limit of the disk is reached.", s.DiskDaysLeft)
		for _, x := range []struct {
			name, help string
			until      *time.Time
		}{
			{"servers", "The traffic of the enterprise servers is counted", s.ServersCounted},
			{"pairs", "Host pairs are counted", s.PairsCounted},
			{"tunnels", "The traffic of VPN and partners is counted", s.TunnelsCounted},
		} {
			if x.until != nil {
				add(x.name+"_counted_timestamp_seconds", x.help+" for all that was stored before this moment.", float64(x.until.Unix()))
			}
		}
		add("senders_waiting", "Senders that are not registered.", float64(s.SendersWaiting))
		add("faults", "Faults that flo status names.", float64(len(s.Faults)))
	}
	if c != nil {
		for _, x := range ofCollector(c, f.DaysWanted) {
			add(x.name, x.help, x.value)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

type figure struct {
	name, help string
	value      float64
}

// ofCollector gives the figures of its last minute. What flod did not measure of the limit is not there.
func ofCollector(c *model.CollectorMinute, daysWanted int) []figure {
	out := []figure{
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
	}
	if c.LimitBy != "" {
		out = append(out, figure{"flow_limit_bytes", "How much the nearest of the options retention.disk_percent, disk_free and max_size allows.", float64(c.LimitBytes)},
			figure{"flow_limit_used_bytes", "How much counts against that option.", float64(c.LimitUsed)},
			figure{"flow_record_days", "Whole days of flow records that are there, without today.", float64(c.RecordDays)},
			figure{"flow_record_days_wanted", "Days of flow records that flo keeps when there is space: retention.flow_days.", float64(daysWanted)})
	}
	return out
}
