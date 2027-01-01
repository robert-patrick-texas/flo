package flogen

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"maps"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// signs says in words what is unusual in the packets of each router. Nothing in it comes from the scenario.
func (r *reader) signs() map[string]string {
	out := map[string]string{}
	for router, s := range r.seen {
		var words []string
		add := func(yes bool, format string, a ...any) {
			if yes {
				words = append(words, fmt.Sprintf(format, a...))
			}
		}
		domains := 0
		for what := range s {
			domains += b2i(strings.HasPrefix(what, "domain "))
		}
		add(s["unregistered"] > 0, "unregistered")
		add(s["copies"] > 0, "copies")
		add(s["late"] > 0, "late")
		add(s["early"] > 0, "early")
		add(s["changes"] > 0, "%d changes", s["changes"])
		add(s["restarts"] > 0, "%d restarts", s["restarts"])
		add(r.lost[router] > 0, "gaps")
		add(s["clock"] != 0, "clock %d", s["clock"])
		add(s["vendor"] > 0, "vendor")
		add(s["leaving"] > 0 && s["entering"] > 0, "leaving too")
		add(s["leaving"] > 0 && s["entering"] == 0, "leaving only")
		add(s["sampling"] > 1, "sampling %d", s["sampling"])
		add(domains > 1, "%d domains", domains)
		add(s["longest"] > 60, "over 60 s")
		add(s["twice"] > 0, "twice")
		add(s["starts"] > 0, "one start")
		add(s["parts"] > 0, "parts")
		add(s["sampler"] > 0, "a sampler")
		if len(words) > 0 {
			out[router] = strings.Join(words, ", ")
		}
	}
	return out
}

// TestEachFaultIsInThePackets: a scenario has what its name says, at the routers that it names, and nowhere else.
func TestEachFaultIsInThePackets(t *testing.T) {
	const s01, s03, hub, inside = "s01-wan-r01", "s03-wan-r01", "dc1-hub-r01", "dc1-inside-r01"
	want := map[string]map[string]string{
		"case-clock-ahead":     {s03: "clock -600"},
		"case-clock-behind":    {s03: "clock 7200", inside: "clock 300", "dc2-hub-r01": "clock 59"},
		"case-copies":          {s01: "copies", hub: "copies"},
		"case-domains":         {hub: "4 domains", inside: "2 domains"},
		"case-egress":          {hub: "leaving too", s03: "leaving too"},
		"case-lans":            {"s06-wan-r01": "leaving too", "s16-wan-r01": "leaving too"},
		"case-egress-only":     {s03: "leaving only"},
		"case-juniper":         {"dc2-hub-r01": "1 restarts, gaps, over 60 s, one start", "s07-wan-r01": "over 60 s, one start"},
		"case-late":            {s01: "late", hub: "late", inside: "late"},
		"case-late-template":   {s03: "late, 2 changes"},
		"case-lost":            {s03: "gaps", inside: "gaps"},
		"case-pause":           {s03: "1 restarts"},
		"case-same-start":      {s03: "one start", "s04-wan-r01": "one start"},
		"case-sent-twice":      {s03: "twice", "s04-wan-r01": "twice"},
		"case-two-chips":       {s03: "over 60 s, one start, parts", hub: "over 60 s, one start, parts"},
		"case-unrated":         {s03: "a sampler"},
		"case-renumber":        {s01: "1 restarts"},
		"case-restart":         {s03: "1 restarts", inside: "1 restarts"},
		"case-sampled":         {s03: "sampling 100"},
		"case-silent":          {s03: "gaps"},
		"case-template-change": {s03: "2 changes", inside: "2 changes"}, // the templates of IPv4 and IPv6
		"case-template-late":   {s03: "early", inside: "early"},
		"case-timeouts":        {hub: "over 60 s", inside: "over 60 s"},
		"case-unregistered":    {s03: "unregistered"},
		"case-ways-silent":     {"dc2-inside-r01": "gaps"},
		"case-vendor-fields":   {inside: "vendor", "dc1-cloud-r01": "vendor"},
	}
	files, err := filepath.Glob("../../testdata/scenarios/case-*.toml")
	if err != nil || len(files) < len(want) {
		t.Fatalf("%d scenarios, %v", len(files), err)
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".toml")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := load(t, name)
			if want[name] == nil {
				s.Minutes = min(s.Minutes, 90)
				if len(s.Flows) == 0 {
					s.Minutes = 2
				}
			}
			r, _, _, rd := play(t, s)
			if got := rd.signs(); !maps.Equal(got, want[name]) {
				t.Errorf("the packets show %v, and must show %v", got, want[name])
			}
			tables(t, r, rd)
			if name == "case-timeouts" {
				timeouts(t, rd)
			}
		})
	}
}

// tables holds the interface table that each router sent against the settings.
func tables(t *testing.T, r *Run, rd *reader) {
	t.Helper()
	want, routers := map[string]bool{}, map[uint32]string{}
	for _, x := range r.Network.Settings.Routers {
		routers[x.ID] = x.Name
	}
	for _, f := range r.Network.Settings.Interfaces {
		for _, p := range f.Indexes {
			want[fmt.Sprintf("%s/%d=%s", routers[f.Router], p.Index, f.Name)] = true
		}
	}
	if !maps.Equal(rd.names, want) {
		t.Errorf("the routers name %d interfaces, and the settings have %d", len(rd.names), len(want))
	}
}

func timeouts(t *testing.T, rd *reader) {
	t.Helper()
	for router, want := range map[string][2]int64{"dc1-hub-r01": {120, 15}, "s03-wan-r01": {30, 10}, "dc1-inside-r01": {300, 30}, "s01-wan-r01": {60, 15}} {
		s := rd.seen[router]
		if s["longest"] > want[0] || s["longest"] <= want[0]/2 || s["waited"] != want[1] {
			t.Errorf("%s: the longest record has %d s and the longest wait is %d s, and its timeouts are %v", router, s["longest"], s["waited"], want)
		}
	}
}

// recordsOf plays a scenario and gives every flow record of the packets.
func recordsOf(t *testing.T, s *Scenario, each func(router string, rec map[uint16][]byte)) *Run {
	t.Helper()
	r := &Run{Scenario: s}
	if err := r.Prepare(); err != nil {
		t.Fatal(err)
	}
	rd := newReader(t, r.Network.Settings, func(from *model.Router, _ int64, rec map[uint16][]byte) { each(from.Name, rec) })
	r.OnPacket = rd.packet
	if _, err := r.Play(t.Context()); err != nil {
		t.Fatal(err)
	}
	return r
}

func ends(rec map[uint16][]byte) (src, dst, next netip.Addr) {
	of := func(four, six uint16) netip.Addr {
		a, _ := netip.AddrFromSlice(slices.Concat(rec[four], rec[six]))
		return a
	}
	return of(8, 27), of(12, 28), of(15, 62)
}

// TestTheLinkLocalNextHop: in number 7, the second router passes the flow to the first one over the user LAN.
func TestTheLinkLocalNextHop(t *testing.T) {
	var got []netip.Addr
	r := recordsOf(t, load(t, "flow-07"), func(router string, rec map[uint16][]byte) {
		if router == "s01-wan-r02" {
			_, _, next := ends(rec)
			got = append(got, next)
		}
	})
	first := r.Network.routers["s01-wan-r01"].ifs["hosts"]
	slices.SortFunc(got, netip.Addr.Compare)
	if want := []netip.Addr{first.addr[0], first.local}; !slices.Equal(got, want) || !got[1].IsLinkLocalUnicast() || !slices.Contains(first.Addresses, got[1]) {
		t.Errorf("the next hops are %v, and must be %v", got, want)
	}
}

// TestTheFieldsOfARecord looks at what no total shows: the AS numbers and the TCP flags.
func TestTheFieldsOfARecord(t *testing.T) {
	s := load(t, "hour")
	s.Minutes = 1
	numbers := map[netip.Addr]uint64{}
	n := NewNetwork(s.Network)
	as := func(a netip.Addr) uint64 {
		if v, ok := numbers[a]; ok {
			return v
		}
		for _, row := range n.tables()["as-data"] {
			if netip.MustParsePrefix(row[0]).Contains(a) {
				var v uint64
				if _, err := fmt.Sscan(row[1], &v); err != nil {
					t.Fatal(err)
				}
				numbers[a] = v
				return v
			}
		}
		numbers[a] = 0
		return 0
	}
	outside, wrong := 0, 0
	recordsOf(t, s, func(router string, rec map[uint16][]byte) {
		src, dst, _ := ends(rec)
		flags := uint64(0)
		if rec[4][0] == tcp {
			flags = 0x1b
		}
		if num(rec[16]) != as(src) || num(rec[17]) != as(dst) || num(rec[6]) != flags {
			wrong++
			if wrong < 5 {
				t.Errorf("%s: %s > %s from AS %d to AS %d with the flags %x", router, src, dst, num(rec[16]), num(rec[17]), num(rec[6]))
			}
		}
		outside += b2i(as(src) != as(dst))
	})
	if outside == 0 {
		t.Error("no record has an AS number")
	}
}

// TestTheFirewallTranslates: at the Internet edge a flow has another address and another port, and the answer comes to them.
func TestTheFirewallTranslates(t *testing.T) {
	inside, out, back := map[uint64]bool{}, map[uint64]bool{}, map[uint64]bool{}
	pool := netip.MustParsePrefix("192.0.2.0/27")
	recordsOf(t, load(t, "case-nat"), func(router string, rec map[uint16][]byte) {
		src, dst, _ := ends(rec)
		switch {
		case router == "s01-wan-r01" && netip.MustParsePrefix("198.18.1.0/24").Contains(src):
			inside[num(rec[7])] = true
		case strings.HasPrefix(router, "dc1-inet") && pool.Contains(src):
			out[num(rec[7])] = true
		case strings.HasPrefix(router, "dc1-inet") && pool.Contains(dst):
			back[num(rec[11])] = true
		}
	})
	same := 0
	for p := range inside {
		same += b2i(out[p])
	}
	if len(inside) != 60 || same > 20 || !maps.Equal(out, back) {
		t.Errorf("%d ports inside, %d of them at the edge too. The edge has %d ports out and %d back", len(inside), same, len(out), len(back))
	}
}

// TestTheLineOfASite: the Internet answers to the public address of S05, whose router translates after it has metered.
func TestTheLineOfASite(t *testing.T) {
	s := load(t, "flow-17")
	s.Flows = []Spec{{From: "S05 users 3", To: "internet 5", Family: 4, Start: 5, Length: 8, Bytes: 6000, Packets: 10, ReplyBytes: 9000, ReplyPackets: 10, Via: []string{"line"}, ReplyVia: []string{"line"}}}
	var got []string
	recordsOf(t, s, func(_ string, rec map[uint16][]byte) {
		src, dst, _ := ends(rec)
		got = append(got, fmt.Sprintf("%s:%d > %s:%d", src, num(rec[7]), dst, num(rec[11])))
	})
	want := []string{"198.18.5.12:49152 > 198.51.100.69:443", "198.51.100.69:443 > 192.0.2.176:49152"}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("the records are %q, and must be %q", got, want)
	}
	_, x, c, _ := play(t, s)
	agree(t, x, c)
	if x.Organizations["ops"].In.Flows != 1 || x.Organizations["ops-field"].In.Flows != 0 || x.Hosts["192.0.2.176"].In.Flows != 1 {
		t.Errorf("the answer belongs to the public address: %+v, %+v", x.Organizations, x.Hosts)
	}
}

// TestPing: an echo request has the type 8, or 128 in IPv6, with an answer and without one, and when two routers share it.
func TestPing(t *testing.T) {
	for _, f := range []Spec{{}, {ReplyBytes: 1000, ReplyPackets: 10}, {Split: true}} {
		f.From, f.To, f.App, f.Start, f.Length, f.Bytes, f.Packets = "S01 users 1", "DC1 servers 1", "ping", 5, 8, 1000, 10
		s := load(t, "flow-01")
		s.Flows = []Spec{f}
		got := map[string]bool{}
		recordsOf(t, s, func(_ string, rec map[uint16][]byte) {
			got[fmt.Sprintf("%d: %d>%d", rec[4][0], num(rec[7]), num(rec[11]))] = true
		})
		want := map[string]bool{"1: 0>2048": true, "58: 0>32768": true}
		if f.ReplyPackets > 0 {
			want["1: 0>0"], want["58: 0>33024"] = true, true
		}
		if !maps.Equal(got, want) {
			t.Errorf("%+v: the ports are %v, and must be %v", f, got, want)
		}
	}
}

// TestTheTimeInACapture: a packet has the time when it comes, also a late one, and no late one waits long.
func TestTheTimeInACapture(t *testing.T) {
	var file bytes.Buffer
	c, err := NewCapture(&file, netip.MustParseAddr("192.0.2.250"))
	if err != nil {
		t.Fatal(err)
	}
	r := &Run{Scenario: load(t, "case-late")}
	delayed := 0
	r.OnPacket = func(p Packet) error {
		at := int64(be.Uint32(p.Data[4:]))
		if p.Router.format == 9 {
			at = int64(be.Uint32(p.Data[8:]))
		}
		delayed += b2i(p.Seconds > at)
		if p.Seconds-at > 60 {
			t.Errorf("a packet of %s comes %d s late", p.Router.Name, p.Seconds-at)
		}
		return c.Write(p)
	}
	played(t, r)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	last := uint32(0)
	for b := file.Bytes()[24:]; len(b) > 0; b = b[16+binary.LittleEndian.Uint32(b[8:]):] {
		at := binary.LittleEndian.Uint32(b)
		if at < last {
			t.Fatalf("the file goes back by %d s", last-at)
		}
		last = at
	}
	if delayed == 0 {
		t.Error("no packet has a delay")
	}
}
