package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/robert-patrick-texas/flo/internal/capture"
	"github.com/robert-patrick-texas/flo/internal/exporter"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const maxSenders = 10_000 // in one capture

// report is what flod read says of a capture.
type report struct {
	Datagrams int             `json:"datagrams"`
	Skipped   int             `json:"skipped"`   // not UDP over IP
	Fragments int             `json:"fragments"` // of packets that came in pieces: flo does not join them
	Cut       int             `json:"cut"`       // the file has only a part of them
	Flows     uint64          `json:"flows"`
	Packets   uint64          `json:"packets"`
	Bytes     uint64          `json:"bytes"`
	Waited    model.Amount    `json:"waited"` // of these: flows that came before their template. A program that does not wait lacks them
	Routers   []*routerReport `json:"routers"`
}

type routerReport struct {
	Address  netip.Addr          `json:"address"`
	Flows    uint64              `json:"flows"`
	Packets  uint64              `json:"packets"`
	Bytes    uint64              `json:"bytes"`
	Measured []*domainReport     `json:"measured"`
	Events   []model.RouterEvent `json:"events"`
}

type domainReport struct {
	Domain   uint32             `json:"domain"`
	Measures model.RouterMinute `json:"measures"` // of all minutes together
	State    *model.RouterState `json:"state"`
	minutes  map[int64]model.RouterMinute
}

const readUsage = "flod read [-json] [-to ADDRESS:PORT] FILE"

func readCapture(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("read", flag.ContinueOnError)
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), readUsage+"\n\nSays what is in a capture file (pcap), and stores nothing.")
		flags.PrintDefaults()
	}
	asJSON := flags.Bool("json", false, "print JSON")
	to := flags.String("to", "", "send the packets to this address and port, and read nothing")
	err := flags.Parse(args)
	file := flags.Arg(0)
	if err == nil && flags.NArg() > 1 { // options can stand after the file too
		err = flags.Parse(flags.Args()[1:])
		if flags.NArg() > 0 {
			file = ""
		}
	}
	switch {
	case errors.Is(err, flag.ErrHelp):
		return nil
	case err != nil:
		return err
	case file == "":
		return errors.New("give one capture file: " + readUsage)
	}
	if *to != "" {
		n, err := sendCapture(file, *to)
		if err == nil || errors.As(err, new(damaged)) {
			fmt.Fprintf(out, "sent %d packets to %s\n", n, *to)
		}
		return err
	}
	r, err := readFile(file)
	if err != nil && !errors.As(err, new(damaged)) {
		return err
	}
	if *asJSON {
		e := json.NewEncoder(out)
		e.SetIndent("", "  ")
		return errors.Join(e.Encode(r), err)
	}
	return errors.Join(r.print(out), err)
}

// damaged says that a capture ends too early, such as after a full disk. What stands before that is good.
type damaged struct{ error }

// each gives every packet of a capture to f.
func each(file string, f func(capture.Datagram) error) (*capture.Reader, error) {
	in, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	r, err := capture.NewReader(in)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	for {
		d, err := r.Next()
		if errors.Is(err, io.EOF) {
			return r, nil
		}
		if errors.Is(err, io.ErrUnexpectedEOF) {
			err = errors.New("the file ends in the middle of a packet")
		}
		if err != nil {
			return r, damaged{fmt.Errorf("%s: %w. The packets before that are read", file, err)}
		}
		if err := f(d); err != nil {
			return r, fmt.Errorf("%s: %w", file, err)
		}
	}
}

// readFile measures a capture with the same code that measures the routers. Every sender in it counts as registered. Of a
// damaged file it gives what is good, beside the error.
func readFile(file string) (*report, error) {
	s := &model.Settings{Format: model.SettingsFormat, Version: 1}
	r := &readSink{report: new(report), byID: map[uint32]*routerReport{}}
	known := map[netip.Addr]bool{}
	in, err := each(file, func(d capture.Datagram) error {
		a := d.From.Addr().Unmap()
		if r.Datagrams++; known[a] {
			return nil
		}
		if len(known) == maxSenders {
			return fmt.Errorf("it has more than %d senders", maxSenders)
		}
		known[a] = true
		id := uint32(model.FirstNumber + len(known))
		s.Routers = append(s.Routers, model.Router{ID: id, Name: a.String(), Address: a})
		r.byID[id] = &routerReport{Address: a}
		r.Routers = append(r.Routers, r.byID[id])
		return nil
	})
	if err != nil && !errors.As(err, new(damaged)) {
		return nil, err
	}
	r.Skipped, r.Fragments, r.Cut = in.Skipped, in.Fragments, in.Cut
	clock := new(model.TestClock)
	var g *exporter.Group
	last := int64(0)
	_, err = each(file, func(d capture.Datagram) error {
		at := d.At.UnixMilli()
		if g == nil {
			clock.Set(d.At)
			g = exporter.New(exporter.Config{Clock: clock, Log: slog.New(slog.DiscardHandler), Enricher: noSettings{}, Flows: r, Health: r,
				Limits: exporter.Limits{TemplateWait: 10 * time.Minute, Senders: 1}})
			g.Use(s)
		}
		if at/60_000 > last/60_000 {
			g.Settle()
			clock.Set(d.At)
			g.Tick()
		}
		last = max(last, at)
		g.Receive(d)
		return nil
	})
	if g == nil {
		return r.report, err
	}
	g.Settle()
	clock.Set(time.UnixMilli(last).Add(time.Minute + 3*time.Second)) // so that the last minute is over
	g.Tick()
	if err := g.Close(); err != nil { // the last flows are with r now
		return nil, err
	}
	r.Waited = g.Waited()
	return r.finish(), err
}

// noSettings knows nothing: a capture has no settings, so no interface has a role and no address a site.
type noSettings struct{}

func (noSettings) Use(*model.Settings) error { return nil }

func (noSettings) Enrich(r *model.Record, f *model.Flow) {
	*f = model.Flow{Record: *r, InRole: model.RoleNotSet, Mark: model.Kept}
	if r.InIf == 0 {
		f.InRole = model.RoleUnused
	}
	if r.Leaving {
		f.Mark = model.Extra
	}
}

// readSink adds up what the routers in a capture sent.
type readSink struct {
	*report
	mu   sync.Mutex
	byID map[uint32]*routerReport
}

func (r *readSink) Put(_ context.Context, flows []model.Flow) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range flows {
		f, t := &flows[i], r.byID[flows[i].Router]
		t.Flows, t.Packets, t.Bytes = t.Flows+1, t.Packets+f.Packets, t.Bytes+f.Bytes
	}
	return nil
}

func (r *readSink) PutHealth(_ context.Context, h model.Health) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, m := range h.Routers {
		if m.Packets+m.Broken+m.Copies > 0 {
			r.domain(m.Router, m.Domain).minutes[m.Time] = m
		}
	}
	for _, s := range h.States {
		r.domain(s.Router, s.Domain).State = &s
	}
	for _, e := range h.Events {
		if e.Kind != model.EventNewIndex { // a capture has no settings, so every interface is unknown
			r.byID[e.Router].Events = append(r.byID[e.Router].Events, e)
		}
	}
	return nil
}

func (r *readSink) domain(router, id uint32) *domainReport {
	t := r.byID[router]
	for _, d := range t.Measured {
		if d.Domain == id {
			return d
		}
	}
	d := &domainReport{Domain: id, minutes: map[int64]model.RouterMinute{}}
	t.Measured = append(t.Measured, d)
	return d
}

// finish works out the totals.
func (r *readSink) finish() *report {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range r.Routers {
		r.Flows, r.Packets, r.Bytes = r.Flows+t.Flows, r.Packets+t.Packets, r.Bytes+t.Bytes
		for _, d := range t.Measured {
			d.sum()
		}
		slices.SortFunc(t.Measured, func(a, b *domainReport) int { return int(int64(a.Domain) - int64(b.Domain)) })
	}
	return r.report
}

func (d *domainReport) sum() {
	s := &d.Measures
	for _, m := range d.minutes {
		s.Router, s.Domain, s.Reporting = m.Router, m.Domain, true
		s.Packets, s.Records, s.LostPackets, s.LostRecords = s.Packets+m.Packets, s.Records+m.Records, s.LostPackets+m.LostPackets, s.LostRecords+m.LostRecords
		s.Copies, s.Late, s.NoTemplate, s.BadTime = s.Copies+m.Copies, s.Late+m.Late, s.NoTemplate+m.NoTemplate, s.BadTime+m.BadTime
		s.Broken, s.Extra, s.Peak10s, s.Sampling = s.Broken+m.Broken, s.Extra+m.Extra, max(s.Peak10s, m.Peak10s), max(s.Sampling, m.Sampling)
		if m.Time >= s.Time {
			s.Time, s.ClockMs = m.Time, m.ClockMs
		}
	}
}

// sendCapture sends the payloads to another collector. To an address of this server each router has a sender of its own,
// 127.0.1.1 and up: a collector tells routers apart by it.
func sendCapture(file, to string) (sent int, err error) {
	target, err := net.ResolveUDPAddr("udp", to)
	if err != nil {
		return 0, err
	}
	conns := map[netip.Addr]*net.UDPConn{}
	defer func() {
		for _, c := range conns {
			_ = c.Close()
		}
	}()
	_, err = each(file, func(d capture.Datagram) error {
		a := d.From.Addr().Unmap()
		c := conns[a]
		if c == nil {
			if len(conns) == maxSenders {
				return fmt.Errorf("it has more than %d senders", maxSenders)
			}
			var own *net.UDPAddr
			if n := len(conns) + 1; target.IP.IsLoopback() && target.IP.To4() != nil {
				own = &net.UDPAddr{IP: net.IPv4(127, 0, byte(1+n/250), byte(1+n%250))}
			}
			if c, err = net.DialUDP("udp", own, target); err != nil {
				return err
			}
			conns[a] = c
		}
		if _, err := c.Write(d.Data); err != nil {
			return err
		}
		if sent++; sent%20 == 0 {
			time.Sleep(time.Millisecond) // the other collector may have a small buffer
		}
		return nil
	})
	return sent, err
}

func (r *report) print(out io.Writer) error {
	b := new(strings.Builder)
	fmt.Fprintf(b, "flows=%d packets=%d bytes=%d datagrams=%d skipped=%d fragments=%d cut=%d\n", r.Flows, r.Packets, r.Bytes, r.Datagrams, r.Skipped, r.Fragments, r.Cut)
	if r.Waited.Flows > 0 {
		fmt.Fprintf(b, "of these, came before their template: flows=%d packets=%d bytes=%d. Another program may leave them out\n", r.Waited.Flows, r.Waited.Packets, r.Waited.Bytes)
	}
	for _, t := range r.Routers {
		fmt.Fprintf(b, "\n%s  flows=%d packets=%d bytes=%d\n", t.Address, t.Flows, t.Packets, t.Bytes)
		for _, d := range t.Measured {
			d.print(b)
		}
		for _, e := range t.Events {
			fmt.Fprintf(b, "  %s  %s: %s\n", time.Unix(e.Time, 0).UTC().Format(time.DateTime), e.Kind, e.Detail)
		}
	}
	_, err := io.WriteString(out, b.String())
	return err
}

func clockWords(ms int64) string {
	if ms < 0 {
		return fmt.Sprintf("%d ms ahead", -ms)
	}
	return fmt.Sprintf("%d ms behind", ms)
}

// seen writes a number that the capture shows. 0 says that it shows none, and that is not the same as zero.
func seen(form string, n int64) string {
	if n == 0 {
		return "not seen"
	}
	return fmt.Sprintf(form, n)
}

func (d *domainReport) print(b *strings.Builder) {
	m := &d.Measures
	fmt.Fprintf(b, "  domain %d: %d records in %d packets, busiest 10 seconds %d records, clock %s\n", d.Domain, m.Records, m.Packets, m.Peak10s, clockWords(m.ClockMs))
	fmt.Fprintf(b, "    lost packets %d, lost records %d, late %d, copies %d, without template %d, broken %d, bad time %d, leaving %d\n",
		m.LostPackets, m.LostRecords, m.Late, m.Copies, m.NoTemplate, m.Broken, m.BadTime, m.Extra)
	s := d.State
	if s == nil {
		return
	}
	fmt.Fprintf(b, "    %s, sampling %s, active timeout %s, inactive %s, templates every %s, option data %v\n",
		s.Format, seen("1 in %d", int64(s.Sampling)), seen("%d s", s.ActiveMs/1000), seen("%d s", s.IdleMs/1000), seen("%d s", s.TemplateS), s.Options)
	for _, t := range s.Templates {
		names := make([]string, len(t.Fields))
		for i, f := range t.Fields {
			if names[i] = f.Name; f.Name == "" {
				names[i] = fmt.Sprintf("%d/%d", f.Vendor, f.Number)
			}
		}
		fmt.Fprintf(b, "    template %d: %s\n", t.ID, strings.Join(names, " "))
	}
	if len(s.Missing) > 0 {
		fmt.Fprintf(b, "    missing fields: %s\n", strings.Join(s.Missing, " "))
	}
}
