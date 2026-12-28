package truth

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

func TestPartsAddUp(t *testing.T) {
	for _, amount := range []uint64{0, 1, 7, 6_000_001, 1 << 62} {
		for _, all := range []int64{1, 999, 120_000, 3_600_000} {
			sum := uint64(0)
			for x := int64(0); x < all; x += 777 {
				sum += Part(amount, x, min(all, x+777), all)
			}
			if sum != amount {
				t.Errorf("the parts of %d over %d ms add up to %d", amount, all, sum)
			}
		}
	}
	if Part(5, 0, 0, 0) != 5 {
		t.Error("a flow of no length keeps its bytes")
	}
}

func TestCut(t *testing.T) {
	for _, c := range []struct {
		clock      Clock
		start, end int64
		want       []Piece
	}{
		{Clock{Active: 60_000}, 30_000, 150_000, []Piece{{30_000, 90_000}, {90_000, 150_000}}},
		{Clock{Active: 60_000}, 5, 5, []Piece{{5, 5}}},
		{Clock{Active: 60_000, Full: true}, 30_000, 200_000, []Piece{{30_000, 120_000}, {120_000, 180_000}, {180_000, 200_000}}},
		{Clock{Active: 60_000, Delay: 3}, 0, 60_001, []Piece{{3, 60_003}, {60_003, 60_004}}},
		{Clock{Active: 60_000, Restarts: []int64{70_000}}, 0, 140_000, []Piece{{0, 60_000}, {60_000, 70_000}, {70_000, 130_000}, {130_000, 140_000}}},
	} {
		got := c.clock.Cut(c.start, c.end)
		if len(got) != len(c.want) || c.clock.Count(c.start, c.end) != len(c.want) {
			t.Errorf("%+v from %d to %d: %v, and not %v", c.clock, c.start, c.end, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%+v: piece %d is %v, and not %v", c.clock, i, got[i], c.want[i])
			}
		}
	}
}

// TestTheTransferOfTheContract is "In time" of contract/flows.md, and number 5 of its table: S02 has the flow as in, S01 as out.
func TestTheTransferOfTheContract(t *testing.T) {
	from := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	at := func(s int64) int64 { return from.UnixMilli() + s*1000 }
	b := NewBook("transfer", 1, from, from.Add(5*time.Minute))
	s01 := &End{Site: "S01", Kind: model.FieldSite, Organizations: []string{"ops-field", "ops"}, Groups: []string{"enterprise"}}
	s02 := &End{Site: "S02", Kind: model.FieldSite, Organizations: []string{"ops"}, Groups: []string{"enterprise"}}
	b.Add(&Flow{Src: s01, Dst: s02, Application: "Backup", Start: at(30), End: at(150), Bytes: 6_000_001, Packets: 6000,
		Seen: []Sighting{{In: "s01-wan-r01:Te0/0/1", Out: "s01-wan-r01:Te0/0/0", Counts: true, Clock: Clock{Active: 60_000}}, {In: "s02-wan-r01:Te0/0/0", Clock: Clock{Active: 180_000}, Extra: 56}}})
	x := b.Truth(5)
	whole := model.Amount{Bytes: 6_000_001, Packets: 6000, Flows: 2}
	if x.Total != whole || x.Sites["S01"].Out != whole || x.Sites["S02"].In != whole || x.Sites["S01"].In.Flows+x.Sites["S02"].Out.Flows != 0 {
		t.Errorf("total %+v, sites %+v", x.Total, x.Sites)
	}
	if o := x.Organizations; o["ops"].Out != whole || o["ops"].In.Flows != 0 || o["ops-field"].Out != whole {
		t.Errorf("a parent holds its children, once: %+v", o)
	}
	if i := x.Interfaces["s02-wan-r01:Te0/0/0"].In; i != (model.Amount{Bytes: 6_000_001 + 56*6000, Packets: 6000, Flows: 1}) {
		t.Errorf("the second router: %+v", i)
	}
	if m := x.Minutes; len(m) != 3 || m[0].Amount.Flows != 1 || m[1].Amount.Flows != 1 || m[2].Amount.Flows != 0 || apart(m[1].Amount.Bytes, 3_000_000) > 1 || m[0].Amount.Bytes+m[1].Amount.Bytes+m[2].Amount.Bytes != whole.Bytes {
		t.Errorf("minutes: %+v", m)
	}
	path := filepath.Join(t.TempDir(), "truth.json")
	if err := Write(path, x); err != nil {
		t.Fatal(err)
	}
	again, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if d := Differences(x, again, 0); len(d) > 0 {
		t.Errorf("the file changed the truth: %v", d)
	}
	again.Total.Bytes++
	again.Sites["S03"] = model.InOut{In: whole}
	again.Minutes[1].Amount.Bytes += 3
	if d := Differences(x, again, 2); len(d) != 3 {
		t.Errorf("three differences, and not %q", d)
	}
}
