package spread

import (
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spread/madeup"
)

type part struct {
	at int64
	model.Amount
}

func parts(from, to int64, total model.Amount, step int64) (out []part) {
	Over(from, to, total, step, func(at int64, a model.Amount) { out = append(out, part{at, a}) })
	return out
}

const ten = 1_798_279_200_000 // 2026-12-26 10:00:00 UTC

func TestOver(t *testing.T) {
	for _, c := range []struct {
		name     string
		from, to int64
		bytes    uint64
		want     []part
	}{
		{"the example of contract/flows.md", ten + 30_000, ten + 90_000, 3_000_001, []part{{ten, model.Amount{Bytes: 1_500_000, Packets: 5, Flows: 1}}, {ten + Minute, model.Amount{Bytes: 1_500_001, Packets: 5}}}},
		{"one packet", ten, ten, 60, []part{{ten, model.Amount{Bytes: 60, Packets: 10, Flows: 1}}}},
		{"exactly one minute", ten, ten + Minute, 60, []part{{ten, model.Amount{Bytes: 60, Packets: 10, Flows: 1}}}},
		{"one ms into the next minute", ten + Minute - 1, ten + Minute + 1, 3, []part{{ten, model.Amount{Bytes: 1, Packets: 5, Flows: 1}}, {ten + Minute, model.Amount{Bytes: 2, Packets: 5}}}},
	} {
		if got := parts(c.from, c.to, model.Amount{Bytes: c.bytes, Packets: 10, Flows: 1}, Minute); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// The parts add up to the record, minutes agree with 5 minutes and hours, and no part lies outside the record. The
// largest amounts need 128 bits.
func TestPartsAreExact(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for i := range 200_000 {
		from := ten + r.Int64N(4*Hour)
		to := from + r.Int64N(Hour+1)>>r.IntN(23)
		total := model.Amount{Bytes: r.Uint64() >> r.IntN(64), Packets: r.Uint64() >> r.IntN(64), Flows: 1}
		if i == 0 {
			from, to, total.Bytes, total.Packets = ten+1, ten+1+Hour, 1<<64-1, 1<<64-1
		}
		minutes := parts(from, to, total, Minute)
		var sum model.Amount
		for _, p := range minutes {
			sum.Add(p.Amount)
			if p.at+Minute <= from || p.at > to || p.at%Minute != 0 {
				t.Fatalf("%d to %d: a part at %d", from, to, p.at)
			}
		}
		if sum != total || minutes[0].Flows != 1 {
			t.Fatalf("%d to %d with %+v: the parts add up to %+v, and the first one is %+v", from, to, total, sum, minutes[0])
		}
		for _, step := range []int64{Five, Hour} {
			coarse := map[int64]model.Amount{}
			for _, p := range minutes {
				a := coarse[p.at-p.at%step]
				a.Add(p.Amount)
				coarse[p.at-p.at%step] = a
			}
			direct := parts(from, to, total, step)
			if len(direct) != len(coarse) {
				t.Fatalf("%d to %d: %d steps of %d ms, and %d from the minutes", from, to, len(direct), step, len(coarse))
			}
			for _, p := range direct {
				if coarse[p.at] != p.Amount {
					t.Fatalf("%d to %d: %+v, and %+v from the minutes", from, to, p, coarse[p.at])
				}
			}
		}
	}
}

func facts(site, rng uint32, scope model.Scope) model.Facts {
	return model.Facts{Site: site, Range: rng, Scope: scope, Class: model.ClassInternal}
}

// Which rows one record gives in each summary. The database test of chstore compares many records with SQL.
func TestWhereARecordStands(t *testing.T) {
	s01, dc1 := facts(100, 2000, model.ScopePrivate), facts(110, 2100, model.ScopePrivate)
	list, partner := facts(model.SiteOutside, 1301, model.ScopeInternet), facts(model.SiteOutside, 1999, model.ScopeInternet)
	nat := facts(110, 2200, model.ScopeFirewallNAT)
	type rows struct{ iface, pair, ranges, outside, host int }
	for _, c := range []struct {
		name     string
		mark     model.Mark
		src, dst model.Facts
		want     rows
		out      Outside
	}{
		{"between two sites", model.Counted, s01, dc1, rows{2, 1, 1, 0, 2}, Outside{}},
		{"the same, seen again", model.Kept, s01, dc1, rows{2, 0, 0, 0, 0}, Outside{}},
		{"metered on leaving", model.Extra, s01, dc1, rows{}, Outside{}},
		{"to a provider", model.Counted, s01, list, rows{2, 1, 1, 1, 1}, Outside{Mark: 1, Site: 100, Direction: model.Out, Provider: 1301}},
		{"from a partner that is on no list", model.Counted, partner, dc1, rows{2, 1, 1, 1, 1}, Outside{Mark: 1, Site: 110, Direction: model.In, Provider: 1}},
		{"outside the firewall, going out", model.Outside, nat, list, rows{2, 0, 0, 1, 0}, Outside{Mark: 3, Site: 110, Direction: model.Out, Provider: 1301}},
		{"outside the firewall, coming in", model.Outside, list, nat, rows{2, 0, 0, 1, 0}, Outside{Mark: 3, Site: 110, Direction: model.In, Provider: 1301}},
		{"outside the firewall, between two of our own", model.Outside, nat, s01, rows{2, 0, 0, 1, 0}, Outside{Mark: 3, Site: 110, Direction: model.Out, Provider: 1}},
		{"outside at both ends", model.Counted, partner, list, rows{2, 1, 1, 1, 0}, Outside{Mark: 1, Site: 1, Direction: model.Out, Provider: 1301}},
	} {
		f := model.Flow{Record: model.Record{Start: ten, End: ten, Bytes: 7, Packets: 1, InIf: 1, OutIf: 2}, Mark: c.mark, SrcFacts: c.src, DstFacts: c.dst}
		s := Summarize([]model.Flow{f}, madeup.Providers)
		if got := (rows{len(s.Interface1m), len(s.SitePair1m), len(s.RangePair5m), len(s.Outside5m), len(s.Host5m)}); got != c.want {
			t.Errorf("%s: rows %+v, want %+v", c.name, got, c.want)
		}
		if c.want.outside == 1 && len(s.Outside5m) == 1 {
			c.out.Time = ten / 1000
			if s.Outside5m[0].Key != c.out {
				t.Errorf("%s: %+v, want %+v", c.name, s.Outside5m[0].Key, c.out)
			}
		}
	}
}

func BenchmarkSummarize(b *testing.B) {
	flows := madeup.Flows(1, 250_000, time.UnixMilli(ten))
	b.ReportAllocs()
	for b.Loop() {
		Summarize(flows, madeup.Providers)
	}
	b.ReportMetric(float64(b.N*len(flows))/b.Elapsed().Seconds(), "records/s")
}
