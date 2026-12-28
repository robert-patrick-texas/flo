package exporter

import (
	"cmp"
	"math"

	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	longest     = 3600 // seconds: the longest active timeout that flo can see
	longestIdle = 600
	finOrReset  = 0x05
	tcp         = 6
)

// timeouts are the active and the inactive timeout of a router, as its flows show them. They hold for the last 5 to 10
// minutes, or for one or two active timeouts when that is longer: next begins a new time.
type timeouts struct {
	active        int64                      // seconds, as seen last
	begun, turned int64                      // ms: the first and the last time that began
	lasted        [2][longest + 1]uint32     // flows by how long they lasted
	waited        [2][longestIdle + 1]uint32 // and by how long the router waited after the last packet
}

// cuts are the longest records of a router, in ms, and in how many minutes one of about that length came.
type cuts struct {
	Lasted  int64 `json:"lasted"`
	Last    int64 `json:"last"`
	Minutes int   `json:"minutes"`
}

// see says whether that is news.
func (c *cuts) see(lasted, at int64) bool {
	switch {
	case 50*lasted > 51*c.Lasted || at-c.Last > 3*longest*1000:
		*c = cuts{lasted, at, 1}
	case 50*lasted >= 49*c.Lasted && at-c.Last >= minute:
		c.Last, c.Minutes = at, c.Minutes+1
		return c.Minutes == sureTimeout
	}
	return false
}

// see takes a record that tells a time in ms: how long the flow lasted, or how long after the record before this one came.
func (t *timeouts) see(r *model.Record, tells int64) {
	if r.End < r.Start || r.Start == 0 {
		return
	}
	lasted := (tells + 500) / 1000
	if lasted <= longest {
		t.lasted[0][lasted]++
	}
	if t.active > 0 && lasted >= t.active*9/10 {
		return // the active timeout cut it, so the router did not wait
	}
	// A TCP flow that ended goes out at once, and says nothing about the timeout.
	if waited := (r.Exported - r.End + 500) / 1000; waited >= 1 && waited <= longestIdle && (r.Protocol != tcp || r.TCPFlags&finOrReset == 0) {
		t.waited[0][waited]++
	}
}

func (t *timeouts) next(at int64) {
	if at-t.turned < t.active*1000 {
		return
	}
	t.begun, t.turned = cmp.Or(t.begun, at), at
	t.lasted[1], t.waited[1] = t.lasted[0], t.waited[0]
	t.lasted[0], t.waited[0] = [longest + 1]uint32{}, [longestIdle + 1]uint32{}
}

// young says that flod has not seen the router for long enough to know its timeouts. was is the active one from before, in ms.
func (t *timeouts) young(at, was int64) bool {
	return t.begun == 0 || at-t.begun < max(stateEvery*minute, 2*was)
}

// seen gives both timeouts in ms. 0: not known. A long transfer is cut at the active timeout, so that is the longest time
// that more than a few flows lasted. No flow lasts longer: so one that did shows a longer timeout, however few there are. The router
// waits for the inactive timeout after most of the others.
//
// A router that repeats the start tells the time between two records. That is longer when one between them was lost, so there most of them say it.
func (t *timeouts) seen(repeats bool) (active, idle int64) {
	if repeats {
		const from = longFlow / 1000 // below it are the flows that ended
		if active = most(t.lasted[0][from:], t.lasted[1][from:], 3); active > 0 {
			active += longFlow
		}
	} else {
		active = t.longest()
	}
	if active > 0 && active/1000 != t.active { // the flows that it cut are among those that waited
		t.active, t.waited = active/1000, [2][longestIdle + 1]uint32{}
	}
	return active, most(t.waited[0][:], t.waited[1][:], 5)
}

func (t *timeouts) longest() (active int64) {
	all := uint32(0)
	for s := range longest + 1 {
		all += t.lasted[0][s] + t.lasted[1][s]
	}
	few, one := max(3, uint32(math.Ceil(float64(all)/1000))), int64(0)
	for s := longest; s > 1 && active == 0; s-- {
		n := t.lasted[0][s] + t.lasted[1][s]
		if n > 0 && one == 0 {
			one = int64(s) * 1000
		}
		if n >= few {
			active = int64(s) * 1000
		}
	}
	if one > max(onTime, active*3/2) {
		active = one
	}
	return active
}

// most gives the time in ms that most of some records say, 0: too few say one, or they are too far apart. A router looks for old flows now and
// then, so a timeout of 15 seconds shows as 15 and 16: two together count.
func most(now, before []uint32, few uint32) (ms int64) {
	best, sum, last := uint32(0), uint32(0), uint32(0)
	for s := 1; s < len(now); s++ {
		n := now[s] + before[s]
		if sum += n; n+last > best {
			best, ms = n+last, int64(s)*1000
			if last > n/4 {
				ms -= 1000
			}
		}
		last = n
	}
	if best < few || best < sum/4 {
		return 0
	}
	return ms
}
