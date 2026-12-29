package exporter

import (
	"encoding/binary"
	"log/slog"
	"math"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/enrich"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// lined gives interface 2 the role firewall: the line of S01 to the Internet. Interface 3 is a second LAN, and the Internet is 203.0.113.0/24.
type lined struct{ enricher }

func (l lined) Enrich(r *model.Record, f *model.Flow) {
	if l.enricher.Enrich(r, f); r.InIf == 2 {
		f.InRole = model.RoleFirewall
	} else if r.InIf == 3 {
		f.InRole = model.RoleHosts
	}
	if r.Src.As16()[12] == 203 {
		f.SrcFacts = model.Facts{Site: model.SiteOutside, Scope: model.ScopeInternet}
	}
}

// answers are records of what the Internet sends.
func answers(f *wire.Flow) { f.Src, f.Dst = f.Dst, f.Src }

const lan, line, room = r01 * 10, r01*10 + 1, r01*10 + 2 // the interfaces of r01: 1, 2 and 3

// lanRig is S01 with a router whose line is measured where the traffic leaves. Its third interface is a second LAN.
func lanRig(t *testing.T, measured string) *rig {
	r := newRig(t)
	r.group.Enricher = lined{}
	r.measured(2, measured)
	return r
}

func (r *rig) measured(version uint32, how string) {
	r.group.Settle() // what came before goes by the settings of then
	s := network()
	s.Version = version
	for i := range s.Interfaces {
		switch x := &s.Interfaces[i]; x.ID {
		case line:
			x.Name, x.Role, x.Measured = "Te0/0/1", model.RoleFirewall, how
		case room:
			x.Name, x.Role = "Te0/0/3", model.RoleHosts
		case lan:
			x.Name = "Te0/0/0"
		}
	}
	r.group.Use(s)
}

func left(out uint32) func(*wire.Flow) {
	return func(f *wire.Flow) { f.Direction, f.Out = 1, out }
}

// state is what was said last of r01.
func (r *rig) state() (last model.RouterState) {
	for _, h := range r.sink.Health() {
		for _, s := range h.States {
			if s.Router == r01 {
				last = s
			}
		}
	}
	return last
}

// The router measures both ends of its LANs, one end, or the line too. What the settings ask for decides about the coverage, and the page of
// the router names each monitor that is missing or too many.
func TestARouterThatMeasuresOnItsLANs(t *testing.T) {
	const tooMany, missing = "Te0/0/1: what arrives there is measured where it leaves, and the router also reports it as it arrives", "Te0/0/0: the router reports what arrives there, and nothing that leaves by it"
	const room3 = "Te0/0/3: the router reports what arrives there, and nothing that leaves by it"
	for _, x := range []struct {
		name                 string
		measured             string
		lanIn, lanOut, input bool // the monitors of the LAN for both directions, and that of the line for what arrives
		roomIn               bool // the second LAN sends too, and has no monitor for what leaves
		share                float32
		says                 []string
		too, mute            []uint32
	}{
		{"both directions on the LAN", "leaving", true, true, false, false, 1, nil, nil, nil},
		{"the settings do not say so", "", true, true, false, false, 0, nil, nil, nil},
		{"no monitor for what leaves on any LAN", "leaving", true, false, false, false, 0, []string{missing}, nil, []uint32{lan}},
		{"none on one LAN of two", "leaving", true, true, false, true, 1, []string{room3}, nil, []uint32{room}},
		{"one on the line too", "leaving", true, true, true, false, 1, []string{tooMany}, []uint32{line}, nil},
		{"arriving traffic everywhere, and the settings are wrong", "leaving", true, false, true, false, 0, []string{tooMany, missing}, []uint32{line}, []uint32{lan}},
		{"arriving traffic everywhere", "", true, false, true, false, 1, nil, nil, nil},
		{"arriving traffic everywhere, and what leaves too", "", true, true, true, false, 1, nil, nil, nil},
	} {
		r := lanRig(t, x.measured)
		for m := range 14 {
			r.at(float64(m*60 + 10))
			body := [][]byte{template}
			if x.lanIn {
				body = append(body, wire.Set(256, r.flows(5, s01, 1)))
			}
			if x.lanOut {
				body = append(body, wire.Set(256, r.flows(5, dc1, 2, left(1))), wire.Set(256, r.flows(2, dc1, 0, left(1))))
			}
			if x.roomIn {
				body = append(body, wire.Set(256, r.flows(5, s01, 3)))
			}
			if x.input {
				body = append(body, wire.Set(256, r.flows(5, dc1, 2)))
			}
			r.v9(r01, body...)
		}
		r.at(14*60 + 2.5)
		for _, m := range []int64{3, 13} {
			if c, _ := r.share(s01, model.Out, m); c.Share != x.share || r.row(r01, m).Unmetered != (x.share == 0) {
				t.Errorf("%s: the share of minute %d is %v, want %v: %+v", x.name, m, c.Share, x.share, r.row(r01, m))
			}
		}
		said := r.details(r01)
		for i := range max(len(said), len(x.says)) {
			if len(said) != len(x.says) || !strings.Contains(said[i], x.says[i]) {
				t.Errorf("%s: the page of the router says %q, want %q", x.name, said, x.says)
				break
			}
		}
		if s := r.state(); !slices.Equal(s.ArrivesToo, x.too) || !slices.Equal(s.NotLeaving, x.mute) || s.Egress != x.lanOut {
			t.Errorf("%s: %+v", x.name, s)
		}
		if got := slices.Contains(r.events(r01), model.EventEgress); got != (x.lanOut && x.measured == "") {
			t.Errorf("%s: the event about leaving traffic: %t", x.name, got)
		}
	}
}

// What a record of leaving traffic lacks takes something away where such records count, and only there.
func TestWhatARecordOfLeavingTrafficLacks(t *testing.T) {
	nothing := func(*wire.Flow) {}
	from := func(in uint32) func(*wire.Flow) { return func(f *wire.Flow) { f.In = in } }
	short := layout(wire.Field{ID: 1, Length: 4})
	for _, x := range []struct {
		name     string
		measured string
		list     []wire.Field
		change   func(*wire.Flow)
		share    float64
		words    string
	}{
		{"all is there", "leaving", layout(), nothing, 1, ""},
		{"a short counter that ran over", "leaving", short, func(f *wire.Flow) { f.Bytes, f.Packets = 3_205_032_704, 5_000_000 }, 0.5, "4 bytes"},
		{"the same, and it counts nowhere", "", short, func(f *wire.Flow) { f.Bytes, f.Packets = 3_205_032_704, 5_000_000 }, 1, ""},
		{"the same, from one LAN to the other", "leaving", short, func(f *wire.Flow) { f.In, f.Bytes, f.Packets = 1, 3_205_032_704, 5_000_000 }, 1, ""},
		{"no packets", "leaving", layout(wire.Field{ID: 2}), nothing, 0.5, "how many packets"},
		{"the input interface is not there", "leaving", layout(wire.Field{ID: 10}), nothing, 0.5, "match interface input"},
		{"the same, and it is multicast", "leaving", layout(wire.Field{ID: 10}), func(f *wire.Flow) { f.Dst = netip.MustParseAddr("239.1.1.1") }, 1, ""},
		{"the same, and it comes from the data center", "leaving", layout(wire.Field{ID: 10}), func(f *wire.Flow) { f.Src = netip.MustParseAddr("198.18.201.1") }, 1, ""},
		{"the same, and it counts nowhere", "", layout(wire.Field{ID: 10}), nothing, 1, ""},
		{"the input interface is 0", "leaving", layout(), from(0), 0.5, "match interface input"},
		{"the same, and it counts nowhere", "", layout(), from(0), 1, ""},
		{"no destination", "leaving", layout(wire.Field{ID: 12}), nothing, 0.5, "both full addresses"},
		{"the same, and it counts nowhere", "", layout(wire.Field{ID: 12}), nothing, 1, ""},
	} {
		r := lanRig(t, x.measured)
		for m := range 4 { // less than the 10 minutes after which the line is not metered
			r.at(float64(60*m + 20))
			var body []byte
			for i := range uint64(12) {
				f := wire.Flow{Src: netip.MustParseAddr("203.0.113.1"), Dst: netip.MustParseAddr("198.18.101.1"), In: 2, Bytes: 1000, Packets: 2}
				x.change(&f)
				src, dst := f.Src.As4(), f.Dst.As4()
				v := r.usual().with(values{8: uint64(binary.BigEndian.Uint32(src[:])), 12: uint64(binary.BigEndian.Uint32(dst[:])), 7: 1000 + i, 61: 1, 10: uint64(f.In), 14: 1, 1: f.Bytes, 2: f.Packets})
				body = v.record(body, x.list)
			}
			r.v9(r01, template, wire.Set(0, wire.Template(257, x.list...)), wire.Set(256, r.flows(12, s01, 1)), wire.Set(257, body))
		}
		r.at(4*60 + 2.5)
		r.lacks(x.name, x.words, 1, x.share)
	}
}

// A person says while flod runs that the line is measured where its traffic leaves, and later takes that back.
func TestTheMeasuringChangesWhileFlodRuns(t *testing.T) {
	r := lanRig(t, "")
	for m := range 60 {
		switch m {
		case 20:
			r.measured(3, "leaving")
		case 40:
			r.measured(4, "")
		}
		r.at(float64(m*60 + 10))
		r.v9(r01, template, wire.Set(256, r.flows(5, s01, 1)), wire.Set(256, r.flows(5, dc1, 2, left(1))))
		if m == 30 {
			_ = r.group.Close() // and it starts again in between
			r.open()
			r.group.Enricher = lined{}
			r.measured(3, "leaving")
		}
	}
	r.at(60*60 + 2.5)
	for m, want := range map[int64]float32{10: 0, 18: 0, 21: 1, 30: 1, 39: 1, 41: 0, 58: 0} {
		if c, _ := r.share(s01, model.Out, m); c.Share != want {
			t.Errorf("minute %d: the share is %v, want %v", m, c.Share, want)
		}
	}
}

// An answer of the Internet that does not say where it came in is missing, each one of them. The rest of what leaves without an input interface
// counts nowhere, however much it is: what came out of the tunnel, what the router itself sends, and multicast.
func TestLeavingTrafficWithoutAnInputInterface(t *testing.T) {
	hello := func(f *wire.Flow) { f.Dst = netip.MustParseAddr("224.0.0.2") }
	for _, x := range []struct {
		name  string
		sent  func(*rig) [][]byte // beside 50 records of the LAN and 30 of the line
		share float64
		words string
	}{
		{"nothing", func(*rig) [][]byte { return nil }, 1, ""},
		{"3 answers", func(r *rig) [][]byte { return [][]byte{r.flows(3, s01, 0, left(1), answers)} }, 80.0 / 83, "match interface input"},
		{"20 of the tunnel", func(r *rig) [][]byte { return [][]byte{r.flows(20, dc1, 0, left(1))} }, 1, ""},
		{"60 of the tunnel", func(r *rig) [][]byte { return [][]byte{r.flows(60, dc1, 0, left(1))} }, 1, ""},
		{"40 hellos of the router", func(r *rig) [][]byte { return [][]byte{r.flows(40, dc1, 0, left(1), hello)} }, 1, ""},
		{"multicast of the Internet", func(r *rig) [][]byte { return [][]byte{r.flows(40, s01, 0, left(1), answers, hello)} }, 1, ""},
		{"60 of the tunnel and 8 answers", func(r *rig) [][]byte {
			return [][]byte{r.flows(60, dc1, 0, left(1)), r.flows(8, s01, 0, left(1), answers)}
		}, 140.0 / 148, "match interface input"},
	} {
		r := lanRig(t, "leaving")
		for m := range 14 {
			r.at(float64(m*60 + 10))
			body := [][]byte{template, wire.Set(256, r.flows(50, s01, 1)), wire.Set(256, r.flows(30, s01, 2, left(1), answers))}
			for _, b := range x.sent(r) {
				body = append(body, wire.Set(256, b))
			}
			r.v9(r01, body...)
		}
		r.at(14*60 + 2.5)
		r.lacks(x.name, x.words, 3, x.share)
		r.lacks(x.name, x.words, 13, x.share)
	}
}

// halfHours are ways in which a router sends for 30 minutes.
var halfHours = []struct {
	name string
	sent func(r *rig, m int) []byte // in a minute, of 30
	want string                     // of each minute: the coverage of what S01 sends and gets
}{
	{"2 a minute", func(r *rig, _ int) []byte { return r.flows(2, s01, 1) }, "000000000000000000000000000000"},
	{"1 a minute", func(r *rig, _ int) []byte { return r.flows(1, s01, 1) }, "111111111111111111111111111111"},
	{"an answer now and then", func(r *rig, m int) []byte {
		if m%9 == 4 {
			return append(r.flows(5, s01, 1), r.flows(1, s01, 2, left(1), answers)...)
		}
		return r.flows(5, s01, 1)
	}, "111111111111111111111111111111"},
	{"the monitor goes at minute 8, and comes back at 22", func(r *rig, m int) []byte {
		if m < 8 || m >= 22 {
			return append(r.flows(5, s01, 1), r.flows(1, dc1, 2, left(1))...)
		}
		return r.flows(5, s01, 1)
	}, "111111110000000000000011111111"},
	{"the first answer comes a minute after the first packet", func(r *rig, m int) []byte {
		if m == 0 {
			return r.flows(30, s01, 1)
		}
		return append(r.flows(5, s01, 1), r.flows(1, s01, 2, left(1), answers)...)
	}, "111111111111111111111111111111"},
	{"to the data center only", func(r *rig, _ int) []byte { return r.flows(5, s01, 1, func(f *wire.Flow) { f.Out = 9 }) }, "111111111111111111111111111111"},
	{"dropped, or for the router itself", func(r *rig, _ int) []byte { return r.flows(5, s01, 1, func(f *wire.Flow) { f.Out = 0 }) }, "111111111111111111111111111111"},
	{"multicast", func(r *rig, _ int) []byte {
		return r.flows(5, s01, 1, func(f *wire.Flow) { f.Dst = netip.MustParseAddr("239.1.1.1") })
	}, "111111111111111111111111111111"},
	{"input on the line, and only the packets of the tunnel come, for the router itself", func(r *rig, m int) []byte {
		b := r.flows(5, s01, 2, answers, func(f *wire.Flow) { f.Out = 0 })
		if m < 1 {
			b = append(append(b, r.flows(5, s01, 1)...), r.flows(5, s01, 2, left(1), answers)...)
		}
		return b
	}, "111111111111111111111111111111"},
}

// Ten minutes in which 20 records went out by the line, and not one of leaving traffic came, are ten minutes without the answers of the Internet.
// Less than that says nothing, and neither do records that can have no answer.
func TestTenMinutesWithoutAnAnswer(t *testing.T) {
	for _, x := range halfHours {
		for _, again := range []int{-1, 14, 24} { // flod starts again in between, or not
			r := lanRig(t, "leaving")
			for m := range 30 {
				r.at(float64(m*60 + 10))
				if r.v9(r01, template, wire.Set(256, x.sent(r, m))); m == again {
					r.restart()
					r.group.Enricher = lined{}
					r.measured(2, "leaving")
				}
			}
			r.at(30*60 + 2.5)
			for _, d := range []model.Direction{model.Out, model.In} {
				got := ""
				for m := range int64(30) {
					c, _ := r.share(s01, d, m)
					if d == model.In { // DC1 has a part of it, and is silent here
						c.Share = map[bool]float32{true: 1}[!r.row(r01, m).Unmetered]
					}
					got += map[bool]string{true: "1", false: "0"}[c.Share == 1]
				}
				if got != x.want {
					t.Errorf("%s, a start at %d, %s:\n%s, want\n%s", x.name, again, d, got, x.want)
				}
			}
		}
	}
}

// Records that do not say which direction they are of look like arriving traffic. Then the page of the router says that, and no word about monitors.
func TestBothDirectionsWithoutTheDirection(t *testing.T) {
	bare := layout(wire.Field{ID: 61})
	r := lanRig(t, "leaving")
	for m := range 14 {
		r.at(float64(m*60 + 10))
		var b []byte
		for i := range uint64(12) {
			b = r.usual().with(values{7: 1000 + i, 10: 1, 14: 2}).record(b, bare)
			b = r.usual().with(values{7: 2000 + i, 10: 2, 14: 1, 8: 0xcb007101, 12: 0x0a006501}).record(b, bare) // it left by the LAN
		}
		r.v9(r01, template, wire.Set(0, wire.Template(258, bare...)), wire.Set(258, b))
	}
	r.at(14*60 + 2.5)
	r.lacks("no direction", "match flow direction", 12, 0)
	if s := r.state(); !s.Undirected || len(s.ArrivesToo)+len(s.NotLeaving) != 0 || s.NotLeavingSince != 0 {
		t.Errorf("%+v", s)
	}
}

// Nobody has given the line a role. What came in there counts nowhere, and the router shows it only as it leaves: so the total is not complete.
func TestALineWithoutARoleOnTheLANs(t *testing.T) {
	for _, measured := range []string{"leaving", ""} { // of the line. The tunnel, interface 3, says so
		s := network()
		s.Version = 2
		for i := range s.Interfaces {
			switch x := &s.Interfaces[i]; x.ID {
			case line:
				x.Role, x.Measured = model.RoleNotSet, measured
			case room:
				x.Role, x.Measured = model.RoleTunnel, model.MeasuredLeaving
			}
			s.Interfaces[i].Indexes[0].From = time.UnixMilli(0)
		}
		r := newRig(t)
		e, err := enrich.New(s, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		r.group.Enricher = e
		r.group.Use(s)
		for m := range 4 {
			r.at(float64(m*60 + 10))
			r.v9(r01, template, wire.Set(256, r.flows(30, s01, 1)), wire.Set(256, r.flows(10, s01, 2, left(1), answers)), wire.Set(256, r.flows(20, dc1, 3, left(1))))
		}
		r.at(4*60 + 2.5)
		if c, _ := r.share(s01, model.Out, 2); math.Abs(float64(c.Share)-50.0/60) > 0.001 || r.row(r01, 2).NotSet != 10 {
			t.Errorf("measured %q: %+v, %+v", measured, c, r.row(r01, 2))
		}
	}
}
