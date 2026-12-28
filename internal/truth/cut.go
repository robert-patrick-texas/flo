package truth

import "math/bits"

// Clock is how one router cuts a flow into records. All times are in ms.
type Clock struct {
	Delay    int64   // how much later than the first router it sees each packet
	Active   int64   // active timeout: a longer flow gives a record each time it has passed
	Full     bool    // and that record comes with the next full minute
	Restarts []int64 // the router ends every flow here and begins it again
}

// Piece is the time that one record covers.
type Piece struct{ From, To int64 }

// Cut gives the records of a flow that passes from start to end at the first router.
func (c Clock) Cut(start, end int64) []Piece {
	out := make([]Piece, 0, 1+(end-start)/max(1, c.Active))
	c.cut(start, end, func(p Piece) { out = append(out, p) })
	return out
}

// Count gives their number.
func (c Clock) Count(start, end int64) (n int) {
	c.cut(start, end, func(Piece) { n++ })
	return n
}

func (c Clock) cut(start, end int64, piece func(Piece)) {
	from, end := start+c.Delay, end+c.Delay
	for {
		to := c.Next(from, end)
		piece(Piece{from, to})
		if to == end {
			return
		}
		from = to
	}
}

// Next says when the record that begins at from ends, for a flow that ends at end. Both are times of this router.
func (c Clock) Next(from, end int64) int64 {
	to := end
	if c.Active > 0 {
		if to = from + c.Active; c.Full {
			to = (to + 59_999) / 60_000 * 60_000
		}
		to = min(end, to)
	}
	for _, r := range c.Restarts {
		if from < r && r < to {
			to = r
		}
	}
	return to
}

// Part is what passes from x to y of an amount that passes evenly in the time all. The parts of a whole add up to it
// exactly: each one is the difference of two running totals, rounded up.
func Part(amount uint64, x, y, all int64) uint64 {
	if all <= 0 {
		return amount
	}
	return upTo(amount, y, all) - upTo(amount, x, all)
}

func upTo(amount uint64, t, all int64) uint64 {
	high, low := bits.Mul64(amount, uint64(t))
	low, carry := bits.Add64(low, uint64(all-1), 0)
	q, _ := bits.Div64(high+carry, low, uint64(all))
	return q
}
