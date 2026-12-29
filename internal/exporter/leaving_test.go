package exporter

import (
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// lined gives interface 2 the role firewall: the line of S01 to the Internet.
type lined struct{ enricher }

func (l lined) Enrich(r *model.Record, f *model.Flow) {
	if l.enricher.Enrich(r, f); r.InIf == 2 {
		f.InRole = model.RoleFirewall
	}
}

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
	for _, x := range []struct {
		name                 string
		measured             string
		lanIn, lanOut, input bool // the monitors of the LAN for both directions, and that of the line for what arrives
		share                float32
		says                 []string
		too, mute            []uint32
	}{
		{"both directions on the LAN", "leaving", true, true, false, 1, nil, nil, nil},
		{"the settings do not say so", "", true, true, false, 0, nil, nil, nil},
		{"no monitor for what leaves", "leaving", true, false, false, 1, []string{missing}, nil, []uint32{lan}},
		{"one on the line too", "leaving", true, true, true, 1, []string{tooMany}, []uint32{line}, nil},
		{"arriving traffic everywhere, and the settings are wrong", "leaving", true, false, true, 0, []string{tooMany, missing}, []uint32{line}, []uint32{lan}},
		{"arriving traffic everywhere", "", true, false, true, 1, nil, nil, nil},
		{"arriving traffic everywhere, and what leaves too", "", true, true, true, 1, nil, nil, nil},
	} {
		r := lanRig(t, x.measured)
		for m := range 14 {
			r.at(float64(m*60 + 10))
			body := [][]byte{template}
			if x.lanIn {
				body = append(body, wire.Set(256, r.flows(5, s01, 1)))
			}
			if x.lanOut {
				body = append(body, wire.Set(256, r.flows(5, dc1, 2, left(1))), wire.Set(256, r.flows(2, s01, 1, left(3))))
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
				f := wire.Flow{In: 2, Bytes: 1000, Packets: 2}
				x.change(&f)
				v := r.usual().with(values{7: 1000 + i, 61: 1, 10: uint64(f.In), 14: 1, 1: f.Bytes, 2: f.Packets})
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
