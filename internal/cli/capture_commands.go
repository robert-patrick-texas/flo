package cli

import (
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/spool"
)

func init() { register(groupServer, newCapture) }

// newCapture asks the collector itself, as flo spool does.
func newCapture(a *App) *cobra.Command {
	var socket string
	c := &cobra.Command{
		Use:   "capture",
		Short: "Write what the routers send to a file",
		Long: "Write the packets that arrive to a pcap file. Use it to look into a fault, or to compare flo with another tool. Run these commands as root on the server of flo.\n" +
			"A capture holds real addresses: treat it like the flows. To read one: /opt/flo/bin/flod read FILE",
	}
	collector := a.collector(c, &socket)
	c.AddCommand(captureStart(a, collector), captureStop(a, collector), captureStatus(a, collector))
	return c
}

func captureStart(a *App, collector func() control.Collector) *cobra.Command {
	var router string
	var size int
	last := 5 * time.Minute
	c := &cobra.Command{
		Use:     "start FILE",
		Short:   "Begin a capture. It ends by itself",
		Long:    "FILE is the name of a new file in the folder of the option capture.directory. The capture ends after its time, or at its size.",
		Example: "  flo capture start s01.pcap --router s01-wan-r01 --for 5m\n  flo capture start all.pcap --size 100",
		Args:    cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			q := control.CaptureRequest{File: args[0], Router: router, Bytes: int64(size) << 20, Seconds: int64(last.Seconds())}
			if q.Seconds < 1 {
				return usage("give --for a time of 1 second or more")
			}
			if err := collector().Capture(c.Context(), q); err != nil {
				return err
			}
			return a.Say(fmt.Sprintf("The capture %s has begun. It ends in %s at the latest. To see it: flo capture status", args[0], span(last)))
		},
	}
	c.Flags().StringVar(&router, "router", "", "only this router, by `name` or by the address that it sends from")
	c.Flags().Func("for", "longest `time`, such as 90s, 5m or 1h (default 5m)", durationOf(&last))
	c.Flags().IntVar(&size, "size", 0, "largest size in `MB` (default: the option capture.max_size)")
	return c
}

func captureStop(a *App, collector func() control.Collector) *cobra.Command {
	return &cobra.Command{
		Use: "stop", Short: "End the capture that runs", Example: "  flo capture stop", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			s, err := collector().Status(c.Context())
			if err != nil {
				return err
			}
			if s.Capture == nil {
				return a.Say("No capture runs.")
			}
			if !s.Capture.Running {
				return broken(s.Capture)
			}
			if err := collector().Capture(c.Context(), control.CaptureRequest{}); err != nil {
				return err
			}
			return a.Say("The capture " + s.Capture.File + " has ended.")
		},
	}
}

// broken says of a capture that ended by itself that its file is not whole. Else a person takes it for a whole one.
func broken(x *control.CaptureStatus) error { return errors.New("no capture runs, and " + x.Fault) }

func captureStatus(a *App, collector func() control.Collector) *cobra.Command {
	return &cobra.Command{
		Use: "status", Short: "Show the capture that runs", Example: "  flo capture status", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			s, err := collector().Status(c.Context())
			if err != nil {
				return err
			}
			t := Table{Columns: []Column{{Name: "file"}, {Name: "started"}, {Name: "packets", Show: showCount}, {Name: "bytes", Title: "SIZE", Show: func(v any) string { return spool.Size(uint64(number(v))) }}}}
			if s.Capture == nil {
				t.Notes = []string{"No capture runs."}
				if a.people() {
					t.Columns = nil
				}
				return a.Print(struct {
					Capture *control.CaptureStatus `json:"capture"`
				}{}, t)
			}
			x := s.Capture
			if !x.Running {
				return broken(x)
			}
			if x.Fault != "" {
				t.Notes = []string{"Fault: " + x.Fault}
			}
			t.Rows = [][]any{{x.File, x.Started, x.Packets, x.Bytes}}
			return a.Print(struct {
				Capture *control.CaptureStatus `json:"capture"`
			}{x}, t)
		},
	}
}
