package exporter

import (
	"math"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// longest is the longest timeout that flo can see, in seconds.
const longest = 600

// timeouts are the active and the inactive timeout of a router, as its flows show them. They hold for the last 5 to 10
// minutes: next begins a new time.
type timeouts struct {
	active         int64                  // seconds, as seen last
	rounds         int                    // calls of next
	lasted, waited [2][longest + 1]uint32 // flows by how long they lasted, and by how long the router waited after the last packet
}

const (
	finOrReset = 0x05
	tcp        = 6
)

func (t *timeouts) see(r *model.Record) {
	if r.End < r.Start || r.Start == 0 {
		return
	}
	lasted := (r.End - r.Start + 500) / 1000
	if lasted <= longest {
		t.lasted[0][lasted]++
	}
	if t.active > 0 && lasted >= t.active*9/10 {
		return // the active timeout cut it, so the router did not wait
	}
	// A TCP flow that ended goes out at once, and says nothing about the timeout.
	if waited := (r.Exported - r.End + 500) / 1000; waited >= 1 && waited <= longest && (r.Protocol != tcp || r.TCPFlags&finOrReset == 0) {
		t.waited[0][waited]++
	}
}

func (t *timeouts) next() {
	t.rounds++
	t.lasted[1], t.waited[1] = t.lasted[0], t.waited[0]
	t.lasted[0], t.waited[0] = [longest + 1]uint32{}, [longest + 1]uint32{}
}

// seen gives both timeouts in ms. 0: not known. A long transfer is cut at the active timeout, so that is the longest time
// that more than a few flows lasted. The router waits for the inactive timeout after most of the others.
func (t *timeouts) seen() (active, idle int64) {
	all := uint32(0)
	for s := range longest + 1 {
		all += t.lasted[0][s] + t.lasted[1][s]
	}
	few := max(3, uint32(math.Ceil(float64(all)/1000)))
	for s := longest; s > 1; s-- {
		if t.lasted[0][s]+t.lasted[1][s] >= few {
			active = int64(s) * 1000
			break
		}
	}
	if active > 0 && active/1000 != t.active { // the flows that it cut are among those that waited
		t.active, t.waited = active/1000, [2][longest + 1]uint32{}
	}
	// A router looks for old flows now and then, so a timeout of 15 seconds shows as 15 and 16: two together count.
	best, sum, before := uint32(0), uint32(0), uint32(0)
	for s := 1; s <= longest; s++ {
		n := t.waited[0][s] + t.waited[1][s]
		if sum += n; n+before > best {
			best, idle = n+before, int64(s)*1000
			if before > n/4 {
				idle -= 1000
			}
		}
		before = n
	}
	if best < 5 || best < sum/4 {
		return active, 0 // too few flows, or too far apart, to say
	}
	return active, idle
}
