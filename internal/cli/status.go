package cli

import (
	"errors"
	"net/http"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/client"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/spool"
)

func init() { register(groupAsk, newStatus) }

func newStatus(a *App) *cobra.Command {
	var socket string
	c := &cobra.Command{
		Use:   "status",
		Short: "Show whether flows arrive, and what is wrong",
		Long: "Show how fresh and how complete the data is, how many routers send, and what is wrong now.\n" +
			"It is always about your own network, also while the pages show the demo.\n" +
			"When flo-api or its database does not answer, the collector of this server says what it knows. The command ends with 4 or 1 then.\n" +
			"A fault does not change the exit code: a monitoring system should use flo check health.",
		Example: "  flo status\n  flo status -o json",
		Args:    cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			s, err := do[apitypes.Status](c.Context(), a, http.MethodGet, "/status?network=own", nil)
			if p, ok := errors.AsType[apitypes.Problem](err); a.server == "" && (errors.Is(err, client.ErrAway) || ok && p.Status >= 500) {
				return a.collectorStatus(c, socket, err)
			}
			if err != nil {
				return err
			}
			v, err := a.serverVersion(c.Context())
			if err != nil {
				return err
			}
			if a.tz, err = time.LoadLocation(v.TimeZone); err != nil {
				return err
			}
			t := statusTable(s, a.tz)
			if v.Demo {
				t.Notes = append(t.Notes, "This is your own network. The pages and the other commands show the demo network now.")
			}
			return a.Print(s, t)
		},
	}
	socketFlag(c.Flags(), &socket)
	return c
}

func statusTable(s apitypes.Status, zone *time.Location) Table {
	return Table{Upright: true, Columns: []Column{
		{Name: "newest", Title: "NEWEST DATA", Show: showTime(zone)}, {Name: "age_seconds", Title: "ITS AGE", Show: func(v any) string { return age(int64(number(v))) }},
		{Name: "coverage_hour", Title: "COVERAGE, PAST HOUR", Show: showShare}, {Name: "records_per_second", Title: "RECORDS A SECOND", Show: showRate},
		{Name: "routers_reporting"}, {Name: "routers_expected"}, {Name: "senders_waiting", Title: "SENDERS THAT WAIT"},
		{Name: "spool_records", Title: "FLOWS THAT WAIT", Show: showCount}, {Name: "spool_share", Title: "SPOOL IN USE", Show: showPercent},
		{Name: "disk_days_left", Title: "SPACE FOR", Show: showSpace}, {Name: "servers_counted", Title: "SERVERS COUNTED", Show: showTime(zone)},
		{Name: "pairs_counted", Title: "HOST PAIRS COUNTED", Show: showTime(zone)}, {Name: "tunnels_counted", Title: "TUNNELS COUNTED", Show: showTime(zone)}, {Name: "alerts_open", Title: "ALERTS TO SHOW"},
	}, Rows: [][]any{{moment(s.Newest), known(s.AgeSeconds), known(s.CoverageHour), s.RecordsPerSecond, s.RoutersReporting, s.RoutersExpected, s.SendersWaiting, s.SpoolRecords, s.SpoolShare, known(s.DiskDaysLeft), known(s.ServersCounted), known(s.PairsCounted), known(s.TunnelsCounted), s.AlertsOpen}},
		Notes: faultNotes(s.Faults, "flo knows of no fault.")}
}

// showSpace says how long it takes until flo begins to remove data before its time.
func showSpace(v any) string {
	if number(v) == 0 {
		return "no more days: the limit of the disk is reached"
	}
	return format.DaysLeft(number(v))
}

// showShare never says 100% of a share that is less.
func showShare(v any) string {
	if number(v) < 1 {
		return format.Partly(number(v))
	}
	return "100%"
}

// faultNotes gives none when there is no fault.
func faultNotes(faults []string, none string) []string {
	if len(faults) == 0 {
		return []string{none}
	}
	var out []string
	for _, f := range faults {
		out = append(out, "Fault: "+f)
	}
	return out
}

// collectorStatus asks the collector itself, for an outage of flo-api or its database: do flows still arrive, and how full is the
// spool? The error and the exit code still say what is wrong.
func (a *App) collectorStatus(c *cobra.Command, socket string, fault error) error {
	s, err := control.Dial(socket).Status(c.Context())
	if err != nil {
		return ExitError{exitCode(fault), errors.Join(fault, err)}
	}
	why := "flo-api has no figures now."
	if errors.Is(fault, client.ErrAway) {
		why = "flo-api does not answer."
	}
	last := s.Last
	t := Table{Upright: true, Columns: []Column{{Name: "collector"}, {Name: "version"}, {Name: "started"}, {Name: "last_minute"}, {Name: "records", Title: "RECORDS IN THAT MINUTE", Show: showCount},
		{Name: "unknown", Title: "PACKETS OF UNKNOWN SENDERS", Show: showCount}, {Name: "kernel_drops", Show: showCount}, {Name: "spool_records", Title: "FLOWS THAT WAIT", Show: showCount},
		{Name: "spool_bytes", Title: "SPOOL", Show: func(v any) string { return spool.Size(uint64(number(v))) }}, {Name: "spool_limit", Show: func(v any) string { return spool.Size(uint64(number(v))) }}},
		Rows:  [][]any{{last.Name, s.Version, s.Started, moment(minuteOf(last.Time)), int64(last.Records), int64(last.Unknown), int64(last.KernelDrops), int64(s.Spool.Records), int64(s.Spool.Bytes), int64(s.Spool.Limit)}},
		Notes: append([]string{why + " This is what the collector says of itself."}, faultNotes(s.Faults, "The collector knows of no fault of its own.")...)}
	if err := a.Print(s, t); err != nil {
		return err
	}
	return fault
}

// minuteOf is the start of a minute that the collector measured. Without one there is no time.
func minuteOf(unix int64) time.Time {
	if unix == 0 {
		return time.Time{}
	}
	return time.Unix(unix, 0).UTC()
}
