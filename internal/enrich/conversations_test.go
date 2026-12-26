package enrich

import (
	"net/netip"
	"testing"
	"unsafe"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// talk is one record from a (198.18.1.9) or, with back, from b (203.0.113.9).
type talk struct {
	back     bool
	start    int64 // ms after 10:00
	src, dst uint16
	flags    uint16
	router   uint32
	want     model.Initiator
}

func (x talk) record(protocol uint8) model.Record {
	a, b := netip.MustParseAddr("198.18.1.9"), netip.MustParseAddr("203.0.113.9")
	if x.back {
		a, b = b, a
	}
	return model.Record{Router: x.router, Protocol: protocol, Src: a, Dst: b, SrcPort: x.src, DstPort: x.dst, TCPFlags: x.flags, Start: at + x.start, End: at + x.start + 1000, Exported: at + x.start + 60_000}
}

const (
	syn, synAck, ack = uint16(flagSYN), uint16(flagSYN | flagACK), uint16(flagACK)
	rstAck           = uint16(0x04 | flagACK)
	first, second    = model.BySource, model.ByDestination
	unknown          = model.ByUnknown
)

func TestInitiator(t *testing.T) {
	for _, c := range []struct {
		name     string
		protocol uint8
		talks    []talk
	}{
		{"the ports, then the times", tcp, []talk{{start: 5, src: 50000, dst: 443, flags: synAck, want: first}, {back: true, start: 25, src: 443, dst: 50000, flags: synAck, want: second}}},
		{"the answer arrives first", tcp, []talk{{back: true, start: 25, src: 443, dst: 50000, flags: synAck, want: second}, {start: 5, src: 50000, dst: 443, flags: synAck, want: first}}},
		{"a second apart: the times win over the ports", tcp, []talk{{start: 5, src: 20, dst: 50000, flags: synAck, want: second}, {back: true, start: 1005, src: 50000, dst: 20, flags: synAck, want: second}, {start: 5, src: 20, dst: 50000, flags: synAck, want: first}}},
		{"less than that is no more than the clock of NetFlow v9: the ports win", tcp, []talk{{back: true, start: 5, src: 443, dst: 50000, flags: synAck, want: second}, {start: 1004, src: 50000, dst: 443, flags: synAck, want: first}}},
		{"two high ports", 17, []talk{{start: 5, src: 50000, dst: 40000, want: unknown}, {back: true, start: 25, src: 40000, dst: 50000, want: second}}},
		{"the same millisecond", 17, []talk{{start: 5, src: 50000, dst: 53, want: first}, {back: true, start: 5, src: 53, dst: 50000, want: second}}},
		{"registered ports", 17, []talk{{start: 5, src: 50000, dst: 3478, want: first}}},
		{"the same service port at both ends", 17, []talk{{start: 5, src: 123, dst: 123, want: unknown}}},
		{"a fragment without ports", 17, []talk{{start: 5, src: 0, dst: 0, want: unknown}}},
		{"only a SYN", tcp, []talk{{start: 5, src: 50000, dst: 40000, flags: syn, want: first}}},
		{"the answer to a scan, seconds later", tcp, []talk{{start: 0, src: 45000, dst: 40000, flags: syn, want: first}, {back: true, start: 5000, src: 40000, dst: 45000, flags: rstAck, want: second}}},
		{"a scan from a service port", tcp, []talk{{start: 0, src: 20, dst: 40000, flags: syn, want: first}, {back: true, start: 3, src: 40000, dst: 20, flags: rstAck, want: second}, {start: 6, src: 20, dst: 40000, flags: ack, want: first}}},
		{"a scan that finds a service", tcp, []talk{{start: 0, src: 20, dst: 40000, flags: syn, want: first}, {back: true, start: 3, src: 40000, dst: 20, flags: synAck, want: second}}},
		{"each end asked, on the same ports", tcp, []talk{{start: 0, src: 45000, dst: 40000, flags: syn, want: first}, {back: true, start: 5000, src: 40000, dst: 45000, flags: syn, want: first}, {start: 5010, src: 45000, dst: 40000, flags: rstAck, want: second}}},
		{"records out of order", 17, []talk{{start: 2000, src: 50000, dst: 40000, want: unknown}, {start: 5, src: 50000, dst: 40000, want: unknown}, {back: true, start: 1500, src: 40000, dst: 50000, want: second}}},
		{"longer than the memory of a silence", tcp, []talk{{start: 5, src: 50000, dst: 40000, flags: synAck, want: unknown}, {back: true, start: 25, src: 40000, dst: 50000, flags: synAck, want: second},
			{start: 400_000, src: 50000, dst: 40000, flags: ack, want: first}, {start: 800_000, src: 50000, dst: 40000, flags: ack, want: first}, {back: true, start: 1_200_000, src: 40000, dst: 50000, flags: ack, want: second}}},
		{"running since before flo: later records say nothing of the start", tcp, []talk{{back: true, start: 5, src: 443, dst: 50000, flags: ack, want: second}, {start: 30_000, src: 50000, dst: 443, flags: ack, want: first}}},
		{"a router that sends no flags", tcp, []talk{{start: 5, src: 50000, dst: 40000, want: unknown}, {back: true, start: 25, src: 40000, dst: 50000, want: second}}},
		{"the next minutes of a long one", tcp, []talk{{start: 5, src: 50000, dst: 40000, flags: synAck, want: unknown}, {back: true, start: 25, src: 40000, dst: 50000, flags: synAck, want: second},
			{back: true, start: 60_025, src: 40000, dst: 50000, flags: ack, want: second}, {start: 60_105, src: 50000, dst: 40000, flags: ack, want: first}}},
		{"two routers: their clocks are never compared", 17, []talk{{start: 5, src: 50000, dst: 40000, router: 1, want: unknown}, {back: true, start: 25, src: 40000, dst: 50000, router: 2, want: unknown}}},
		{"after a long silence it is a new one", 17, []talk{{start: 5, src: 50000, dst: 40000, want: unknown}, {back: true, start: forget*1000 + 5, src: 40000, dst: 50000, want: unknown}}},
		{"ping", icmp, []talk{{start: 5, dst: 8 << 8, want: first}, {back: true, start: 25, dst: 0, want: second}}},
		{"a reply alone in IPv4 looks like no type", icmp, []talk{{start: 5, dst: 0, want: unknown}}},
		{"a reply alone in IPv6", icmpV6, []talk{{start: 5, dst: 129 << 8, want: second}}},
		{"a protocol without ports", 50, []talk{{start: 5, want: unknown}, {back: true, start: 25, want: unknown}}},
	} {
		table := newConversations(64)
		for i, x := range c.talks {
			r := x.record(c.protocol)
			if got := table.initiator(&r, model.ScopeInternet); got != x.want {
				t.Errorf("%s, record %d: %s, want %s", c.name, i+1, got, x.want)
			}
		}
	}
	r := talk{src: 5000, dst: 5000}.record(17)
	if got := newConversations(64).initiator(&r, model.ScopeNone); got != model.BySource {
		t.Errorf("to a multicast address: %s", got)
	}
}

// The table never grows. A new conversation takes the place of the one that was silent the longest.
func TestConversationsHaveALimit(t *testing.T) {
	table := newConversations(perBucket) // one bucket
	pair := func(i int64) (there, back model.Record) {
		p := uint16(40000 + i)
		return talk{start: i * 1000, src: 50000, dst: p}.record(17), talk{back: true, start: i*1000 + 500, src: p, dst: 50000}.record(17)
	}
	for i := range int64(perBucket + 1) {
		there, _ := pair(i)
		table.initiator(&there, model.ScopeInternet)
	}
	if len(table.buckets) != 1 {
		t.Fatalf("%d buckets", len(table.buckets))
	}
	for i := int64(perBucket); i > 0; i-- {
		if _, back := pair(i); table.initiator(&back, model.ScopeInternet) != model.ByDestination {
			t.Errorf("conversation %d is forgotten", i)
		}
	}
	if _, back := pair(0); table.initiator(&back, model.ScopeInternet) != model.ByUnknown {
		t.Error("the oldest conversation is still there")
	}
}

// Two customers of one router can use the same addresses, each in a VRF of its own.
func TestConversationsOfTwoVRFs(t *testing.T) {
	table := newConversations(64)
	there, back := talk{start: 0, src: 50000, dst: 40000}.record(17), talk{back: true, start: 25, src: 40000, dst: 50000}.record(17)
	back.VRF = 2
	table.initiator(&there, model.ScopeInternet)
	if got := table.initiator(&back, model.ScopeInternet); got != unknown {
		t.Errorf("a record of another VRF: %s", got)
	}
}

// A router whose clock is a day ahead, or a day behind, must not push out the conversations of the others, nor lose its own.
func TestConversationsWithAWrongClock(t *testing.T) {
	const day = 86_400_000
	for _, c := range []struct {
		name        string
		busy, quiet int64 // how far the clock of each router is ahead
	}{{"both right", 0, 0}, {"the busy router is ahead", day, 0}, {"the quiet router is behind", 0, -day}} {
		table := newConversations(perBucket) // one bucket
		see := func(x talk, ahead int64) model.Initiator {
			r := x.record(17)
			r.Start, r.End, r.Exported, r.ClockShift = r.Start+ahead, r.End+ahead, r.Exported+ahead, -ahead
			return table.initiator(&r, model.ScopeInternet)
		}
		for i := range uint16(perBucket) {
			see(talk{start: int64(i) * 1000, src: 50000, dst: 40000 + i, router: 2}, c.busy)
		}
		for i := range uint16(3) {
			see(talk{start: 60_000 + int64(i)*1000, src: 50000, dst: 40000 + i, router: 1}, c.quiet)
			see(talk{start: 60_500 + int64(i)*1000, src: 51000, dst: 40000 + i, router: 2}, c.busy)
		}
		for i := range uint16(3) {
			if got := see(talk{back: true, start: 62_500 + int64(i)*1000, src: 40000 + i, dst: 50000, router: 1}, c.quiet); got != second {
				t.Errorf("%s: the answer of conversation %d is from the %s", c.name, i, got)
			}
		}
	}
}

func TestSizeOfTheMemory(t *testing.T) {
	e, err := New(network(t), quiet)
	if err != nil {
		t.Fatal(err)
	}
	if n, size := len(e.recent.buckets), unsafe.Sizeof(e.recent.buckets[0]); n*perBucket != 4_194_304 || uintptr(n)*size != 128<<20 {
		t.Errorf("%d buckets of %d bytes, and the comment says 128 MB", n, size)
	}
}
