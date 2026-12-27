package capacity

import (
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
)

const (
	quarter = 15 * time.Minute
	// enough is the part of a cell that must be known before its mean counts.
	enough = 2.0 / 3
	// jitter is what two readings can lie apart, in seconds, because their times are whole seconds.
	jitter = 5
	// moment is how long the means are that the peak and the time over 80% go by, in seconds.
	moment = 300
)

// way is what is known of one direction of a line in a period. A cell is a quarter of an hour, or an hour, by the clock: else the same
// traffic would have another 95th percentile every 5 minutes. The first and the last one can lie in the period for a part.
type way struct {
	rate     float64 // bit/s. 0: an interface without a circuit, of which only the percentile is asked
	from, to int64   // seconds since 1970
	first    int64   // when the first cell begins
	cell     int64   // seconds
	cells    int
	bytes    []float32 // of each cell. nil until something is known, so that a question that waits in line holds little
	seconds  []float32 // of each cell, those that are known

	known, total float64 // seconds, and bytes
	end, missed  float64 // the end of the newest step, and the seconds between two steps that nobody knows
	peak         float64 // bit/s. Below 0: none
	peakAt       int64
	over80       float64            // seconds
	open         query.CapacityStep // readings that together are no mean of 5 minutes yet
}

func newWay(rate uint64, from, to time.Time, cell time.Duration) *way {
	w := &way{rate: float64(rate), from: from.Unix(), to: to.Unix(), first: from.Truncate(cell).Unix(), cell: int64(cell.Seconds()), peak: -1, end: float64(from.Unix())}
	w.cells = int((w.to - w.first + w.cell - 1) / w.cell)
	return w
}

// add takes one step. A reading of a counter can lie over two cells: then each one gets its part.
func (w *way) add(s query.CapacityStep) {
	if w.bytes == nil {
		w.bytes, w.seconds = make([]float32, w.cells), make([]float32, w.cells)
	}
	if s.From >= w.from {
		w.join(s)
	}
	begin, end := max(float64(s.From), float64(w.from)), min(float64(s.From)+s.Seconds, float64(w.to))
	if begin-w.end > jitter {
		w.missed += begin - w.end
	}
	w.end = max(w.end, end)
	for begin < end {
		i := (int64(begin) - w.first) / w.cell
		part := min(end, float64(w.first+(i+1)*w.cell)) - begin
		amount := s.Bytes * part / s.Seconds
		w.bytes[i] += float32(amount)
		w.seconds[i] += float32(part)
		w.known += part
		w.total += amount
		begin += part
	}
}

// join puts readings together until they are as near to 5 minutes as they can be, and holds that mean against the peak and the rate.
// Readings with a gap between them have no mean together.
func (w *way) join(s query.CapacityStep) {
	if float64(s.From-w.open.From)-w.open.Seconds > jitter {
		w.open = query.CapacityStep{From: s.From}
	}
	w.open.Seconds, w.open.Bytes = w.open.Seconds+s.Seconds, w.open.Bytes+s.Bytes
	if w.open.Seconds+s.Seconds/2 < moment {
		return
	}
	mean := w.open.Bytes * 8 / w.open.Seconds
	if mean > w.peak {
		w.peak, w.peakAt = mean, w.open.From
	}
	if w.rate > 0 && mean > 0.8*w.rate {
		w.over80 += w.open.Seconds
	}
	w.open = query.CapacityStep{}
}

// read is the part of the period that the readings of a counter cover. 1: nothing is missing, but for a reading that is on its way,
// which can take as long as late.
func (w *way) read(late time.Duration) float64 {
	if w.known == 0 {
		return 0 // of a short period, all could be on its way
	}
	missed := w.missed
	if rest := float64(w.to) - w.end; rest > late.Seconds() {
		missed += rest
	}
	return 1 - missed/float64(w.to-w.from)
}

// mean gives bit/s in a cell, or nil where too little of it is known.
func (w *way) mean(cell int) *float64 {
	if w.known == 0 || float64(w.seconds[cell]) < enough*float64(w.cell) {
		return nil
	}
	return new(float64(w.bytes[cell]) * 8 / float64(w.seconds[cell]))
}

// always counts each cell.
func always(int) bool { return true }

// percentile95 is the 95th percentile of the known cells that count. nil: none is known.
func (w *way) percentile95(counts func(cell int) bool) *float64 {
	var list []float64
	for i := range w.cells {
		if m := w.mean(i); m != nil && counts(i) {
			list = append(list, *m)
		}
	}
	return model.Percentile95(list)
}

// points gives the mean of every so many cells together.
func (w *way) points(cells int) []*float64 {
	out := make([]*float64, 0, w.cells/cells+1)
	for i := 0; i < w.cells; i += cells {
		bytes, seconds := 0.0, 0.0
		for j := i; j < min(i+cells, len(w.bytes)); j++ {
			bytes, seconds = bytes+float64(w.bytes[j]), seconds+float64(w.seconds[j])
		}
		if seconds == 0 {
			out = append(out, nil)
			continue
		}
		out = append(out, new(bytes*8/seconds))
	}
	return out
}

func working(t time.Time) bool { return t.Weekday() != time.Saturday && t.Weekday() != time.Sunday }

// business says of each cell from a moment on whether it is in the business hours: working days from 8 to 18.
func business(from time.Time, cell time.Duration, n int, zone *time.Location) []bool {
	out := make([]bool, n)
	for i := range out {
		at := from.Add(time.Duration(i) * cell).In(zone)
		out[i] = working(at) && at.Hour() >= 8 && at.Hour() < 18
	}
	return out
}
