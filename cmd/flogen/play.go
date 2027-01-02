package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/truth"
)

// setup is what each command asks for.
type setup struct {
	out      string
	loopback bool
	now      bool
	minutes  int64
}

// common is what each command has. flags adds what changes the packets.
func (s *setup) common(c *cobra.Command) {
	c.Args = cobra.ExactArgs(1)
	c.Flags().StringVarP(&s.out, "out", "o", "", "folder for the settings and the truth (needed)")
	_ = c.MarkFlagRequired("out") // the flag is there
}

func (s *setup) flags(c *cobra.Command) {
	s.common(c)
	c.Flags().BoolVar(&s.loopback, "loopback", false, "give the routers addresses in 127.0.0.0/8, so that this host can send as each of them")
	c.Flags().BoolVar(&s.now, "now", false, "begin with this minute, and not with the time of the scenario")
	c.Flags().Int64Var(&s.minutes, "minutes", 0, "play only so many minutes")
}

// open reads the scenario, and writes the settings before anything is sent: flod needs them first.
func (s *setup) open(path string) (*flogen.Run, error) {
	sc, err := flogen.Load(path)
	if err != nil {
		return nil, err
	}
	if s.now {
		sc.From, sc.Clock = time.Now().UTC().Truncate(time.Minute), "system"
	}
	if s.minutes < 0 || s.minutes > sc.Minutes {
		return nil, fmt.Errorf("--minutes must be 1 to %d: the scenario has no more", sc.Minutes)
	}
	if s.minutes > 0 && s.minutes < sc.Minutes {
		if len(sc.Flows)+len(sc.Faults) > 0 {
			return nil, errors.New("--minutes is for random traffic only: this scenario names its flows or faults by their time")
		}
		sc.Minutes = s.minutes
	}
	r := &flogen.Run{Scenario: sc, Loopback: s.loopback}
	if err := r.Prepare(); err != nil {
		return nil, err
	}
	return r, r.Network.WriteFiles(s.out)
}

// play runs the scenario and writes the truth.
func (s *setup) play(ctx context.Context, r *flogen.Run, w io.Writer) error {
	began := time.Now()
	t, err := r.Play(ctx)
	if err != nil {
		return err
	}
	if err := truth.Write(filepath.Join(s.out, "truth.json"), t); err != nil {
		return err
	}
	if r.OnPacket == nil { // the command files
		_, err := fmt.Fprintf(w, "%s: the files are in %s, and nothing was sent\n%s", t.Scenario, s.out, mustShow(t))
		return err
	}
	return say(w, t, r.Records, time.Since(began))
}

func mustShow(t *model.Truth) string {
	must := truth.MustShow(t)
	return fmt.Sprintf("flo must show %d bytes, %d packets and %d flows from %s to %s\n",
		must.Bytes, must.Packets, must.Flows, t.From.Format(time.RFC3339), t.To.Format(time.RFC3339))
}

func say(w io.Writer, t *model.Truth, records uint64, took time.Duration) error {
	var sent, dropped, copied uint64
	for _, s := range t.Sent {
		sent, dropped, copied = sent+s.Packets, dropped+s.Dropped, copied+s.Copied
	}
	_, err := fmt.Fprintf(w, "%s: %d records in %d packets, in %.1f s. %d of the packets came twice, and %d more were left out\n%s",
		t.Scenario, records, sent, took.Seconds(), copied, dropped, mustShow(t))
	return err
}

func newFiles() *cobra.Command {
	s := new(setup)
	c := &cobra.Command{Use: "files <scenario>", Short: "Write the settings and the truth, and send nothing", RunE: func(c *cobra.Command, args []string) error {
		r, err := s.open(args[0])
		if err != nil {
			return err
		}
		return s.play(c.Context(), r, c.OutOrStdout())
	}}
	s.flags(c)
	return c
}

func newSend() *cobra.Command {
	s, to, rate := new(setup), "", 0
	c := &cobra.Command{Use: "send <scenario>", Short: "Send the packets to a collector",
		Long: `Send the packets of all routers over UDP. A scenario is sent as fast as --rate allows, whatever its own time is: flod then
needs collector.clock = "traffic". With --now it begins with this minute and takes as long as it says. Ctrl-C ends it, and it says what it has sent.`,
		RunE: func(c *cobra.Command, args []string) error {
			ports, err := addresses(to)
			if err != nil {
				return err
			}
			r, err := s.open(args[0])
			if err != nil {
				return err
			}
			if !s.now && r.Scenario.Clock == "system" {
				return errors.New("this scenario needs --now: a clock that is ahead shows only against the time of the collector")
			}
			if s.now {
				rate = max(rate, r.Scenario.Busiest()*5/4) // each second's packets go in the first 0.8 of it
			}
			from := r.Scenario.From.Unix()
			send := &flogen.Sender{To: ports, Rate: rate, Live: s.now, Judged: [2]int64{from + 30, from + 60*r.Scenario.Minutes - 1}}
			defer send.Close()
			put, finish := send.Ahead(c.Context())
			r.OnPacket = put
			var says bytes.Buffer // kept until the last packet has left: the traffic is made ahead
			err = errors.Join(s.play(c.Context(), r, &says), finish())
			if c.Context().Err() != nil { // the truth is that of the whole scenario, so only what has left can be said
				_, err = fmt.Fprintf(c.OutOrStdout(), "%s, stopped: %d records in %d packets\n", r.Scenario.Name, send.Records, send.Packets)
				return err
			}
			if err != nil {
				return err
			}
			if _, err := says.WriteTo(c.OutOrStdout()); err != nil {
				return err
			}
			if s.now {
				fmt.Fprintf(c.OutOrStdout(), "The sender was at most %.1f s late\n", send.Late.Seconds())
			}
			if send.Refused > 0 {
				return fmt.Errorf("nobody listened for %d packets on %s: they are lost, and the truth does not know it", send.Refused, to)
			}
			return nil
		}}
	s.flags(c)
	c.Flags().StringVar(&to, "to", "127.0.0.1:2055,127.0.0.1:4739", "where the collector listens: for NetFlow v9, and after a comma for IPFIX")
	c.Flags().IntVar(&rate, "rate", 100_000, "records a second at most. 0: no limit")
	return c
}

func addresses(text string) (to [2]netip.AddrPort, err error) {
	first, second, two := strings.Cut(text, ",")
	if !two {
		second = first
	}
	for i, a := range []string{first, second} {
		if to[i], err = netip.ParseAddrPort(strings.TrimSpace(a)); err != nil {
			return to, fmt.Errorf("--to needs an address and a port, such as 127.0.0.1:2055: %w", err)
		}
	}
	return to, nil
}

func newPcap() *cobra.Command {
	s, file, to := new(setup), "", ""
	c := &cobra.Command{Use: "pcap <scenario>", Short: "Write the packets to a capture file",
		RunE: func(c *cobra.Command, args []string) (err error) {
			at, err := netip.ParseAddr(to)
			if err != nil || !at.Is4() {
				return fmt.Errorf("--collector needs an IPv4 address, and not %q", to)
			}
			r, err := s.open(args[0])
			if err != nil {
				return err
			}
			f, err := os.Create(file)
			if err != nil {
				return err
			}
			defer func() { err = errors.Join(err, f.Close()) }()
			out, err := flogen.NewCapture(f, at)
			if err != nil {
				return err
			}
			r.OnPacket = out.Write
			if err := s.play(c.Context(), r, c.OutOrStdout()); err != nil {
				return err
			}
			return out.Close()
		}}
	s.flags(c)
	c.Flags().StringVarP(&file, "file", "f", "", "the capture file (needed)")
	c.Flags().StringVar(&to, "collector", "192.0.2.250", "address of the collector in the file")
	_ = c.MarkFlagRequired("file") // the flag is there
	return c
}
