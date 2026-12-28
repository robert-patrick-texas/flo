package exporter

import (
	"testing"

	"github.com/robert-patrick-texas/flo/internal/decode"
)

// step is one packet, and what the sequence must make of it.
type step struct {
	seq     uint32
	seconds int64 // export time
	records uint32
	uptime  uint32 // v9
	idle    int64  // ms since the packet before
	want    verdict
}

func lost(n uint32) verdict   { return verdict{lost: n} }
func filled(n uint32) verdict { return verdict{order: late, filled: n} }

func TestSequence(t *testing.T) {
	again := verdict{order: restarted}
	for _, c := range []struct {
		name    string
		version uint16
		steps   []step
	}{
		{"v9 counts packets", decode.V9, []step{{10, 1, 20, 1000, 0, verdict{}}, {11, 1, 3, 1000, 0, verdict{}}, {14, 2, 20, 2000, 0, lost(2)}}},
		{"IPFIX counts records", decode.IPFIX, []step{{100, 1, 20, 0, 0, verdict{}}, {120, 1, 5, 0, 0, verdict{}}, {145, 2, 5, 0, 0, lost(20)}, {150, 2, 0, 0, 0, verdict{}}, {150, 3, 5, 0, 0, verdict{}}}},
		{"a late packet is no loss", decode.V9, []step{{10, 1, 1, 1000, 0, verdict{}}, {13, 1, 1, 1000, 0, lost(2)}, {12, 1, 1, 1000, 0, filled(1)}, {11, 1, 1, 1000, 0, filled(1)}, {14, 1, 1, 1000, 0, verdict{}}}},
		{"late in IPFIX", decode.IPFIX, []step{{0, 1, 10, 0, 0, verdict{}}, {40, 1, 10, 0, 0, lost(30)}, {20, 1, 10, 0, 0, filled(10)}, {10, 1, 10, 0, 0, filled(10)}, {30, 1, 10, 0, 0, filled(10)}, {30, 1, 10, 0, 0, filled(0)}}},
		{"late, from before the first packet", decode.V9, []step{{10, 5, 1, 5000, 0, verdict{}}, {9, 5, 1, 5000, 0, filled(0)}, {11, 6, 1, 6000, 0, verdict{}}}},
		{"a restart is no loss", decode.V9, []step{{5000, 100, 1, 900_000, 0, verdict{}}, {0, 200, 1, 3000, 100_000, again}, {1, 201, 1, 4000, 0, verdict{}}}},
		{"a restart whose first packets are lost", decode.V9, []step{{5, 100, 1, 900_000, 0, verdict{}}, {40, 200, 1, 3000, 100_000, again}}},
		{"only the export began again", decode.V9, []step{{5000, 100, 1, 900_000, 0, verdict{}}, {0, 101, 1, 901_000, 1000, again}}},
		{"a restart in IPFIX", decode.IPFIX, []step{{500_000, 100, 10, 0, 0, verdict{}}, {0, 101, 10, 0, 1000, again}, {10, 102, 10, 0, 0, verdict{}}}},
		{"a restart from far up", decode.IPFIX, []step{{3_900_000_000, 100, 10, 0, 0, verdict{}}, {0, 160, 10, 0, 60_000, again}}},
		{"a restart from far up, after 5 minutes", decode.IPFIX, []step{{3_900_000_000, 100, 10, 0, 0, verdict{}}, {0, 400, 10, 0, 300_000, again}}},
		{"a restart from far up whose first packets are lost", decode.IPFIX, []step{{3_900_000_000, 100, 10, 0, 0, verdict{}}, {70, 400, 10, 0, 300_000, again}}},
		{"a small site restarts, and its first packets are lost", decode.IPFIX, []step{{5000, 100, 10, 0, 0, verdict{}}, {5, 300, 10, 0, 200_000, again}}},
		{"a router that restarts with an old clock", decode.V9, []step{{5000, 1000, 1, 900_000, 0, verdict{}}, {0, 400, 1, 3000, 120_000, again}, {1, 401, 1, 4000, 1000, verdict{}}}},
		{"IPFIX goes past its end", decode.IPFIX, []step{{1<<32 - 15, 100, 10, 0, 0, verdict{}}, {5, 101, 10, 0, 1000, lost(10)}}},
		{"the counter goes past its end", decode.V9, []step{{1<<32 - 1, 100, 1, 1000, 0, verdict{}}, {0, 101, 1, 2000, 0, verdict{}}, {2, 102, 1, 3000, 0, lost(1)}, {1, 102, 1, 3000, 0, filled(1)}}},
		{"the uptime goes past its end", decode.V9, []step{{7, 100, 1, 1<<32 - 500, 0, verdict{}}, {8, 101, 1, 500, 0, verdict{}}}},
		// Such a router does not count its option records: each time the counter seems to step back. No restart, and no loss.
		{"a router that counts in its own way", decode.IPFIX, []step{{100, 1, 25, 0, 0, verdict{}}, {120, 2, 20, 0, 0, verdict{}}, {140, 3, 20, 0, 0, verdict{}}}},
	} {
		s := new(sequence)
		for i, p := range c.steps {
			got := s.see(&decode.Header{Version: c.version, Sequence: p.seq, Uptime: p.uptime, Exported: p.seconds * 1000}, p.records, p.idle, 100_000, 1)
			got.minute = 0
			if got != p.want {
				t.Errorf("%s, packet %d: %+v, want %+v", c.name, i+1, got, p.want)
			}
		}
	}
}

// In IPFIX the next packet tells how many records stood in a packet that could not be read.
func TestSequenceAfterRecordsThatCannotBeRead(t *testing.T) {
	for _, c := range []struct {
		name                string
		broken, waits, most uint32
		next                uint32
		want                verdict
	}{
		{"all of them wait", 0, 20, 60, 18, verdict{waited: 18, exact: true}},
		{"some wait and some are broken", 5, 20, 65, 23, verdict{waited: 18, exact: true}},
		{"more is missing than could stand there", 0, 20, 60, 200, verdict{lost: 180, waited: 20, exact: true}},
		{"broken, and the guess is right", 20, 0, 0, 20, verdict{}},
		{"broken, and more is missing", 20, 0, 0, 50, lost(30)},
	} {
		s := new(sequence)
		s.see(&decode.Header{Version: decode.IPFIX, Exported: 1000}, 0, 0, 10_000, 1)
		s.Broken, s.Waits, s.Most = c.broken, c.waits, c.most
		got := s.see(&decode.Header{Version: decode.IPFIX, Sequence: c.next, Exported: 2000}, 1, 1000, 10_000, 1)
		got.minute = 0
		if got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// TestOnePacketAtATime loses packets one by one, of 1.5 records each. None is rounded down, the first packet does not rule
// the mean, and a packet with only templates says nothing of it.
func TestOnePacketAtATime(t *testing.T) {
	d := newDomain(1, decode.V9, 0)
	for _, n := range []int{1, 0, 2, 0, 1, 2} {
		d.count(n)
	}
	for range 10 {
		d.lose(1000, 2000, 1, true, func(m int64) int64 { return m })
	}
	if c := d.at(2000); c.LostPackets != 10 || c.LostRecords != 15 {
		t.Errorf("%d packets and %d records are lost, want 10 and 15", c.LostPackets, c.LostRecords)
	}
}
