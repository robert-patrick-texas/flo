package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/control"
	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const deadline = 20 * time.Second

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(deadline); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not in %s: %s", deadline, what)
		}
	}
}

// journal is a storage that writes what it gets to a file, line by line. So a test can count what a flod that was killed
// had stored.
type journal struct {
	noStorage
	file *os.File
}

type journalLine struct {
	Flows     int                    `json:"flows,omitempty"`
	Bytes     uint64                 `json:"bytes,omitempty"`
	Packets   uint64                 `json:"packets,omitempty"`
	Routers   []model.RouterMinute   `json:"routers,omitempty"`
	Senders   []model.Sender         `json:"senders,omitempty"`
	Coverage  []model.CoverageMinute `json:"coverage,omitempty"`
	Events    []model.RouterEvent    `json:"events,omitempty"`
	Collector model.CollectorMinute  `json:"collector,omitzero"`
}

func openJournal(path string) (*journal, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	return &journal{file: f}, err
}

func (j *journal) write(l journalLine) error {
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	_, err = j.file.Write(append(b, '\n')) // one write for each line: a kill leaves no half of one
	return err
}

func (j *journal) Put(_ context.Context, flows []model.Flow) error {
	l := journalLine{Flows: len(flows)}
	for i := range flows {
		l.Bytes, l.Packets = l.Bytes+flows[i].Bytes, l.Packets+flows[i].Packets
	}
	return j.write(l)
}

func (j *journal) PutHealth(_ context.Context, h model.Health) error {
	return j.write(journalLine{Routers: h.Routers, Senders: h.Senders, Coverage: h.Coverage, Events: h.Events, Collector: h.Collector})
}
func (j *journal) Faults() []string { return nil }

// told is what a journal says in the end: a row that was sent twice replaces itself.
type told struct {
	flows   uint64
	bytes   uint64
	packets uint64
	rows    map[[3]int64]model.RouterMinute
	drops   uint64
	senders []model.Sender
	events  []model.RouterEvent
	shares  map[coverage]float64
}

// coverage names one row of the coverage.
type coverage struct {
	site      uint32
	direction model.Direction
	time      int64
}

func readJournal(t *testing.T, path string) told {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	out := told{rows: map[[3]int64]model.RouterMinute{}, shares: map[coverage]float64{}}
	for d := json.NewDecoder(f); d.More(); {
		var l journalLine
		if err := d.Decode(&l); err != nil {
			t.Fatal(err)
		}
		out.flows, out.bytes, out.drops, out.senders = out.flows+uint64(l.Flows), out.bytes+l.Bytes, out.drops+l.Collector.KernelDrops, append(out.senders, l.Senders...)
		out.packets += l.Packets
		out.events = append(out.events, l.Events...)
		for _, c := range l.Coverage {
			out.shares[coverage{c.Site, c.Direction, c.Time}] = float64(c.Share)
		}
		for _, r := range l.Routers {
			out.rows[[3]int64{int64(r.Router), int64(r.Domain), r.Time}] = r
		}
	}
	return out
}

func (t told) sum() model.RouterMinute { return t.sumOf(func(model.RouterMinute) bool { return true }) }

func (t told) sumOf(which func(model.RouterMinute) bool) (s model.RouterMinute) {
	for _, r := range t.rows {
		if !which(r) {
			continue
		}
		s.Packets, s.Records, s.LostPackets, s.LostRecords = s.Packets+r.Packets, s.Records+r.Records, s.LostPackets+r.LostPackets, s.LostRecords+r.LostRecords
		s.NoTemplate, s.Copies, s.Late, s.Broken, s.NotStored = s.NoTemplate+r.NoTemplate, s.Copies+r.Copies, s.Late+r.Late, s.Broken+r.Broken, s.NotStored+r.NotStored
	}
	return s
}

// place is a folder with the options and the settings of a flod.
type place struct {
	dir, socket, journal string
}

// newPlace makes it with routers at 127.0.1.1 and up, each with an interface for hosts at index 1.
func newPlace(t *testing.T, listen string, routers, bufferMB int) place {
	t.Helper()
	dir := t.TempDir()
	p := place{dir: dir, socket: filepath.Join(dir, "run", "control.sock"), journal: filepath.Join(dir, "journal")}
	text := fmt.Sprintf("[settings]\ndirectory = %q\n[collector]\nlisten = [%q]\ndirectory = %q\nreceive_buffer = \"%d MB\"\n[capture]\ndirectory = %q\n",
		filepath.Join(dir, "published"), listen, filepath.Join(dir, "collector"), bufferMB, filepath.Join(dir, "capture"))
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "published"), 0o700); err != nil {
		t.Fatal(err)
	}
	p.publish(t, 1, routers)
	return p
}

func routerAddress(i int) netip.Addr { return netip.AddrFrom4([4]byte{127, 0, 1, byte(1 + i)}) }

func (p place) publish(t *testing.T, version uint32, routers int) {
	t.Helper()
	s := &model.Settings{Version: version, Sites: []model.Site{{ID: 101, Code: "S01", Kind: model.Gateway}}}
	for i := range routers {
		id := uint32(301 + i)
		s.Routers = append(s.Routers, model.Router{ID: id, Name: fmt.Sprintf("s01-wan-r%02d", i+1), Address: routerAddress(i), Site: 101})
		s.Interfaces = append(s.Interfaces, model.Interface{ID: 501 + uint32(i), Router: id, Role: model.RoleHosts, Indexes: []model.IndexPeriod{{Index: 1}}})
	}
	if err := model.WriteSettings(filepath.Join(p.dir, "published", settingsFile), s); err != nil {
		t.Fatal(err)
	}
}

// parts is makeParts with a journal.
func (p place) parts(_ context.Context, _ environment, _ model.Clock, s model.SettingsSource) (parts, error) {
	j, err := openJournal(p.journal)
	if err != nil {
		return parts{}, err
	}
	e := new(rolesOnly)
	return parts{enricher: e, storage: j}, e.Use(s.Current())
}

// startError runs a flod that must refuse to start.
func startError(t *testing.T, p place) error {
	t.Helper()
	c, err := config.Load(p.dir)
	if err != nil {
		t.Fatal(err)
	}
	return collect(t.Context(), environment{Config: func() *config.Config { return c }, Log: slog.New(slog.DiscardHandler), Ready: func() { t.Error("it started") }}, p.socket, p.parts)
}

// start runs flod in this process, until stop.
func (p place) start(t *testing.T) (flod control.Collector, stop func()) {
	t.Helper()
	c, err := config.Load(p.dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ready, ended := make(chan struct{}), make(chan error, 1)
	env := environment{Config: func() *config.Config { return c }, Log: slog.New(slog.NewTextHandler(t.Output(), nil)), Ready: func() { close(ready) }}
	go func() { ended <- collect(ctx, env, p.socket, p.parts) }()
	select {
	case <-ready:
	case err := <-ended:
		cancel()
		t.Fatal(err)
	}
	done := false
	stop = func() {
		if done {
			return
		}
		done = true
		cancel()
		select {
		case err := <-ended:
			if err != nil {
				t.Errorf("flod ended with %v", err)
			}
		case <-time.After(deadline):
			t.Fatal("flod did not end")
		}
	}
	t.Cleanup(stop)
	return control.Dial(p.socket), stop
}

// source sends the flows of one router in NetFlow v9, or in IPFIX for every second one. It counts what it sent.
type source struct {
	conn    net.Conn
	ipfix   bool
	seq     uint32
	records uint64
	packets uint64
	bytes   uint64
	buf     []byte
	made    int64 // the second of the records in buf
}

const perPacket = 20

func newSource(t *testing.T, i int, to string) *source {
	t.Helper()
	d := net.Dialer{LocalAddr: &net.UDPAddr{IP: routerAddress(i).AsSlice()}}
	c, err := d.Dial("udp", to)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return &source{conn: c, ipfix: i%2 == 1}
}

func (s *source) head(now time.Time) wire.Head {
	return wire.Head{Uptime: uint32(now.Unix()%1000)*1000 + 100_000, Time: uint32(now.Unix()), Sequence: s.seq}
}

func (s *source) packet(sets ...[]byte) []byte {
	if s.ipfix {
		return wire.IPFIX(s.head(time.Now()), sets...)
	}
	return wire.V9(s.head(time.Now()), sets...)
}

func (s *source) template(t *testing.T) {
	t.Helper()
	b := s.packet(wire.Set(0, wire.Template(256, wire.FlowV9...)))
	if s.ipfix {
		b = s.packet(wire.Set(2, wire.Template(256, wire.FlowIPFIX...)))
	}
	if _, err := s.conn.Write(b); err != nil {
		t.Fatal(err)
	}
	s.packets++
	if !s.ipfix {
		s.seq++
	}
}

// flows sends one packet of 20 records. It makes the records once for each second, so that it can send fast.
func (s *source) flows(t *testing.T) {
	now := time.Now()
	if s.made != now.Unix() || s.buf == nil {
		s.made = now.Unix()
		boot := s.made*1000 - int64(s.head(now).Uptime)
		if s.ipfix {
			boot = 0
		}
		f := wire.Flow{Src: netip.MustParseAddr("192.0.2.10"), Dst: netip.MustParseAddr("203.0.113.9"), NextHop: netip.MustParseAddr("198.51.100.1"),
			Protocol: 17, In: 1, Out: 2, Bytes: 1000, Packets: 2, Start: s.made*1000 - 10_000, End: s.made*1000 - 1000}
		var body []byte
		for i := range perPacket {
			f.SrcPort = uint16(1024 + i)
			body = f.Record(body, boot)
		}
		s.buf = s.packet(wire.Set(256, body))
	}
	at := 12
	if s.ipfix {
		at = 8
	}
	binary.BigEndian.PutUint32(s.buf[at:], s.seq)
	if _, err := s.conn.Write(s.buf); err != nil {
		t.Error(err)
	}
	s.packets, s.records, s.bytes = s.packets+1, s.records+perPacket, s.bytes+perPacket*1000
	if s.ipfix {
		s.seq += perPacket
	} else {
		s.seq++
	}
}

// openMinutes reads the minutes that no flod has sent yet from the counters file.
func openMinutes(t *testing.T, dir string) (out []model.RouterMinute) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "collector", "counters.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Routers map[uint32]struct {
			Domains []struct {
				ID      uint32 `json:"id"`
				Minutes map[int64]struct {
					Packets     uint64 `json:"packets"`
					Records     uint64 `json:"records"`
					LostPackets uint64 `json:"lost_packets"`
					LostRecords uint64 `json:"lost_records"`
					NoTemplate  uint64 `json:"no_template"`
					Broken      uint64 `json:"broken"`
					Copies      uint64 `json:"copies"`
					Late        uint64 `json:"late"`
				} `json:"minutes"`
			} `json:"domains"`
		} `json:"routers"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	for id, r := range saved.Routers {
		for _, d := range r.Domains {
			for m, c := range d.Minutes {
				out = append(out, model.RouterMinute{Router: id, Domain: d.ID, Time: m * 60, Packets: c.Packets, Records: c.Records, LostPackets: c.LostPackets,
					LostRecords: c.LostRecords, NoTemplate: c.NoTemplate, Broken: c.Broken, Copies: c.Copies, Late: c.Late})
			}
		}
	}
	return out
}

// rolesOnly knows the role of each interface and nothing of addresses. It stands in for the package enrich.
type rolesOnly struct {
	roles atomic.Pointer[map[[2]uint32][]rolePeriod] // by router and index
}

type rolePeriod struct {
	model.IndexPeriod
	role model.Role
}

func (e *rolesOnly) Use(s *model.Settings) error {
	roles := map[[2]uint32][]rolePeriod{}
	for _, i := range s.Interfaces {
		for _, x := range i.Indexes {
			k := [2]uint32{i.Router, x.Index}
			roles[k] = append(roles[k], rolePeriod{x, i.Role})
		}
	}
	e.roles.Store(&roles)
	return nil
}

func (e *rolesOnly) Enrich(r *model.Record, f *model.Flow) {
	role := model.RoleNotSet
	if r.InIf == 0 {
		role = model.RoleUnused
	}
	at := time.UnixMilli(r.Exported + r.ClockShift)
	for _, p := range (*e.roles.Load())[[2]uint32{r.Router, r.InIf}] {
		if !p.From.After(at) && (p.To == nil || at.Before(*p.To)) {
			role = p.role
		}
	}
	unknown := model.Facts{Range: model.RangeUnassigned, Site: model.SiteUnknown, Scope: model.ScopePrivate, Class: model.ClassInternal}
	*f = model.Flow{Record: *r, InRole: role, Mark: model.Kept, Category: model.Unclassified, Rule: model.RuleNone, Initiator: model.ByUnknown,
		SrcFacts: unknown, DstFacts: unknown}
	if r.Leaving {
		f.Mark = model.Extra
	}
}
