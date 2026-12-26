// Package spread cuts the amounts of a flow record into steps of time, and adds up the summaries of a batch
// (docs/design/data-model.md, "Bytes are spread over time"). It only calculates: package chstore writes the rows.
package spread

import (
	"math/bits"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// The steps of the summaries, in ms.
const (
	Minute = 60_000
	Five   = 5 * Minute
	Hour   = 60 * Minute
)

// Over cuts the amounts of a record that covers from to to (model.Record.Span, in ms) into steps, and calls add with
// the start of each step. A part is the difference of two running totals, so the parts add up to the record exactly,
// and five parts of a minute are the part of five minutes. The flow counts in the first step. No time is before 1970.
func Over(from, to int64, total model.Amount, step int64, add func(at int64, part model.Amount)) {
	at := from - from%step
	if to <= at+step {
		add(at, total)
		return
	}
	var done model.Amount
	for ; at < to; at += step {
		passed := uint64(min(to, at+step) - from)
		sum := model.Amount{Bytes: share(total.Bytes, passed, uint64(to-from)), Packets: share(total.Packets, passed, uint64(to-from)), Flows: total.Flows}
		add(at, model.Amount{Bytes: sum.Bytes - done.Bytes, Packets: sum.Packets - done.Packets, Flows: sum.Flows - done.Flows})
		done = sum
	}
}

// share is total*passed/whole, rounded down. The product needs 128 bits. passed is never more than whole, so the
// result fits.
func share(total, passed, whole uint64) uint64 {
	high, low := bits.Mul64(total, passed)
	part, _ := bits.Div64(high, low, whole)
	return part
}
