package exporter

import (
	"slices"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// sharesOf wants a share for the minutes from one to before another, and 1 for all others of the first so many.
func (r *rig) sharesOf(name string, minutes, from, to int64, share float32) {
	r.Helper()
	r.at(float64(minutes*60) + 2.5)
	for m := range minutes {
		want := float32(1)
		if m >= from && m < to {
			want = share
		}
		if got, _ := r.share(s01, model.Out, m); got.Share != want {
			r.Errorf("%s: the share of minute %d is %v, want %v", name, m, got.Share, want)
		}
	}
}

// The records of some minutes have the input interface 0. Nothing of these counts, and each of them says so. The minutes before and after are
// good, and stay so. With few records in a minute, those around it tell.
func TestTheInputInterface0ForSomeMinutes(t *testing.T) {
	for _, c := range []struct{ from, to, records int }{{5, 10, 40}, {0, 7, 40}, {20, 27, 40}, {10, 25, 40}, {5, 6, 40}, {10, 25, 3}} {
		r := newRig(t)
		for m := range 40 {
			r.at(float64(60*m + 30))
			in := uint32(1)
			if m >= c.from && m < c.to {
				in = 0
			}
			r.v9(r01, template, wire.Set(256, r.flows(c.records, s01, in)))
		}
		r.sharesOf("input 0", 40, int64(c.from), int64(c.to), 0)
		if said := r.details(r01); len(said) != 1 {
			t.Errorf("minutes %d to %d: the page of the router says %q", c.from, c.to, said)
		}
	}
}

// Somebody mends a setting, and a day and a half later it is wrong again: the page says so again. A break of some minutes is the same fault.
func TestAFaultThatComesBack(t *testing.T) {
	r := newRig(t)
	at := 0
	for _, part := range []struct {
		minutes int
		in      uint32
	}{{20, 0}, {20, 1}, {20, 0}, {36 * 60, 1}, {20, 0}} {
		for range part.minutes {
			r.at(float64(60*at + 30))
			r.v9(r01, template, wire.Set(256, r.flows(20, s01, part.in)))
			at++
		}
	}
	r.at(float64(60*at) + 2.5)
	if said := r.details(r01); len(said) != 2 {
		t.Errorf("the page of the router says %q", said)
	}
}

// An IPv6 template has no input interface, and the IPv4 one has. The good records count, and the page has one word about it.
func TestOneTemplateOfTwoLacksSomething(t *testing.T) {
	r := newRig(t)
	list := layout(wire.Field{ID: 10})
	for m := range 10 {
		r.at(float64(60*m + 20))
		var body []byte
		for i := range uint64(6) {
			body = r.usual().with(values{7: 1000 + i}).record(body, list)
		}
		r.v9(r01, template, wire.Set(256, r.flows(10, s01, 1)), wire.Set(0, wire.Template(257, list...)), wire.Set(257, body))
	}
	r.at(10*60 + 2.5)
	r.lacks("6 of 16 records without an input interface", "no input interface", 4, 0.625)
}

// A router also sends its NAT events, which have both addresses, and are no flows.
func TestNATEventsBesideFlows(t *testing.T) {
	r := newRig(t)
	events := []wire.Field{{ID: 8, Length: 4}, {ID: 225, Length: 4}, {ID: 12, Length: 4}, {ID: 226, Length: 4}, {ID: 7, Length: 2}, {ID: 227, Length: 2}, {ID: 11, Length: 2}, {ID: 228, Length: 2}, {ID: 234, Length: 4}, {ID: 4, Length: 1}, {ID: 230, Length: 1}, {ID: 323, Length: 8}}
	for m := range 5 {
		r.at(float64(60*m + 20))
		var body []byte
		for i := range uint64(10) {
			body = r.usual().with(values{7: 1000 + i, 230: 1, 323: uint64(r.clock.Now().UnixMilli())}).record(body, events)
		}
		r.v9(r01, template, wire.Set(256, r.flows(10, s01, 1)), wire.Set(0, wire.Template(259, events...)), wire.Set(259, body))
	}
	r.at(5*60 + 2.5)
	r.lacks("NAT events", "", 2, 1)
	if got := r.row(r01, 2); got.Records != 10 {
		t.Errorf("%+v", got)
	}
}

// A second router comes behind the address for some minutes. These do not count, and those before and after do.
func TestASecondRouterForSomeMinutes(t *testing.T) {
	for _, c := range []struct{ from, to, packets int }{{20, 40, 4}, {20, 40, 1}, {20, 25, 1}, {10, 12, 4}} {
		r := newRig(t)
		one, two := &sender{0, 100, 5000}, &sender{0, 90_000, 6000}
		for m := range 45 {
			for k := range c.packets {
				at := float64(60*m) + 3 + float64(60/c.packets*k)
				r.at(at)
				r.send(one, template, wire.Set(256, r.flows(10, s01, 1)))
				if m < c.from || m >= c.to {
					continue
				}
				r.at(at + 5)
				r.up += 500_000_000
				r.send(two, template, wire.Set(256, r.flows(10, s01, 1)))
				r.up -= 500_000_000
			}
		}
		r.sharesOf("two routers", 45, int64(c.from), int64(c.to), 0)
		if said := r.details(r01); len(said) != 1 {
			t.Errorf("minutes %d to %d: the page of the router says %q", c.from, c.to, said)
		}
	}
}

// Two line cards, or two monitors of which the second has a part of the traffic. The one that dies is missing when it had something of its
// own. It is not when all that it sent came from the other one too.
func TestASilentPartThatAnotherOneHasToo(t *testing.T) {
	for _, c := range []struct {
		name             string
		own1, own2, both int // records of each one alone in a minute, and of both
		dies             int
		share            float32
		silent           bool
	}{
		{"the first one, and the second has a tenth", 18, 0, 2, 1, 0.5, true},
		{"the second one, with nothing of its own", 18, 0, 2, 2, 1, false},
		{"one of two that send the same", 0, 0, 20, 1, 1, false},
		{"a line card, and nothing comes twice", 10, 10, 0, 2, 0.5, true},
		{"a line card, and one record of ten comes twice", 10, 9, 1, 2, 0.5, true},
	} {
		r := newRig(t)
		one, two := &sender{1, 100, 5000}, &sender{2, 100, 5000}
		for m := range 40 {
			r.at(float64(60*m + 20))
			both := r.flows(c.both, s01, 1)
			if m < 15 || c.dies != 1 {
				r.send(one, template, wire.Set(256, append(r.flows(c.own1, s01, 1), both...)))
			}
			if m < 15 || c.dies != 2 {
				r.send(two, template, wire.Set(256, append(r.flows(c.own2, s01, 1), both...)))
			}
		}
		r.sharesOf(c.name, 40, 15, 40, c.share)
		if got := slices.Contains(r.events(r01), model.EventSilent); got != c.silent {
			t.Errorf("%s: the event of a silence is there: %v", c.name, got)
		}
	}
}
