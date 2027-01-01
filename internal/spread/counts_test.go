package spread

import (
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spread/madeup"
)

// What the hosts of all pairs sent and received is what the records have, to the byte, however many sums they came by. Each record is in one direction of
// one row for each hour that it touches.
func TestPairsAddUpToTheRecords(t *testing.T) {
	flows := madeup.Flows(3, 20_000, time.UnixMilli(ten))
	sums := []*Sum[Pair]{NewPairs(0, 0).Sum, NewPairs(0, 0).Sum, NewPairs(0, 0).Sum}
	var want model.Amount
	parts := uint64(0)
	for i := range flows {
		f := &flows[i]
		from, to := f.Span()
		end := func(facts model.Facts, host [16]byte) PairEnd {
			return PairEnd{Host: host, Site: facts.Site, Range: facts.Range}
		}
		Pairs{sums[i%3]}.Add(from, to, model.Amount{Bytes: f.Bytes, Packets: f.Packets, Flows: 1}, end(f.SrcFacts, f.Src.As16()), end(f.DstFacts, f.Dst.As16()), f.Category, f.Initiator)
		want.Add(model.Amount{Bytes: f.Bytes, Packets: f.Packets})
		Over(from, to, model.Amount{}, Hour, func(int64, model.Amount) { parts++ })
	}
	rows, none := Together(false, sums...)
	seen, got := map[Pair]bool{}, model.Amount{}
	for _, r := range rows {
		if seen[r.Key] || r.Key.Time%3600 != 0 {
			t.Fatalf("%+v stands twice, or is no hour", r.Key)
		}
		seen[r.Key] = true
		got.Add(r.Amount)
		if !r.Key.Known && string(r.Key.Client.Host[:]) > string(r.Key.Server.Host[:]) {
			t.Fatalf("nobody knows who began, and the client is the higher address: %+v", r.Key)
		}
	}
	want.Flows = parts
	if got != want || len(rows) < 10_000 || none != nil {
		t.Errorf("%d rows have %+v, want %+v", len(rows), got, want)
	}
	for _, s := range sums {
		if s.Len() != 0 {
			t.Errorf("a sum still holds %d rows", s.Len())
		}
	}
}

// A sum for a part of the time leaves out what lies outside of it: a day that is made again takes nothing of the next one.
func TestASumOfAPartOfTheTime(t *testing.T) {
	hour := int64(ten - ten%Hour)
	for _, c := range []struct{ from, to, want int64 }{{0, 0, 3000}, {hour, 0, 2000}, {0, hour, 1000}, {hour, hour + Hour, 1000}} {
		pairs, tunnels := NewPairs(c.from, c.to), NewTunnels(c.from, c.to)
		total := model.Amount{Bytes: 3000, Packets: 3, Flows: 1}
		pairs.Add(hour-Hour, hour+2*Hour, total, PairEnd{}, PairEnd{}, 1, model.BySource)
		tunnels.Add(hour-Hour, hour+2*Hour, total, Tunnel{Tunnel: 7})
		for what, sum := range map[string]int64{"pairs": bytesOf(pairs.Rows()), "tunnels": bytesOf(tunnels.Rows())} {
			if sum != c.want {
				t.Errorf("%s from %d to %d have %d bytes, want %d", what, c.from, c.to, sum, c.want)
			}
		}
	}
}

func bytesOf[K comparable](rows []Row[K]) (n int64) {
	for _, r := range rows {
		n += int64(r.Bytes)
	}
	return n
}
