package spool

import (
	"encoding/binary"
	"encoding/json"
	"flag"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
	"github.com/robert-patrick-texas/flo/internal/spread/madeup"
)

func TestAFlowKeepsEveryField(t *testing.T) {
	flows := madeup.Flows(1, 5_000, ten)
	flows[1].Src, flows[1].Dst, flows[1].NextHop = netip.MustParseAddr("2001:db8::1"), netip.MustParseAddr("192.0.2.1"), netip.Addr{}
	flows[2].Bytes, flows[2].Packets, flows[2].ClockShift, flows[2].Clock = 1<<64-1, 1<<64-1, -1<<63, 41_000
	flows[3] = model.Flow{Record: model.Record{Received: ten.UnixMilli()}}
	payload := encodeFlows(flows)
	got, err := decodeFlows(payload, len(flows), map[string]string{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := range flows {
		if !reflect.DeepEqual(got[i], flows[i]) {
			t.Fatalf("flow %d is\n%+v\nwant\n%+v", i, got[i], flows[i])
		}
	}
	t.Logf("%.1f bytes for each flow", float64(len(payload))/float64(len(flows)))
	if size := len(payload) / len(flows); size > 90 {
		t.Errorf("a flow takes %d bytes: the option spool.max_size promises 83", size)
	}
	// A new field of the type must be in the file too, or a stored flow would lack it.
	if n := reflect.TypeFor[model.Flow]().NumField() + reflect.TypeFor[model.Record]().NumField() + reflect.TypeFor[model.Facts]().NumField(); n != 41 {
		t.Errorf("model.Flow has %d fields, and codec.go knows 41: add the new one at the end of a flow on disk", n)
	}
}

// The release before wrote no field that this one added, and does not know what the next one adds.
func TestAFlowOfAnotherRelease(t *testing.T) {
	flows := madeup.Flows(2, 1, ten)
	flows[0].Tags = nil
	base := flows[0].Received
	var w writer
	w.flow(&flows[0], base)
	for name, record := range map[string][]byte{"without the last field": w.b[:len(w.b)-1], "with one more field": append(w.b[:len(w.b):len(w.b)], 1, 2, 3)} {
		payload := append(binary.AppendUvarint(binary.AppendVarint(nil, base), uint64(len(record))), record...)
		got, err := decodeFlows(payload, 1, map[string]string{}, nil)
		if err != nil || !reflect.DeepEqual(got, flows) {
			t.Errorf("%s: %+v (%v)", name, got, err)
		}
	}
	if _, err := decodeFlows([]byte{0}, 1, map[string]string{}, nil); err == nil {
		t.Error("a frame that says one flow and has none gives no error")
	}
}

var update = flag.Bool("update", false, "write testdata/format-1.batch again: only before the first release")

// Every later release reads this file. Never write it again after a release.
func TestFormat1(t *testing.T) {
	const golden = "testdata/format-1.batch"
	flows := madeup.Flows(3, 20, ten)
	health := model.Health{Collector: model.CollectorMinute{Time: ten.Unix(), Name: "flo1", Records: 20},
		Coverage: []model.CoverageMinute{{Time: ten.Unix(), Site: 100, Direction: model.Out, Expected: 1, Reporting: 1, Share: 1}}}
	if *update {
		o := options(t.TempDir(), Limits{Bytes: 1 << 20, Records: 1_000})
		o.Settings = fake.Settings{S: withLists(1301, 1302)}
		s := open(t, o)
		if err := s.Put(t.Context(), flows); err != nil {
			t.Fatal(err)
		}
		if err := s.PutHealth(t.Context(), health); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(s.o.Directory, openName(1)))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	b, err := decodeBatch(data, len(flows))
	if err != nil || b.Number != 1 || b.Collector != 1 || !reflect.DeepEqual(b.Flows, flows) || !reflect.DeepEqual(b.Health, []model.Health{health}) ||
		!slices.Equal(b.Lists, []uint32{1301, 1302}) {
		t.Errorf("format 1 reads as %+v (%v)", b, err)
	}
}

func TestAFileOfALaterFormat(t *testing.T) {
	h := head{Format: format + 1, Needs: needs, Number: 5}
	copy(h.Magic[:], magic)
	if _, err := decodeBatch(h.bytes(), 0); err != nil {
		t.Errorf("a newer file that this release can read is refused: %v", err)
	}
	h.Needs = format + 1
	if _, err := decodeBatch(h.bytes(), 0); err == nil || !strings.Contains(err.Error(), "newer release") {
		t.Errorf("a file that needs a newer release gives %v", err)
	}
}

// flod is killed in the middle of a write, at each byte. What Put had finished stays, and the rest is cut off.
func TestACutAtEachByte(t *testing.T) {
	s := open(t, options(t.TempDir(), Limits{Bytes: 1 << 20, Records: 1_000}))
	path := filepath.Join(s.o.Directory, openName(1))
	var ends []int // of each frame
	for i := range uint64(3) {
		put(t, s, i, 2)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		ends = append(ends, len(data))
	}
	whole, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for cut := range len(whole) + 1 {
		if err := os.WriteFile(filepath.Join(dir, openName(1)), whole[:cut], 0o600); err != nil {
			t.Fatal(err)
		}
		want := 0
		for _, end := range ends {
			if cut >= end {
				want += 2
			}
		}
		e, ok, err := recoverOpen(dir, openName(1))
		if err != nil || e.records != want {
			t.Fatalf("cut at byte %d: %d flows (%v), want %d", cut, e.records, err, want)
		}
		if !ok {
			continue
		}
		b, err := e.read(dir, (*os.File).Sync)
		if (want > 0 && err != nil) || len(b.Flows) != want {
			t.Fatalf("cut at byte %d: the sealed file has %d flows (%v), want %d", cut, len(b.Flows), err, want)
		}
		if err := os.Remove(filepath.Join(dir, e.name())); err != nil {
			t.Fatal(err)
		}
	}
}

// A byte that changed on disk is found, and never becomes a wrong flow.
func TestADamagedByte(t *testing.T) {
	flows := madeup.Flows(4, 3, ten)
	h := head{Format: format, Needs: needs, Number: 1}
	copy(h.Magic[:], magic)
	clean := append(append(h.bytes(), frame(kindFlows, 2, encodeFlows(flows[:2]))...), frame(kindFlows, 1, encodeFlows(flows[2:]))...)
	for i := headSize; i < len(clean); i++ {
		data := append([]byte(nil), clean...)
		data[i] ^= 0x10
		b, err := decodeBatch(data, 3)
		want := flows[:2] // the other frame is whole
		if i < headSize+frameSize+len(encodeFlows(flows[:2])) {
			want = flows[2:]
		}
		if err == nil || !reflect.DeepEqual(b.Flows, want) {
			t.Fatalf("a change of byte %d gives %d flows and %v", i, len(b.Flows), err)
		}
	}
}

func TestNames(t *testing.T) {
	e := entry{number: 1_798_279_200_000, records: 250_000, first: ten}
	if got, ok := parseName(e.name()); !ok || got.number != e.number || got.records != e.records || !got.first.Equal(e.first) {
		t.Errorf("%s reads as %+v", e.name(), got)
	}
	for _, name := range []string{"lock", "cursor-main", "1-2-3.batch", e.name() + "x", openName(1)} {
		if _, ok := parseName(name); ok {
			t.Errorf("%s is taken for a batch", name)
		}
	}
}

func FuzzDecodeBatch(f *testing.F) {
	h := head{Format: format, Needs: needs, Number: 1}
	copy(h.Magic[:], magic)
	health, _ := json.Marshal(model.Health{})
	f.Add(append(append(h.bytes(), frame(kindFlows, 2, encodeFlows(madeup.Flows(1, 2, ten)))...), frame(kindHealth, 0, health)...))
	f.Fuzz(func(t *testing.T, payload []byte) {
		_, _ = decodeBatch(payload, 1)
		// The checksum stops nearly all of it, so the inner part gets it directly too.
		_, _ = decodeFlows(payload, 3, map[string]string{}, nil)
	})
}

func BenchmarkPut(b *testing.B) {
	flows := madeup.Flows(1, 1_000, ten)
	s, err := Open(b.Context(), options(b.TempDir(), Limits{Bytes: 100 << 30, Records: 250_000}))
	if err != nil {
		b.Fatal(err)
	}
	defer kill(s)
	b.ReportAllocs()
	for b.Loop() {
		if err := s.Put(b.Context(), flows); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(b.N*len(flows))/b.Elapsed().Seconds(), "flows/s")
}
