package exporter

import (
	"encoding/binary"
	"math"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/capture"
	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// values are what one record has in each field of its template.
type values map[uint16]uint64

// with gives a copy with other values.
func (v values) with(more values) values {
	out := values{}
	for _, m := range []values{v, more} {
		for k, x := range m {
			out[k] = x
		}
	}
	return out
}

func (v values) record(b []byte, list []wire.Field) []byte {
	for _, f := range list {
		x := binary.BigEndian.AppendUint64(nil, v[f.ID])
		b = append(b, make([]byte, max(0, int(f.Length)-8))...)
		b = append(b, x[8-min(8, f.Length):]...)
	}
	return b
}

// usual is a record of the last 10 seconds, from a host behind interface 1.
func (r *rig) usual() values {
	now := uint64(r.clock.Now().UnixMilli()/1000*1000 - (start - 100_000))
	return values{8: 0x0a006501, 12: 0xcb007101, 7: 5000, 11: 443, 4: 17, 10: 1, 14: 2, 15: 0xc0000263, 1: 1000, 2: 2, 22: now - 10_000, 21: now - 1000}
}

// layout is the usual template with other fields: a length of 0 takes one out.
func layout(change ...wire.Field) []wire.Field {
	out := slices.Clone(wire.FlowV9)
	for _, c := range change {
		out = slices.DeleteFunc(out, func(f wire.Field) bool { return f.ID == c.ID })
		if c.Length > 0 {
			out = append(out, c)
		}
	}
	return out
}

// details gives what the events about a wrong setting say.
func (r *rig) details(router uint32) (out []string) {
	for _, h := range r.sink.Health() {
		for _, e := range h.Events {
			if e.Router == router && e.Kind == model.EventSetting {
				out = append(out, e.Detail)
			}
		}
	}
	return out
}

// lacks wants one event with these words, and no total that looks complete.
func (r *rig) lacks(name, words string, m int64, share float64) {
	r.Helper()
	got, _ := r.share(s01, model.Out, m)
	if math.Abs(float64(got.Share)-share) > 0.001 {
		r.Errorf("%s: the share of minute %d is %v, want %v: %+v", name, m, got.Share, share, r.row(r01, m))
	}
	said := r.details(r01)
	if (words == "") != (len(said) == 0) || words != "" && (len(said) != 1 || !strings.Contains(said[0], words)) {
		r.Errorf("%s: the page of the router says %q, want one with %q", name, said, words)
	}
}

// What a template or a record shows. Ten records arrive each minute, and one of them is of the case.
func TestWhatARecordLacks(t *testing.T) {
	for _, c := range []struct {
		name  string
		list  []wire.Field
		one   values // of one record in 10
		share float64
		words string
	}{
		{"all is there", layout(), nil, 1, ""},
		{"no destination", layout(wire.Field{ID: 12}), nil, 0, "both full addresses"},
		{"the source as a prefix", layout(wire.Field{ID: 8}, wire.Field{ID: 44, Length: 4}), nil, 0, "both full addresses"},
		{"a destination of 3 bytes", layout(wire.Field{ID: 12, Length: 3}), nil, 0, "both full addresses"},
		{"a table without bytes and addresses", layout(wire.Field{ID: 12}, wire.Field{ID: 1}), nil, 1, ""},
		{"no input interface", layout(wire.Field{ID: 10}), nil, 0, "no input interface"},
		{"a short counter that did not run over", layout(wire.Field{ID: 1, Length: 4}), values{1: 4_200_000_000, 2: 460_000}, 1, ""},
		{"a short counter that did", layout(wire.Field{ID: 1, Length: 4}), values{1: 3_205_032_704, 2: 5_000_000}, 0.9, "4 bytes"},
		{"a short counter that did, with large packets", layout(wire.Field{ID: 1, Length: 4}), values{1: 1_105_032_704, 2: 600_000}, 0.9, "4 bytes"},
		{"a short counter, and no packets", layout(wire.Field{ID: 1, Length: 4}, wire.Field{ID: 2}), values{1: 3_205_032_704}, 0, "how many packets"},
		{"no packets", layout(wire.Field{ID: 2}), nil, 0, "how many packets"},
		{"no start and no end", layout(wire.Field{ID: 21}, wire.Field{ID: 22}), nil, 0, "no start or no end"},
		{"no start", layout(wire.Field{ID: 22}), nil, 0, "no start or no end"},
		{"no end", layout(wire.Field{ID: 21}), nil, 0, "no start or no end"},
		{"an end, and how long it lasted", layout(wire.Field{ID: 22}, wire.Field{ID: 161, Length: 4}), values{161: 9000}, 1, ""},
		{"a long counter", layout(), values{1: 7_500_000_000, 2: 5_000_000}, 1, ""},
		{"more bytes behind the router, as in a tunnel", layout(wire.Field{ID: 23, Length: 8}), values{1: 1000, 2: 2, 23: 1100}, 1, ""},
		{"the way back in field 23", layout(wire.Field{ID: 23, Length: 8}), values{1: 1000, 2: 2, 23: 50_000}, 10.0 / 11, "both ways"},
		{"only the bytes behind the router", layout(wire.Field{ID: 1}, wire.Field{ID: 23, Length: 8}, wire.Field{ID: 61}), nil, 1, ""},
	} {
		r := newRig(t)
		for m := range 3 {
			r.at(float64(60*m + 20))
			var body []byte
			for i := range uint64(10) {
				v := r.usual().with(values{7: 1000 + i})
				if i == 3 {
					v = v.with(c.one)
				}
				body = v.record(body, c.list)
			}
			r.v9(r01, wire.Set(0, wire.Template(256, c.list...)), wire.Set(256, body))
		}
		r.at(3*60 + 2.5)
		if c.name == "only the bytes behind the router" { // a template that counts what leaves
			if got := r.row(r01, 1); got.Extra != 10 {
				t.Errorf("%s: %+v", c.name, got)
			}
			continue
		}
		r.lacks(c.name, c.words, 1, c.share)
	}
}

// A counter ran below zero. The record waits for its template, and stays impossible with it: the good ones of its set count, and this one
// goes into no sum.
func TestARecordThatStaysImpossible(t *testing.T) {
	r := newRig(t)
	for m := range 4 {
		r.at(float64(60*m + 5))
		r.v9(r01, template)
		r.at(float64(60*m + 20))
		body := r.flows(9, s01, 1)
		if m == 1 {
			body = r.usual().with(values{1: 1<<64 - 1500, 2: 3}).record(body, wire.FlowV9)
		}
		r.v9(r01, wire.Set(256, body))
	}
	r.at(5 * 60)
	r.lacks("a counter below zero", "no router can have seen", 1, 0.9)
	r.wantShare(s01, model.Out, 0, 1, 1, 1)
	_ = r.group.Close()
	if n := len(r.sink.Flows()); n != 37 {
		t.Errorf("%d of 37 flows are stored", n)
	}
}

// A sampler without a known rate: nobody knows what is missing. All the ways to say a rate.
func TestTheRateOfASampler(t *testing.T) {
	named := wire.Field{ID: 48, Length: 2}
	for _, c := range []struct {
		name  string
		rate  []wire.Field // of the option data. nil: none comes
		says  values
		from  int // the minute in which it comes
		share float64
		words string
	}{
		{"that of another sampler", []wire.Field{{ID: 50, Length: 4}}, values{50: 1, 48: 2}, 0, 0, "does not say how many"},
		{"that of all samplers", []wire.Field{{ID: 50, Length: 4}}, values{50: 100, 48: 0}, 0, 0.01, ""},
		{"no rate", nil, nil, 0, 0, "does not say how many"},
		{"one in 100, by packets", []wire.Field{{ID: 305, Length: 4}, {ID: 306, Length: 4}}, values{305: 1, 306: 99}, 0, 0.01, ""},
		{"size and population", []wire.Field{{ID: 309, Length: 4}, {ID: 310, Length: 4}}, values{309: 1, 310: 100}, 0, 0.01, ""},
		{"a chance", []wire.Field{{ID: 311, Length: 8}}, values{311: math.Float64bits(0.01)}, 0, 0.01, ""},
		{"a short chance", []wire.Field{{ID: 311, Length: 4}}, values{311: uint64(math.Float32bits(0.25))}, 0, 0.25, ""},
		{"a time", []wire.Field{{ID: 307, Length: 4}, {ID: 308, Length: 4}}, values{307: 10_000, 308: 990_000}, 0, 0.01, ""},
		{"every packet", []wire.Field{{ID: 50, Length: 4}}, values{50: 1}, 0, 1, ""},
		{"it comes 2 minutes late", []wire.Field{{ID: 50, Length: 4}}, values{50: 100}, 3, 0.01, ""},
		{"it comes after the minute is final", []wire.Field{{ID: 50, Length: 4}}, values{50: 100}, 18, 0, "does not say how many"},
	} {
		r := newRig(t)
		list, scope := layout(named), []wire.Field{{ID: 1, Length: 4}}
		for m := range 20 {
			r.at(float64(60*m + 20))
			sets := [][]byte{wire.Set(0, wire.Template(256, list...)), wire.Set(256, r.usual().with(values{48: 1}).record(nil, list))}
			if c.rate != nil && m >= c.from {
				sets = append(sets, wire.Set(1, wire.OptionsV9(300, scope, append([]wire.Field{named}, c.rate...))), wire.Set(300, values{48: 1}.with(c.says).record(values{}.record(nil, scope), append([]wire.Field{named}, c.rate...))))
			}
			r.v9(r01, sets...)
		}
		r.at(20*60 + 2.5)
		r.lacks(c.name, c.words, 1, c.share)
	}
}

// Nearly all records of a router say that no interface got the traffic. A few of them are normal: it is that of the router itself.
func TestTheInputInterface0(t *testing.T) {
	for _, c := range []struct {
		zero, good int
		share      float64
		words      string
	}{{10, 0, 0, "input interface 0"}, {9, 1, 0.1, "input interface 0"}, {3, 7, 1, ""}} {
		r := newRig(t)
		for m := range 6 {
			r.at(float64(60*m + 30))
			r.v9(r01, template, wire.Set(256, append(r.flows(c.zero, s01, 0), r.flows(c.good, s01, 1, func(f *wire.Flow) { f.DstPort = 99 })...)))
		}
		r.at(6*60 + 2.5)
		r.lacks(c.words, c.words, 1, c.share)
	}
}

// Two routers behind address translation have one address and one source ID. Their start times tell that they are two. A router that
// restarts has another start time too, and late packets from before.
func TestTwoRoutersWithOneAddress(t *testing.T) {
	send := func(r *rig, port uint16, sequence, boot uint32) {
		h := r.head(r01)
		h.Uptime, h.Sequence = h.Uptime+boot, sequence
		flows := r.flows(10, s01, 1, func(f *wire.Flow) { f.Start, f.End = f.Start+int64(boot), f.End+int64(boot); f.DstPort = port })
		r.group.Receive(capture.Datagram{At: r.clock.Now(), From: netip.AddrPortFrom(addresses[r01], port), Data: wire.V9(h, template, wire.Set(256, flows))})
	}
	for _, two := range []bool{true, false} {
		r := newRig(t)
		for m := range uint32(6) {
			for k := range uint32(4) {
				r.at(float64(60*m + 10 + 12*k))
				send(r, 5000, 4*m+k, 0)
				if two || m == 2 && k < 2 {
					send(r, 6000, 900+4*m+k, 500_000_000)
				}
			}
		}
		r.at(6*60 + 2.5)
		if two {
			r.lacks("two routers", "Two routers send from one address", 4, 0)
			continue
		}
		r.lacks("a few packets with another start time", "", 4, 1)
	}
}

// The header of a router says each time that it started a moment ago. That is one router.
func TestARouterWithoutAnUptime(t *testing.T) {
	r := newRig(t)
	for i := range 90 {
		r.at(float64(10*i) + 5)
		h := r.head(r01)
		h.Uptime = 0
		r.packet(r01, wire.V9(h, template, wire.Set(256, r.flows(10, s01, 1))))
		r.seq[r01]++
	}
	r.at(15*60 + 2.5)
	if said := r.details(r01); len(said) > 0 {
		t.Errorf("the page of the router says %q", said)
	}
}

// The active timeout shows by the longest records, up to an hour. One longer than 60 seconds is reported, and it is known until the next
// long record can come, also after a restart of flod.
func TestALongActiveTimeout(t *testing.T) {
	for _, c := range []struct {
		active, long int // seconds, and long records in each of them
		words        string
	}{{60, 10, ""}, {300, 10, "every 5 minutes"}, {1800, 10, "every 30 minutes"}, {1800, 1, "every 30 minutes"}, {3600, 1, "every 60 minutes"}} {
		r := newRig(t)
		last := func() (s model.RouterState) {
			for _, h := range r.sink.Health() {
				for _, x := range h.States {
					if x.Router == r01 {
						s = x
					}
				}
			}
			return s
		}
		send := func(from, to int) {
			for m := from; m < to; m++ {
				r.at(float64(60*m + 20))
				sets := [][]byte{template, wire.Set(256, r.flows(200, s01, 1))}
				if m*60%c.active == 0 {
					sets = append(sets, wire.Set(256, r.flows(c.long, s01, 1, func(f *wire.Flow) { f.Start = f.End - int64(c.active)*1000 + 30; f.DstPort = 7 })))
				}
				r.v9(r01, sets...)
			}
			r.at(float64(60*to) + 2.5)
		}
		from, long := 0, c.active/60
		for _, to := range []int{2*long + 6, 3*long + 5} { // just before the next long record
			send(from, to)
			from = to
			if got := last().ActiveMs; got != int64(c.active)*1000 {
				t.Errorf("a timeout of %d s with %d long transfers shows as %d ms before minute %d", c.active, c.long, got, to)
			}
			r.restart()
		}
		if said := r.details(r01); len(said) > 1 || (len(said) == 1) != (c.words != "") || c.words != "" && !strings.Contains(said[0], c.words) {
			t.Errorf("a timeout of %d s: the page of the router says %q, want %q", c.active, said, c.words)
		}
	}
}
