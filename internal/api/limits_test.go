package api

import (
	"crypto/sha256"
	"fmt"
	"sync"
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
	key := func(i int) searchKey { return sha256.Sum256([]byte(fmt.Sprint(i))) }
	for i := range 3 * maxSearches {
		if !x.fresh(key(i), sameSearch) {
			t.Fatalf("the search %d is taken for another one", i)
		}
		if len(x.last) > maxSearches {
			t.Fatalf("it holds %d searches", len(x.last))
		}
	}
	if x.fresh(key(3*maxSearches-1), sameSearch) {
		t.Error("the same search twice is two lines")
	}
	if clock.Add(sameSearch); !x.fresh(key(3*maxSearches-1), sameSearch) {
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
	w.s.figures.forget()
	if x := made[apitypes.Label](w.bench, w.reader, "GET", "/labels/"+text(w.label), nil); x.BytesDay != nil {
		t.Errorf("a label shows %g bytes, and flo did not read all pairs", *x.BytesDay)
	}
}

// TestManyAtOnce opens the lists with figures from several browsers at the same moment. With the race detector it finds what two
// answers share. Nobody is refused: a page sends all of its questions at once.
func TestManyAtOnce(t *testing.T) {
	w := newWorld(t)
	w.carry(usual...)
	paths := []string{"/groups", "/labels", "/organizations", "/ranges", "/interfaces", "/tags", "/categories", "/routers", "/status", "/quality?last=2h", "/collectors"}
	var all sync.WaitGroup
	for i := range 4 * len(paths) {
		who, path := []person{w.operator, w.admin}[i%2], paths[i%len(paths)]
		if path == "/collectors" {
			who = w.admin
		}
		all.Go(func() {
			if r := w.send(who, "GET", path, nil); r.status != 200 {
				t.Errorf("%s: %d %s", path, r.status, r.body)
			}
		})
	}
	all.Wait()
	shares := made[listOf[apitypes.Group]](w.bench, w.reader, "GET", "/groups", nil)
	for _, x := range shares.Items {
		if x.Enabled && x.ShareDay == nil {
			t.Errorf("the share of %s is not known", x.Name)
		}
	}
}
