package decode

import (
	"encoding/json"
	"net/netip"
	"reflect"
	"slices"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/decode/wire"
	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	unix = 1_798_000_000
	boot = int64(unix)*1000 - 500_000
)

var (
	head = wire.Head{Uptime: 500_000, Time: unix, Sequence: 3, Domain: 7}
	flow = wire.Flow{Src: netip.MustParseAddr("192.0.2.10"), Dst: netip.MustParseAddr("203.0.113.9"), SrcPort: 50000, DstPort: 443, Protocol: 6, TOS: 0xb8,
		Flags: 0x1b, In: 5, Out: 9, NextHop: netip.MustParseAddr("198.51.100.1"), Bytes: 6_000_001, Packets: 4001, Start: boot + 1000, End: boot + 60_999}
	want = model.Record{Domain: 7, Start: boot + 1000, End: boot + 60_999, Exported: unix * 1000, Src: flow.Src, Dst: flow.Dst, SrcPort: 50000, DstPort: 443,
		Protocol: 6, TCPFlags: 0x1b, DSCP: 46, NextHop: flow.NextHop, Bytes: 6_000_001, Packets: 4001, InIf: 5, OutIf: 9}
)

func decodeAll(t *testing.T, d *Decoder, packets ...[]byte) *Packet {
	t.Helper()
	p := new(Packet)
	for i, b := range packets {
		if err := d.Decode(b, int64(unix+i)*1000, p); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func v9Flows(sets ...[]byte) []byte { return wire.V9(head, sets...) }

func TestAFlowInBothFormats(t *testing.T) {
	for name, packet := range map[string][]byte{
		"v9":    wire.V9(head, wire.Set(0, wire.Template(256, wire.FlowV9...)), wire.Set(256, flow.Record(flow.Record(nil, boot), boot))),
		"ipfix": wire.IPFIX(head, wire.Set(2, wire.Template(256, wire.FlowIPFIX...)), wire.Set(256, flow.Record(flow.Record(nil, 0), 0))),
	} {
		p := decodeAll(t, new(Decoder), packet)
		if len(p.Flows) != 2 || p.Flows[0] != want || p.Flows[1] != want || p.Records != 2 || p.Broken != 0 {
			t.Errorf("%s: %d records, broken %d\n got %+v\nwant %+v", name, p.Records, p.Broken, p.Flows, want)
		}
	}
}

// field makes a record from single fields, after both addresses.
type field struct {
	wire.Field
	value []byte
}

func one(t *testing.T, ipfix bool, list ...field) model.Record {
	t.Helper()
	fields, data := []wire.Field{{ID: 8, Length: 4}, {ID: 12, Length: 4}}, []byte{192, 0, 2, 1, 203, 0, 113, 1}
	for _, f := range list {
		fields, data = append(fields, f.Field), append(data, f.value...)
	}
	packet := wire.V9(head, wire.Set(0, wire.Template(300, fields...)), wire.Set(300, data))
	if ipfix {
		packet = wire.IPFIX(head, wire.Set(2, wire.Template(300, fields...)), wire.Set(300, data))
	}
	p := decodeAll(t, new(Decoder), packet)
	if len(p.Flows) != 1 || p.Broken != 0 {
		t.Fatalf("%d flows, broken %d, missing %d", len(p.Flows), p.Broken, len(p.Missing))
	}
	return p.Flows[0]
}

func TestFieldsThatNeedCare(t *testing.T) {
	f := func(id uint16, value ...byte) field {
		return field{wire.Field{ID: id, Length: uint16(len(value))}, value}
	}
	long := append([]byte{255, 1, 44}, make([]byte, 300)...)
	const boot = int64(unix)*1000 - 100_000
	// A router sends an unknown field, vendor fields, and values of variable length, short and long. All of it is passed over (R-03).
	r := one(t, true, f(9999, 1, 2, 3), field{wire.Field{ID: 12242, Length: 2, Vendor: 9}, []byte{1, 2}}, field{wire.Field{ID: 82, Length: variable}, []byte{2, 'a', 'b'}},
		field{wire.Field{ID: 460, Length: variable, Vendor: 9}, long}, f(1, 7))
	if r.Bytes != 7 {
		t.Errorf("after unknown fields: %d bytes", r.Bytes)
	}
	for _, c := range []struct {
		name  string
		got   model.Record
		check func(model.Record) bool
	}{
		{"ICMP as one field", one(t, true, f(4, 1), f(11, 0, 0), f(32, 8, 0)), func(r model.Record) bool { return r.DstPort == 0x800 }},
		{"ICMP as two fields", one(t, true, f(4, 58), f(178, 135), f(179, 3)), func(r model.Record) bool { return r.DstPort == 135<<8|3 }},
		{"ICMP fields in a TCP flow", one(t, true, f(4, 6), f(11, 1, 187), f(32, 0, 0)), func(r model.Record) bool { return r.DstPort == 443 }},
		{"DSCP by its own field", one(t, true, f(195, 46)), func(r model.Record) bool { return r.DSCP == 46 }},
		{"leaving, by the direction", one(t, false, f(61, 1)), func(r model.Record) bool { return r.Leaving }},
		{"leaving, with only the bytes that went out", one(t, false, f(23, 0, 9)), func(r model.Record) bool { return r.Leaving && r.Bytes == 9 }},
		{"VRF and AS", one(t, true, f(234, 0, 0, 0, 4), f(16, 0xfd, 0xe8), f(17, 0, 0, 0xfd, 0xe9)), func(r model.Record) bool { return r.VRF == 4 && r.SrcAS == 65000 && r.DstAS == 65001 }},
		{"no next hop", one(t, true, f(15, 0, 0, 0, 0)), func(r model.Record) bool { return !r.NextHop.IsValid() }},
		{"seconds", one(t, true, f(150, wire.U32(nil, unix)...), f(151, wire.U32(nil, unix+5)...)), func(r model.Record) bool { return r.Start == unix*1000 && r.End == (unix+5)*1000 }},
		{"microseconds, as NTP writes them", one(t, true, f(154, wire.U32(nil, 2_208_988_800+unix, 1<<31)...)), func(r model.Record) bool { return r.Start == unix*1000+500 && r.End == r.Start }},
		{"before the export", one(t, true, f(158, wire.U32(nil, 3_000_000)...), f(159, wire.U32(nil, 1_000_000)...)), func(r model.Record) bool { return r.Start == (unix-3)*1000 && r.End == (unix-1)*1000 }},
		{"a start and a duration", one(t, true, f(150, wire.U32(nil, unix)...), f(161, 0x27, 0x10)), func(r model.Record) bool { return r.End == (unix+10)*1000 }},
		{"uptime in IPFIX, with the start of the router", one(t, true, f(22, wire.U32(nil, 1000)...), f(21, wire.U32(nil, 2000)...), f(160, wire.U32(nil, uint32(boot>>32), uint32(boot&0xffffffff))...)),
			func(r model.Record) bool { return r.Start == boot+1000 && r.End == boot+2000 }},
		{"no time at all", one(t, true, f(1, 1)), func(r model.Record) bool { return r.Start == 0 && r.End == 0 }},
	} {
		if !c.check(c.got) {
			t.Errorf("%s: %+v", c.name, c.got)
		}
	}
}

// The uptime of a router begins again after 49 days. A flow that began before still has the right time.
func TestTheUptimeBeginsAgain(t *testing.T) {
	h := head
	h.Uptime = 5000
	started := int64(unix)*1000 - 5000 - 1<<32
	f := flow
	f.Start, f.End = unix*1000-20_000, unix*1000-1000
	p := decodeAll(t, new(Decoder), wire.V9(h, wire.Set(0, wire.Template(256, wire.FlowV9...)), wire.Set(256, f.Record(nil, started))))
	if p.Flows[0].Start != f.Start || p.Flows[0].End != f.End {
		t.Errorf("from %d to %d, want %d to %d", p.Flows[0].Start, p.Flows[0].End, f.Start, f.End)
	}
}

func TestIPv6AndBothInOneTemplate(t *testing.T) {
	src, dst := netip.MustParseAddr("2001:db8::1"), netip.MustParseAddr("2001:db8::2")
	fields := []wire.Field{{ID: 8, Length: 4}, {ID: 12, Length: 4}, {ID: 27, Length: 16}, {ID: 28, Length: 16}, {ID: 62, Length: 16}}
	data := slices.Concat(make([]byte, 8), src.AsSlice(), dst.AsSlice(), netip.MustParseAddr("fe80::1").AsSlice(), flow.Src.AsSlice(), flow.Dst.AsSlice(), make([]byte, 48))
	p := decodeAll(t, new(Decoder), v9Flows(wire.Set(0, wire.Template(256, fields...)), wire.Set(256, data)))
	if len(p.Flows) != 2 || p.Flows[0].Src != src || p.Flows[0].Dst != dst || !p.Flows[0].NextHop.IsLinkLocalUnicast() || p.Flows[1].Src != flow.Src || p.Flows[1].Dst != flow.Dst {
		t.Errorf("%+v", p.Flows)
	}
}

func TestOptionData(t *testing.T) {
	iface := slices.Concat(wire.U32(nil, 5), wire.Text("Te0/0/0", 16), wire.Text("To the WAN", 24))
	sampler := slices.Concat(wire.U32(nil, 1), []byte{3, 2}, wire.U32(nil, 100))
	apps := slices.Concat(wire.U32(nil, 1), wire.U32(nil, 0x0d0001bb), wire.Text("https", 24))
	names := []wire.Field{{ID: 82, Length: 16}, {ID: 83, Length: 24}}
	sampling := []wire.Field{{ID: 48, Length: 1}, {ID: 49, Length: 1}, {ID: 50, Length: 4}}
	app := []wire.Field{{ID: 95, Length: 4}, {ID: 96, Length: 24}}
	system := []wire.Field{{ID: 1, Length: 4}}
	line := []wire.Field{{ID: 130, Length: 4}}
	tagged := []wire.Field{{ID: 8, Length: 4}, {ID: 12, Length: 4}, {ID: 95, Length: 4}}
	data := slices.Concat(flow.Src.AsSlice(), flow.Dst.AsSlice(), wire.U32(nil, 0x0d0001bb))
	for name, packets := range map[string][2][]byte{
		"v9": {wire.V9(head, wire.Set(1, wire.OptionsV9(260, []wire.Field{{ID: 2, Length: 4}}, names)), wire.Set(1, wire.OptionsV9(261, system, sampling)), wire.Set(1, wire.OptionsV9(262, system, app)),
			wire.Set(260, iface), wire.Set(261, sampler), wire.Set(262, apps)), wire.V9(head, wire.Set(0, wire.Template(256, tagged...)), wire.Set(256, data))},
		"ipfix": {wire.IPFIX(head, wire.Set(3, wire.OptionsIPFIX(260, []wire.Field{{ID: 10, Length: 4}}, names)), wire.Set(3, wire.OptionsIPFIX(261, line, sampling)), wire.Set(3, wire.OptionsIPFIX(262, line, app)),
			wire.Set(260, iface), wire.Set(261, sampler), wire.Set(262, apps)), wire.IPFIX(head, wire.Set(2, wire.Template(256, tagged...)), wire.Set(256, data))},
	} {
		d := new(Decoder)
		p := decodeAll(t, d, packets[0])
		learned := Learned{Kinds: []string{OptionInterfaces, OptionSampling, OptionApplications}, Interfaces: []Interface{{5, "Te0/0/0", "To the WAN"}}, Samplers: []Sampler{{ID: 3, Rate: 100}}}
		if !reflect.DeepEqual(p.Learned, learned) || p.Records != 3 || len(p.Flows) != 0 {
			t.Errorf("%s: %+v, %d records", name, p.Learned, p.Records)
		}
		if p = decodeAll(t, d, packets[1]); len(p.Flows) != 1 || p.Flows[0].App != "https" {
			t.Errorf("%s: the flow has no application: %+v", name, p.Flows)
		}
	}
}

func TestSamplingInWords(t *testing.T) {
	for _, c := range []struct{ rate, space, want uint32 }{{1, 99, 100}, {10, 990, 100}, {1, 0, 1}, {512, 0, 512}, {2, 1, 2}} {
		body := slices.Concat(wire.U32(nil, 1), wire.U32(nil, c.rate, c.space))
		p := decodeAll(t, new(Decoder), wire.IPFIX(head, wire.Set(3, wire.OptionsIPFIX(261, []wire.Field{{ID: 302, Length: 4}}, []wire.Field{{ID: 305, Length: 4}, {ID: 306, Length: 4}})), wire.Set(261, body)))
		if len(p.Learned.Samplers) != 1 || p.Learned.Samplers[0].Rate != c.want {
			t.Errorf("%d and %d skipped: %+v, want %d", c.rate, c.space, p.Learned.Samplers, c.want)
		}
		ends := []byte{192, 0, 2, 1, 203, 0, 113, 1}
		p = decodeAll(t, new(Decoder), wire.IPFIX(head, wire.Set(2, wire.Template(300, wire.Field{ID: 8, Length: 4}, wire.Field{ID: 12, Length: 4}, wire.Field{ID: 305, Length: 4}, wire.Field{ID: 306, Length: 4})), wire.Set(300, wire.U32(ends, c.rate, c.space))))
		if len(p.Flows) != 1 || p.Rate != c.want {
			t.Errorf("%d and %d skipped in a flow record: %d, want %d", c.rate, c.space, p.Rate, c.want)
		}
	}
}

func TestDataWithoutItsTemplateDoesNotStopThePacket(t *testing.T) {
	d := new(Decoder)
	p := decodeAll(t, d, v9Flows(wire.Set(999, make([]byte, 40)), wire.Set(0, wire.Template(256, wire.FlowV9...)), wire.Set(256, flow.Record(nil, boot))))
	if len(p.Missing) != 1 || p.Missing[0].ID != 999 || len(p.Flows) != 1 {
		t.Fatalf("missing %d, flows %d", len(p.Missing), len(p.Flows))
	}
	set := []Set{{ID: 256, Body: flow.Record(nil, boot)}, {ID: 998, Body: make([]byte, 8)}}
	if d.Read(p.Header, set, unix*1000, p); len(p.Flows) != 1 || p.Flows[0] != want || len(p.Missing) != 1 {
		t.Errorf("read later: %+v, missing %d", p.Flows, len(p.Missing))
	}
}

func TestSavedTemplatesReadTheSame(t *testing.T) {
	d := new(Decoder)
	decodeAll(t, d, wire.IPFIX(head, wire.Set(2, wire.Template(256, append(wire.FlowIPFIX[:len(wire.FlowIPFIX):len(wire.FlowIPFIX)], wire.Field{ID: 5, Length: variable, Vendor: 9})...)),
		wire.Set(3, wire.OptionsIPFIX(260, []wire.Field{{ID: 10, Length: 4}}, []wire.Field{{ID: 82, Length: variable}}))))
	saved, err := json.Marshal(d.Templates.List())
	if err != nil {
		t.Fatal(err)
	}
	var list []*Template
	if err := json.Unmarshal(saved, &list); err != nil {
		t.Fatal(err)
	}
	after := new(Decoder)
	after.Templates.Load(append(list, nil))
	p := decodeAll(t, after, wire.IPFIX(head, wire.Set(256, append(flow.Record(nil, 0), 2, 1, 1)), wire.Set(260, append(wire.U32(nil, 5), 3, 'T', 'e', '0'))))
	if len(p.Flows) != 1 || p.Flows[0] != want || len(p.Learned.Interfaces) != 1 || p.Learned.Interfaces[0].Name != "Te0" {
		t.Errorf("%+v, %+v", p.Flows, p.Learned)
	}
	if after.Templates.Dirty || !reflect.DeepEqual(after.Templates.List(), d.Templates.List()) {
		t.Error("the templates changed on the way")
	}
}

// The uptime in a flow record has 32 bits and begins again after 49.7 days. The start of the router comes as option data.
func TestUptimeInIPFIXAfterItsEnd(t *testing.T) {
	const now, day = int64(1_798_000_000_000), int64(24 * 3600 * 1000)
	head := wire.Head{Time: uint32(now / 1000), Sequence: 1}
	for _, days := range []int64{1, 49, 50, 60, 1000} {
		boot, d := now-days*day, new(Decoder)
		up := func(ms int64) uint32 { return uint32(ms - boot) }
		decodeAll(t, d, wire.IPFIX(head, wire.Set(3, wire.OptionsIPFIX(260, []wire.Field{{ID: 149, Length: 4}}, []wire.Field{{ID: 160, Length: 8}})),
			wire.Set(260, wire.U32(nil, 0, uint32(uint64(boot)>>32), uint32(boot)))))
		p := decodeAll(t, d, wire.IPFIX(head, wire.Set(2, wire.Template(256, wire.Field{ID: 8, Length: 4}, wire.Field{ID: 12, Length: 4}, wire.Field{ID: 22, Length: 4}, wire.Field{ID: 21, Length: 4})),
			wire.Set(256, wire.U32(nil, 0xc0000201, 0xc0000202, up(now-30_000), up(now-1000)))))
		if r := p.Flows[0]; r.Start != now-30_000 || r.End != now-1000 || !p.ByBoot {
			t.Errorf("%d days up: the flow ran from %d to %d ms before now", days, now-r.Start, now-r.End)
		}
	}
}

// A host that asks for its address sends from 0.0.0.0. In a record with a field for each family, the empty one is not used.
func TestEmptyAddresses(t *testing.T) {
	v4 := func(id uint16, a string) field {
		return field{wire.Field{ID: id, Length: 4}, netip.MustParseAddr(a).AsSlice()}
	}
	v6 := func(id uint16, a string) field {
		return field{wire.Field{ID: id, Length: 16}, netip.MustParseAddr(a).AsSlice()}
	}
	for _, c := range []struct {
		fields   []field
		src, dst string
	}{
		{[]field{v4(8, "0.0.0.0"), v4(12, "255.255.255.255")}, "0.0.0.0", "255.255.255.255"},
		{[]field{v4(8, "0.0.0.0"), v4(12, "0.0.0.0"), v6(27, "2001:db8::1"), v6(28, "2001:db8::2")}, "2001:db8::1", "2001:db8::2"},
		{[]field{v4(8, "192.0.2.1"), v4(12, "192.0.2.2"), v6(27, "::"), v6(28, "::")}, "192.0.2.1", "192.0.2.2"},
		{[]field{v4(8, "0.0.0.0"), v4(12, "0.0.0.0"), v6(27, "::"), v6(28, "ff02::1")}, "::", "ff02::1"},
		{[]field{v6(27, "::"), v6(28, "::"), v4(8, "0.0.0.0"), v4(12, "255.255.255.255")}, "0.0.0.0", "255.255.255.255"},
	} {
		var template []wire.Field
		var data []byte
		for _, f := range c.fields {
			template, data = append(template, f.Field), append(data, f.value...)
		}
		p := decodeAll(t, new(Decoder), wire.IPFIX(wire.Head{Time: unix}, wire.Set(2, wire.Template(256, template...)), wire.Set(256, data)))
		if r := p.Flows[0]; r.Src.String() != c.src || r.Dst.String() != c.dst {
			t.Errorf("%v to %v, want %s to %s", r.Src, r.Dst, c.src, c.dst)
		}
	}
}

// An address has 4 or 16 bytes. A record without two of them is no flow, and none may go on without an address.
func TestAnAddressOfTheWrongLength(t *testing.T) {
	for _, length := range []uint16{0, 3, 5, 48} {
		p := decodeAll(t, new(Decoder), wire.V9(wire.Head{Time: unix}, wire.Set(0, wire.Template(256, wire.Field{ID: 8, Length: length}, wire.Field{ID: 12, Length: 4}, wire.Field{ID: 1, Length: 4})), wire.Set(256, make([]byte, length+8))))
		if len(p.Flows) != 0 {
			t.Errorf("%d bytes: %+v", length, p.Flows)
		}
	}
}
