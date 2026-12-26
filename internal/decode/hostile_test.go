package decode

import (
	"runtime"
	"slices"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/decode/wire"
)

func TestTemplatesThatFloRefuses(t *testing.T) {
	many := make([]wire.Field, MaxFields+1)
	for i := range many {
		many[i] = wire.Field{ID: 1, Length: 1}
	}
	for name, body := range map[string][]byte{
		"a field of no length": wire.Template(256, append([]wire.Field{{ID: 1, Length: 0}}, wire.FlowV9...)...),
		"too many fields":      wire.Template(256, many...),
		"a record too short":   wire.Template(256, wire.Field{ID: 1, Length: 4}),
	} {
		d := new(Decoder)
		p := decodeAll(t, d, v9Flows(wire.Set(0, wire.Template(256, wire.FlowV9...))), v9Flows(wire.Set(0, body), wire.Set(256, make([]byte, 40)), wire.Set(0, wire.Template(257, wire.FlowV9...))))
		if d.Templates.Refused != 1 || len(p.Missing) != 1 || len(d.Templates.List()) != 1 || d.Templates.List()[0].ID != 257 {
			t.Errorf("%s: refused %d, missing %d, templates %d. The old one must go, and the rest of the packet must be read", name, d.Templates.Refused, len(p.Missing), len(d.Templates.List()))
		}
	}
	d := &Decoder{Templates: Store{Limit: 3}}
	for id := range uint16(5) {
		decodeAll(t, d, v9Flows(wire.Set(0, wire.Template(256+id, wire.FlowV9...))))
	}
	if len(d.Templates.List()) != 3 || d.Templates.Refused != 2 {
		t.Errorf("%d templates, refused %d", len(d.Templates.List()), d.Templates.Refused)
	}
}

func TestAPacketThatIsCut(t *testing.T) {
	template := wire.Set(0, wire.Template(256, wire.FlowV9...))
	rec := flow.Record(nil, boot)
	two := wire.Raw(256, slices.Concat(rec, rec))
	whole := v9Flows(template, two)
	for _, c := range []struct {
		name          string
		packet        []byte
		flows, broken int
	}{
		{"whole", whole, 2, 0},
		{"cut in the second record", whole[:len(whole)-20], 1, 20 + len(rec) - 20},
		{"a set with half a record at its end", v9Flows(template, wire.Raw(256, slices.Concat(rec, rec[:20]))), 1, 20},
		{"padding of 3 bytes", v9Flows(template, wire.Raw(256, slices.Concat(rec, []byte{0, 0, 0}))), 1, 0},
		{"zeros after the last set", append(v9Flows(template, wire.Raw(256, rec)), 0, 0, 0, 0, 0, 0, 0, 0), 1, 0},
		{"a set with a length of 2", append(v9Flows(template, wire.Raw(256, rec)), 1, 0, 0, 2), 1, 4},
		{"a set with a number for later", v9Flows(wire.Raw(77, make([]byte, 12)), template, wire.Raw(256, rec)), 1, 12},
	} {
		if p := decodeAll(t, new(Decoder), c.packet); len(p.Flows) != c.flows || p.Broken != c.broken || (len(p.Flows) > 0 && p.Flows[0] != want) {
			t.Errorf("%s: %d flows and %d broken bytes, want %d and %d", c.name, len(p.Flows), p.Broken, c.flows, c.broken)
		}
	}
	for _, b := range [][]byte{nil, whole[:19], {0, 5, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, {0, 10, 0, 3, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}} {
		if new(Decoder).Decode(b, 0, new(Packet)) == nil {
			t.Errorf("% x is no packet", b)
		}
	}
}

// A withdrawn template goes, and the sets after it are read. The trial showed that GoFlow2 stops there for option data.
func TestWithdrawnTemplates(t *testing.T) {
	fill := wire.IPFIX(head, wire.Set(2, slices.Concat(wire.Template(256, wire.FlowIPFIX...), wire.Template(257, wire.FlowIPFIX...))),
		wire.Set(3, wire.OptionsIPFIX(260, []wire.Field{{ID: 10, Length: 4}}, []wire.Field{{ID: 82, Length: 8}})))
	data := wire.Set(257, flow.Record(nil, 0))
	for _, c := range []struct {
		name  string
		set   []byte
		left  int
		flows int
	}{
		{"one", wire.Set(2, wire.U16(nil, 256, 0)), 2, 1},
		{"all of flows", wire.Set(2, wire.U16(nil, 2, 0)), 1, 0},
		{"option data", wire.Set(3, wire.U16(nil, 260, 0)), 2, 1},
		{"all option data", wire.Set(3, wire.U16(nil, 3, 0)), 2, 1},
	} {
		d := new(Decoder)
		p := decodeAll(t, d, fill, wire.IPFIX(head, c.set, data))
		if len(d.Templates.List()) != c.left || len(p.Flows) != c.flows || p.Broken != 0 {
			t.Errorf("%s: %d templates left and %d flows, want %d and %d", c.name, len(d.Templates.List()), len(p.Flows), c.left, c.flows)
		}
	}
}

func TestAChangedTemplateIsNoted(t *testing.T) {
	d := new(Decoder)
	first := v9Flows(wire.Set(0, wire.Template(256, wire.FlowV9...)))
	if p := decodeAll(t, d, first); !p.News || len(p.Changes) != 0 {
		t.Errorf("a new template: %+v", p.Changes)
	}
	if p := decodeAll(t, d, first); p.News || len(p.Changes) != 0 {
		t.Errorf("the same again: %+v", p.Changes)
	}
	if p := decodeAll(t, d, v9Flows(wire.Set(0, wire.Template(256, wire.FlowV9[1:]...)))); !p.News || len(p.Changes) != 1 || len(p.Changes[0].Old.Fields) != len(p.Changes[0].New.Fields)+1 {
		t.Errorf("one field less: %+v", p.Changes)
	}
}

// A packet of 28 bytes can claim 65,535 fields. Each of these must stay cheap.
func TestAHostilePacketTakesLittleMemory(t *testing.T) {
	zeros := make([]wire.Field, 2000)
	for i := range zeros {
		zeros[i].ID = 1
	}
	for name, packet := range map[string][]byte{
		"claims of many fields":   v9Flows(wire.Raw(0, wire.U16(nil, 256, 65535))),
		"claims in IPFIX options": wire.IPFIX(head, wire.Raw(3, wire.U16(nil, 256, 65535, 65535))),
		"claims in v9 options":    v9Flows(wire.Raw(1, wire.U16(nil, 256, 65532, 65532))),
		"fields of no length":     v9Flows(wire.Set(0, wire.Template(256, zeros...)), wire.Set(256, make([]byte, 900))),
	} {
		d, p := new(Decoder), new(Packet)
		if n := allocated(func() { _ = d.Decode(packet, 1, p) }); n > 256<<10 {
			t.Errorf("%s: %d bytes of memory for a packet of %d", name, n, len(packet))
		}
	}
}

func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// FuzzPacket sends two packets to one router: nothing may panic, and the memory has a limit. PT-09.
func FuzzPacket(f *testing.F) {
	for _, set := range [][2][]byte{
		{wire.V9(head, wire.Set(0, wire.Template(256, wire.FlowV9...))), wire.V9(head, wire.Set(256, flow.Record(nil, boot)))},
		{wire.IPFIX(head, wire.Set(2, wire.Template(256, wire.FlowIPFIX...))), wire.IPFIX(head, wire.Set(256, flow.Record(nil, 0)))},
		{wire.V9(head, wire.Set(1, wire.OptionsV9(260, []wire.Field{{ID: 2, Length: 4}}, []wire.Field{{ID: 82, Length: 16}, {ID: 50, Length: 4}}))), wire.V9(head, wire.Set(260, make([]byte, 24)))},
		{wire.IPFIX(head, wire.Set(3, wire.OptionsIPFIX(260, []wire.Field{{ID: 10, Length: 4}}, []wire.Field{{ID: 82, Length: variable}, {ID: 95, Length: variable, Vendor: 9}}))), wire.IPFIX(head, wire.Set(260, []byte{0, 0, 0, 5, 2, 'a', 'b', 1, 'c'}))},
		{wire.IPFIX(head, wire.Set(2, wire.Template(256, wire.Field{ID: 82, Length: variable}, wire.Field{ID: 8, Length: 4}, wire.Field{ID: 12, Length: 4}))), wire.IPFIX(head, wire.Set(256, append([]byte{255, 0, 2, 'a', 'b'}, make([]byte, 12)...)))},
	} {
		f.Add(set[0], set[1])
	}
	f.Fuzz(func(t *testing.T, a, b []byte) {
		if len(a) > 9000 || len(b) > 9000 {
			return
		}
		d, p := new(Decoder), new(Packet)
		if n := allocated(func() { _, _ = d.Decode(a, 1, p), d.Decode(b, 2, p) }); n > 16<<20 {
			t.Fatalf("%d MB for %d and %d bytes", n>>20, len(a), len(b))
		}
		for _, r := range p.Flows {
			if r.Src.Is4In6() || r.Dst.Is4In6() {
				t.Fatal("an IPv4 address stands in IPv6 form")
			}
		}
		after := new(Decoder)
		after.Templates.Load(d.Templates.List())
		if len(after.Templates.List()) != len(d.Templates.List()) {
			t.Fatal("a template that was accepted is refused after a restart")
		}
	})
}

func BenchmarkDecode(b *testing.B) {
	for name, version := range map[string]uint16{"v9": V9, "ipfix": IPFIX} {
		b.Run(name, func(b *testing.B) {
			var body []byte
			for range 20 {
				if version == V9 {
					body = flow.Record(body, boot)
				} else {
					body = flow.Record(body, 0)
				}
			}
			template, data := wire.V9(head, wire.Set(0, wire.Template(256, wire.FlowV9...))), wire.V9(head, wire.Set(256, body))
			if version == IPFIX {
				template, data = wire.IPFIX(head, wire.Set(2, wire.Template(256, wire.FlowIPFIX...))), wire.IPFIX(head, wire.Set(256, body))
			}
			d, p := new(Decoder), new(Packet)
			_ = d.Decode(template, 1, p)
			b.ReportAllocs()
			for b.Loop() {
				_ = d.Decode(data, 1, p)
			}
			b.ReportMetric(float64(b.N)*20/b.Elapsed().Seconds(), "records/s")
		})
	}
}
