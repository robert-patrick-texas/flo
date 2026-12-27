package api

import (
	"fmt"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestTheMemoryOfSearches has an end, whoever fills it.
func TestTheMemoryOfSearches(t *testing.T) {
	clock := new(model.TestClock)
	clock.Set(time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC))
	x := newSearches(&Server{Options: Options{Now: clock.Now}})
	for i := range 3 * maxSearches {
		if !x.fresh(fmt.Sprint(i)) {
			t.Fatalf("the search %d is taken for another one", i)
		}
		if len(x.last) > maxSearches {
			t.Fatalf("it holds %d searches", len(x.last))
		}
	}
	if x.fresh(fmt.Sprint(3*maxSearches - 1)) {
		t.Error("the same search twice is two lines")
	}
	if clock.Add(sameSearch); !x.fresh(fmt.Sprint(3*maxSearches - 1)) {
		t.Error("the same search after a while is no line")
	}
}

// TestTooMuchForTheFigures: beyond a limit an amount is not known. It is never a part of the truth.
func TestTooMuchForTheFigures(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	ranges := []string{}
	for i := range maxFresh + 1 {
		ranges = append(ranges, fmt.Sprintf("203.0.%d.%d/32", 113+i/256, i%256))
	}
	e := made[apitypes.Effect](w.bench, w.operator, "POST", "/labels?dry_run=true", apitypes.LabelInput{Name: "Many", Ranges: ranges, Enabled: true})
	if e.BytesDay != nil || len(e.Warnings) != 1 {
		t.Errorf("a change with %d new ranges: %+v", len(ranges), e)
	}
	must(t, chdb.Exec(t.Context(), w.flows, fmt.Sprintf("INSERT INTO range_pair_5m (time, src_range, dst_range, bytes) SELECT toDateTime(%d), 1000 + number %% 2000, 10000 + intDiv(number, 2000), 1 FROM numbers(%d)", w.end.Add(-time.Hour).Unix()/300*300, maxPairs+1)))
	w.s.figures.at = time.Time{}
	if x := made[apitypes.Label](w.bench, w.reader, "GET", "/labels/"+text(w.label), nil); x.BytesDay != nil {
		t.Errorf("a label shows %g bytes, and flo did not read all pairs", *x.BytesDay)
	}
}
