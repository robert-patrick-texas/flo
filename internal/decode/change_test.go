package decode

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/decode/wire"
)

// form is a template of a router, and the records that it makes: some have a field more at their start.
type form struct {
	version uint16
	more    int // bytes of it
}

func (f form) template() []byte {
	list := map[uint16][]wire.Field{V9: wire.FlowV9, IPFIX: wire.FlowIPFIX}[f.version]
	if f.more > 0 {
		list = slices.Concat([]wire.Field{{ID: 9999, Length: uint16(f.more)}}, list)
	}
	return wire.Set(map[uint16]uint16{V9: 0, IPFIX: 2}[f.version], wire.Template(256, list...))
}

func (f form) records(n int) (body []byte) {
	from := map[uint16]int64{V9: boot, IPFIX: 0}[f.version]
	for range n {
		body = flow.Record(append(body, slices.Repeat([]byte{7}, f.more)...), from)
	}
	return body
}

func (f form) packet(number, second uint32, sets ...[]byte) []byte {
	h := head
	h.Sequence, h.Time, h.Uptime = number, h.Time+second, h.Uptime+1000*second
	if f.version == V9 {
		return wire.V9(h, sets...)
	}
	return wire.IPFIX(h, sets...)
}

// whole says whether a packet gave n records, each as the router sent it.
func whole(p *Packet, n int) bool {
	for _, r := range p.Flows {
		if r.Bytes != want.Bytes || r.Src != want.Src || r.InIf != want.InIf || r.Start != want.Start {
			return false
		}
	}
	return len(p.Flows) == n && p.Records == n && p.Broken == 0
}

// A packet can come after a later one that changed its template, or after the first one since a restart. It has its own template
// all the same: with the new one, one packet made 15 GB into 365 TB.
func TestALatePacketHasItsOwnTemplate(t *testing.T) {
	for _, version := range []uint16{V9, IPFIX} {
		d, p, old, changed := new(Decoder), new(Packet), form{version, 0}, form{version, 1}
		read := func(name string, flows, missing int, b []byte) {
			t.Helper()
			if err := d.Decode(b, unix*1000, p); err != nil || !whole(p, flows) || len(p.Missing) != missing || len(p.Changes) > 0 {
				t.Errorf("%d, %s: %d flows, broken %d, missing %d, changes %d (%v), want %d flows and %d missing", version, name, len(p.Flows), p.Broken, len(p.Missing), len(p.Changes), err, flows, missing)
			}
		}
		read("the first template", 2, 0, old.packet(100, 1, old.template(), wire.Set(256, old.records(2))))
		if err := d.Decode(changed.packet(110, 3, changed.template(), wire.Set(256, changed.records(2))), unix*1000, p); err != nil || !whole(p, 2) || len(p.Changes) != 1 {
			t.Errorf("%d, the change: %d flows, %d changes", version, len(p.Flows), len(p.Changes))
		}
		read("late", 3, 0, old.packet(106, 2, wire.Set(256, old.records(3))))
		read("late, with the template of then", 1, 0, old.packet(105, 2, old.template(), wire.Set(256, old.records(1))))
		read("after the change", 2, 0, changed.packet(112, 3, wire.Set(256, changed.records(2))))
		read("late, and sent after the change, which another late packet tells", 2, 0, changed.packet(108, 3, changed.template(), wire.Set(256, changed.records(2))))
		read("late, after that one", 2, 0, changed.packet(109, 3, wire.Set(256, changed.records(2))))

		h, _, _ := ReadHeader(old.packet(0, 60, nil))
		d.Templates.Restart(&h, 114+1000)
		read("the first since a restart", 0, 1, old.packet(0, 60, wire.Set(256, old.records(2))))
		read("late, from before the restart", 2, 0, changed.packet(114, 4, wire.Set(256, changed.records(2))))
		read("the template since the restart", 2, 0, old.packet(3, 61, old.template(), wire.Set(256, old.records(2))))
		read("late once more", 2, 0, changed.packet(115, 4, wire.Set(256, changed.records(2))))
	}
}

// What a template was is remembered for as many as there can be, and no more.
func TestPastTemplatesHaveALimit(t *testing.T) {
	d := &Decoder{Templates: Store{Limit: 3}}
	for i := range uint16(20) {
		decodeAll(t, d, wire.IPFIX(head, wire.Set(2, wire.Template(256+i, wire.FlowIPFIX...))), wire.IPFIX(head, wire.Set(2, wire.U16(nil, 256+i, 0))))
		if len(d.Templates.past) > 3 {
			t.Fatalf("%d are remembered", len(d.Templates.past))
		}
	}
}

// A router changes its template, and flo does not see it: flod was down, or the packet was lost. The data waits then. With the
// old template it became records of exabytes.
func TestDataThatDoesNotFitItsTemplateWaits(t *testing.T) {
	for _, version := range []uint16{V9, IPFIX} {
		for _, more := range []int{1, 2, 4} {
			for n := 1; n <= 24; n++ {
				name := fmt.Sprintf("format %d, %d bytes more, %d records", version, more, n)
				d, p, changed := new(Decoder), new(Packet), form{version, more}
				body := wire.Set(256, changed.records(n))
				_ = d.Decode(form{version, 0}.packet(1, 1, form{version, 0}.template()), unix*1000, p)
				_ = d.Decode(changed.packet(2, 2, body), unix*1000+1, p)
				if len(p.Flows) != 0 || len(p.Missing) != 1 || p.Records != 0 || p.Broken != 0 {
					t.Errorf("%s: %d flows, %d wait, broken %d", name, len(p.Flows), len(p.Missing), p.Broken)
					continue
				}
				h, sets := p.Header, slices.Clone(p.Missing)
				if _ = d.Decode(changed.packet(3, 3, changed.template()), unix*1000+2, p); !p.News {
					t.Errorf("%s: the new template is no news", name)
				}
				if d.Read(h, sets, unix*1000+1, p); !whole(p, n) || len(p.Missing) != 0 {
					t.Errorf("%s: %d flows were read later", name, len(p.Flows))
				}
			}
		}
	}
}

// The template comes again and is the same: so the router fills up its sets in its own way. What waited is read.
func TestDataThatFitsAfterAll(t *testing.T) {
	d, p, f := new(Decoder), new(Packet), form{V9, 0}
	odd := wire.Raw(256, append(f.records(2), 1, 2, 3))
	_ = d.Decode(f.packet(1, 1, f.template(), odd), 1000, p)
	if !whole(p, 2) {
		t.Errorf("with its template in the packet: %d flows", len(p.Flows))
	}
	_ = d.Decode(f.packet(2, 2, odd), 2000, p)
	h, sets := p.Header, slices.Clone(p.Missing)
	if len(sets) != 1 {
		t.Fatalf("%d sets wait", len(sets))
	}
	_ = d.Decode(f.packet(3, 3, f.template()), 3000, p)
	if news := p.News; !news {
		t.Error("nobody reads what waits")
	}
	if d.Read(h, sets, 2000, p); !whole(p, 2) || len(p.Missing) != 0 {
		t.Errorf("%d flows, %d wait", len(p.Flows), len(p.Missing))
	}
	if _ = d.Decode(f.packet(4, 4, f.template()), 4000, p); p.News {
		t.Error("the same template is news again")
	}
}

// One record holds both ways of a conversation (RFC 5103). The way back is not read, and it must not look complete.
func TestBothWaysInOneRecord(t *testing.T) {
	for back, want := range map[byte]int{0: 0, 9: 1} {
		list := append(slices.Clone(wire.FlowIPFIX), wire.Field{ID: 1, Length: 4, Vendor: reverse}, wire.Field{ID: 2, Length: 4, Vendor: reverse})
		p := decodeAll(t, new(Decoder), wire.IPFIX(head, wire.Set(2, wire.Template(256, list...)), wire.Set(256, append(flow.Record(nil, 0), 0, 0, 0, back, 0, 0, 0, 1))))
		if got := slices.Index(p.Notes, Note{Start: p.Notes[0].Start, Dated: true, Lack: LackBack}) + 1; !whole(p, 1) || got != want {
			t.Errorf("%d bytes back: %d flows, %d of them one way, want %d", back, len(p.Flows), got, want)
		}
	}
}

func TestLimitsOfNames(t *testing.T) {
	d := new(Decoder)
	for i := range uint64(maxApps + 10) {
		d.Names.app(i, "web")
	}
	for i := range uint32(maxDomains + 10) {
		d.Names.boot(i, 1)
	}
	if len(d.Names.Apps) != maxApps || len(d.Names.Boot) != maxDomains || maxApps > 20_000 || maxDomains > 1000 {
		t.Errorf("%d applications and %d domains", len(d.Names.Apps), len(d.Names.Boot))
	}
	d.Names.app(1, "mail")
	if d.Names.Apps[1] != "mail" {
		t.Error("a full list takes no new name for a number that it has")
	}
	if n := len(text([]byte(strings.Repeat("a", 5000)))); n != 200 {
		t.Errorf("a name of %d bytes is kept", n)
	}
}
