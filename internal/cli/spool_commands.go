package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/control"
)

func init() { register(groupServer, newSpool) }

// newSpool asks the collector itself, over its socket. So it works while flo-api and both databases are down.
func newSpool(a *App) *cobra.Command {
	var socket string
	c := &cobra.Command{
		Use:   "spool",
		Short: "Flows that wait on disk for the flow database",
		Long:  "The spool keeps each flow on disk until the flow database has it. Run these commands as root on the server of flo.",
	}
	collector := a.collector(c, &socket)
	c.AddCommand(spoolStatus(a, collector), spoolDrain(a, collector), spoolReplay(a, collector))
	return c
}

// collector is for a command that works only with the collector of this server.
func (a *App) collector(c *cobra.Command, socket *string) func() control.Collector {
	c.PersistentPreRunE = func(*cobra.Command, []string) error {
		if a.server != "" { // else a drain meant for another server would stop this one
			return usage("flo %s works only on the server of flo itself: sign in there, and leave out --server and FLO_SERVER", c.Name())
		}
		return nil
	}
	socketFlag(c.PersistentFlags(), socket)
	return func() control.Collector { return control.Dial(*socket) }
}

func socketFlag(f interface {
	StringVar(*string, string, string, string)
	MarkHidden(string) error
}, socket *string) {
	f.StringVar(socket, "socket", control.Socket, "socket of the collector")
	_ = f.MarkHidden("socket") // for tests
}

func spoolStatus(a *App, collector func() control.Collector) *cobra.Command {
	return &cobra.Command{
		Use:     "status",
		Short:   "Show what waits, and how far each database is",
		Example: "  flo spool status\n  flo spool status -o json",
		Args:    cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			s, err := collector().Status(c.Context())
			if err != nil {
				return err
			}
			return a.Print(spoolState{s.Spool, s.Faults}, spoolTable(s.Spool, s.Faults, time.Now()))
		},
	}
}

// spoolState is what a script reads. Without the faults a full spool would look healthy.
type spoolState struct {
	control.SpoolStatus
	Faults []string `json:"faults"`
}

func spoolTable(s control.SpoolStatus, faults []string, now time.Time) Table {
	t := Table{Columns: []Column{{Name: "database"}, {Name: "stored_batch"}, {Name: "newest_batch"}, {Name: "error"}}}
	for _, d := range s.Databases {
		t.Rows = append(t.Rows, []any{d.Name, d.Stored, s.Batch, d.Error})
	}
	if s.Records == 0 {
		t.Notes = append(t.Notes, "No flow waits.")
	} else { // for all databases together: a batch stays until the last one has it
		t.Notes = append(t.Notes, fmt.Sprintf("%d flows wait (%s), the oldest for %s. The option spool.max_size lets the spool take %s.", s.Records, spoolSize(s.Bytes), now.Sub(s.Oldest).Round(time.Second), spoolSize(s.Limit)))
	}
	if s.Hold != nil {
		t.Notes = append(t.Notes, fmt.Sprintf("A job of flo-worker holds the delivery. It ends at %s at the latest.", s.Hold.Ends.UTC().Format(time.RFC3339)))
	}
	t.Notes = append(t.Notes, faults...)
	return t
}

func spoolDrain(a *App, collector func() control.Collector) *cobra.Command {
	limit := 5 * time.Minute
	c := &cobra.Command{
		Use:   "drain",
		Short: "Stop receiving, and store all that waits",
		Long: "The collector stops receiving flows and stores everything that waits. Use it before you move the server or the disk of the spool.\n" +
			"flo receives no flows after it. To begin again: systemctl restart flod",
		Example: "  flo spool drain --limit 10m",
		Args:    cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if err := collector().Drain(c.Context(), limit); err != nil {
				return err
			}
			return a.Say("The spool is empty. The collector receives nothing now. To begin again: systemctl restart flod")
		},
	}
	c.Flags().Func("limit", "longest `time` to wait, such as 90s or 10m (default 5m)", durationOf(&limit))
	return c
}

func spoolReplay(a *App, collector func() control.Collector) *cobra.Command {
	var last time.Duration
	c := &cobra.Command{
		Use:   "replay",
		Short: "Send stored batches to the flow database again",
		Long: "The spool keeps stored batches for a day at most. Send them again after the flow database lost its newest data, such as with a disk.\n" +
			"A batch that a table has is not stored twice. A replay fills what is missing at the end of a table, and not a hole in the middle.\n" +
			"Flows that the flow database had before do not count as waiting. The column STORED BATCH shows how far the replay is.",
		Example: "  flo spool replay --last 2h",
		Args:    cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if last == 0 {
				return usage("give --last with a time, such as --last 2h")
			}
			from := time.Now().Add(-last)
			if err := collector().Replay(c.Context(), from); err != nil {
				return err
			}
			return a.Say(fmt.Sprintf("All batches since %s go to the flow database again. flo spool status shows how far they are.", from.UTC().Format(time.RFC3339)))
		},
	}
	c.Flags().Func("last", "`time` to go back, such as 30m, 2h or 1d", durationOf(&last))
	return c
}

// spoolSize writes a size as the options do: 1 GB is 1024 MB.
func spoolSize(bytes uint64) string {
	size, unit := float64(bytes), "bytes"
	for _, larger := range []string{"KB", "MB", "GB", "TB"} {
		if size < 1024 {
			break
		}
		size, unit = size/1024, larger
	}
	if unit == "bytes" {
		return fmt.Sprintf("%.0f bytes", size)
	}
	return fmt.Sprintf("%.1f %s", size, unit)
}
