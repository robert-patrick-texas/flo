package capacity

import (
	"math"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

var noon = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC) // a Tuesday

func close(a, b float64) bool { return math.Abs(a-b) <= 1e-4*max(1, math.Abs(b)) }

// known gives a figure as a number. -1: it is not known.
func known(p *float64) float64 {
	if p == nil {
		return -1
	}
	return *p
}

func step(from time.Time, seconds, bits float64) query.CapacityStep {
	return query.CapacityStep{Interface: 1, Direction: model.In, From: from.Unix(), Seconds: seconds, Bytes: bits / 8 * seconds}
}

// TestReadingsOfACounter: the readings never begin with a quarter of an hour. One that lies over two of them gives each its part, and
// nothing is lost. The peak is that of a reading, and the time over 80% is that of the readings.
func TestReadingsOfACounter(t *testing.T) {
	w := newWay(1000, noon, noon.Add(time.Hour), quarter)
	first := noon.Add(-3 * time.Minute)
	total := 0.0
	for i := range 13 { // from 11:57 to 13:02
		bits := 100.0
		if i == 4 { // from 12:17
			bits = 900
		}
		s := step(first.Add(time.Duration(i)*5*time.Minute), 300, bits)
		w.add(s)
		total += s.Bytes
	}
	if w.known != 3600 || w.read(late) != 1 {
		t.Errorf("%v seconds are known, and the counters cover %v", w.known, w.read(late))
	}
	if want := total - 100.0/8*180 - 100.0/8*120; !close(w.total, want) {
		t.Errorf("the hour has %v bytes, want %v", w.total, want)
	}
	u := w.answer(make([]bool, 4))
	if known(u.Peak) != 900 || !u.PeakAt.Equal(noon.Add(17*time.Minute)) || *u.MinutesOver80 != 5 {
		t.Errorf("peak %v at %v, over 80%% for %v minutes", known(u.Peak), u.PeakAt, *u.MinutesOver80)
	}
	if want := (900.0*300 + 100*600) / 900; !close(known(u.P95), want) {
		t.Errorf("the 95th percentile is %v, want that of the quarter from 12:15: %v", known(u.P95), want)
	}
	if u.BusinessP95 != nil {
		t.Errorf("without a business hour it is %v", *u.BusinessP95)
	}
}

// TestTheQuartersOfTheClock: 5 minutes from 12:15 on are busy. Whenever the period begins, the 95th percentile of so few means is that
// of this quarter of an hour, and a piece of one is no mean.
func TestTheQuartersOfTheClock(t *testing.T) {
	busy := noon.Add(15 * time.Minute)
	for begin := -10; begin <= 20; begin += 5 {
		from := noon.Add(time.Duration(begin) * time.Minute)
		w := newWay(0, from, from.Add(2*time.Hour), quarter)
		for at := from; at.Before(from.Add(2 * time.Hour)); at = at.Add(5 * time.Minute) {
			bits := 100.0
			if at.Equal(busy) {
				bits = 1000
			}
			w.add(step(at, 300, bits))
		}
		want := 400.0
		if begin == 20 { // the busy part is not in the period
			want = 100
		}
		if got := known(w.percentile95(always)); !close(got, want) {
			t.Errorf("from %s: %v, want %v", from.Format(time.TimeOnly), got, want)
		}
	}
	piece := newWay(0, noon.Add(10*time.Minute), noon.Add(20*time.Minute), quarter)
	piece.add(step(noon.Add(10*time.Minute), 300, 900))
	piece.add(step(noon.Add(15*time.Minute), 300, 100))
	if p := piece.percentile95(always); p != nil {
		t.Errorf("two pieces of 5 minutes give a 95th percentile: %v", *p)
	}
}

// TestShortReadings: the option snmp.counters_every goes from 1 to 15 minutes. The peak and the time over 80% are known with each step,
// and a single full minute is no peak.
func TestShortReadings(t *testing.T) {
	for _, seconds := range []int{60, 90, 120, 180, 240, 300, 900} {
		w := newWay(1000, noon, noon.Add(6*time.Hour), quarter)
		for i, at := 0, 0; at < 6*3600; i++ {
			long := seconds + i%3 - 1 // the answers of a router do not come at even times
			bits := 850.0
			if seconds == 60 && i == 60 {
				bits = 5000
			}
			w.add(step(noon.Add(time.Duration(at)*time.Second), float64(long), bits))
			at += long
		}
		u := w.answer(make([]bool, 24))
		want := 850.0
		if seconds == 60 {
			want = (4*850.0 + 5000) / 5
		}
		if u.MinutesOver80 == nil || *u.MinutesOver80 < 350 || *u.MinutesOver80 > 361 || math.Abs(known(u.Peak)-want) > 20 {
			t.Errorf("readings of %d seconds: peak %v, want %v, and over 80%%: %v", seconds, known(u.Peak), want, u.MinutesOver80)
		}
	}
	w := newWay(1000, noon, noon.Add(time.Hour), quarter)
	for i := range 20 { // each second minute is not known
		w.add(step(noon.Add(time.Duration(2*i)*time.Minute), 60, 900))
	}
	if u := w.answer(make([]bool, 4)); u.Peak != nil {
		t.Errorf("minutes with gaps between them give a mean of 5 minutes: %v", *u.Peak)
	}
}

// TestWhatNobodyMeasured is not known, and never 0.
func TestWhatNobodyMeasured(t *testing.T) {
	w := newWay(1000, noon, noon.Add(time.Hour), quarter)
	if w.bytes != nil || w.read(late) != 0 || newWay(1000, noon, noon.Add(5*time.Minute), quarter).read(late) != 0 {
		t.Errorf("without a reading it holds %d cells, and covers %v of the hour", len(w.bytes), w.read(late))
	}
	u := w.answer(make([]bool, 4))
	if u.P95 != nil || u.Peak != nil || u.Average != nil || u.MinutesOver80 != nil || w.points(1)[0] != nil {
		t.Errorf("of nothing it says %+v", u)
	}
	w.add(step(noon.Add(15*time.Minute), 300, 500)) // 5 minutes of a quarter are too few for its mean
	if u = w.answer(make([]bool, 4)); u.P95 != nil || known(u.Peak) != 500 || known(u.Average) != 500 {
		t.Errorf("of 5 minutes it says p95 %v, peak %v, mean %v", known(u.P95), known(u.Peak), known(u.Average))
	}
	if got := w.read(late); !close(got, 1-(900.0+2400)/3600) {
		t.Errorf("the counters cover %v of the hour", got)
	}
	free := newWay(0, noon, noon.Add(time.Hour), quarter)
	free.add(step(noon, 900, 500))
	if u = free.answer(make([]bool, 4)); u.MinutesOver80 != nil || known(u.P95) != 500 {
		t.Errorf("without a rate it says %v minutes over 80%%", *u.MinutesOver80)
	}
}

// TestTheNewestReading can be on its way, so it is not missing. An older gap is.
func TestTheNewestReading(t *testing.T) {
	for name, c := range map[string]struct {
		until time.Duration
		skip  int
		want  float64
	}{"on its way": {55 * time.Minute, -1, 1}, "stopped": {40 * time.Minute, -1, 1 - 20.0/60}, "a hole": {time.Hour, 4, 1 - 5.0/60}} {
		w := newWay(1000, noon, noon.Add(time.Hour), quarter)
		for i := range int(c.until / (5 * time.Minute)) {
			if i != c.skip {
				w.add(step(noon.Add(time.Duration(i)*5*time.Minute), 299, 100)) // whole seconds: one is lost here and there
			}
		}
		if got := w.read(late); math.Abs(got-c.want) > 0.01 || (got == 1) != (c.want == 1) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	w := newWay(1000, noon, noon.Add(time.Hour), quarter)
	for i := range 3 {
		w.add(step(noon.Add(time.Duration(i)*quarter), 900, 100))
	}
	if soon, never := w.read(2*quarter), w.read(late); soon != 1 || never == 1 {
		t.Errorf("a reading of 15 minutes that is on its way: %v with a step of 15 minutes, %v with one of 5", soon, never)
	}
}

func TestBusinessHours(t *testing.T) {
	zone, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 12, 18, 0, 0, 0, 0, zone) // a Friday
	n := 0
	for i, open := range business(from, quarter, 4*96, zone) {
		if !open {
			continue
		}
		n++
		if at := from.Add(time.Duration(i) * quarter); at.Hour() < 8 || at.Hour() > 17 || at.Weekday() != time.Friday && at.Weekday() != time.Monday {
			t.Errorf("%s is no business hour", at)
		}
	}
	if n != 2*40 {
		t.Errorf("a Friday and a Monday have %d business quarters, want 80", n)
	}
}
