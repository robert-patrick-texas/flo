package chstore

import (
	"testing"
	"time"
)

// The limit that is reached first counts, whichever option it is. One that is 0 does not exist, and neither does one that no disk could keep.
func TestTheNearestLimit(t *testing.T) {
	t.Parallel()
	const gb = 1 << 30
	x := space{used: 600 * gb, all: 1000 * gb, records: 300 * gb, summaries: 50 * gb}
	for name, c := range map[string]struct {
		keep Keep
		want Limit
		over bool
	}{
		"as shipped":                {Keep{DiskPercent: 70}, Limit{diskPercent, 700 * gb, 600 * gb}, false},
		"too full":                  {Keep{DiskPercent: 50}, Limit{diskPercent, 500 * gb, 600 * gb}, true},
		"free space":                {Keep{DiskPercent: 95, DiskFree: 390 * gb}, Limit{diskFree, 610 * gb, 600 * gb}, false},
		"too little free space":     {Keep{DiskPercent: 95, DiskFree: 500 * gb}, Limit{diskFree, 500 * gb, 600 * gb}, true},
		"the size of flo":           {Keep{DiskPercent: 95, MaxSize: 340 * gb}, Limit{maxSize, 340 * gb, 350 * gb}, true},
		"all three, the percentage": {Keep{DiskPercent: 61, DiskFree: 300 * gb, MaxSize: 400 * gb}, Limit{diskPercent, 610 * gb, 600 * gb}, false},
		"all three, the free space": {Keep{DiskPercent: 70, DiskFree: 395 * gb, MaxSize: 400 * gb}, Limit{diskFree, 605 * gb, 600 * gb}, false},
		"all three, the size":       {Keep{DiskPercent: 70, DiskFree: 300 * gb, MaxSize: 351 * gb}, Limit{maxSize, 351 * gb, 350 * gb}, false},
		"two that are exceeded":     {Keep{DiskPercent: 59, DiskFree: 500 * gb, MaxSize: 340 * gb}, Limit{diskFree, 500 * gb, 600 * gb}, true},
		"more than the disk":        {Keep{DiskPercent: 70, DiskFree: 1000 * gb}, Limit{diskPercent, 700 * gb, 600 * gb}, false},
		"the demo":                  {Keep{DiskPercent: 61, Apart: 2}, Limit{diskPercent, 590 * gb, 600 * gb}, true},
		"the demo, free space":      {Keep{DiskPercent: 95, DiskFree: 390 * gb, Apart: 2}, Limit{diskFree, 590 * gb, 600 * gb}, true},
		"the demo, the size":        {Keep{DiskPercent: 95, MaxSize: 400 * gb, Apart: 2}, Limit{maxSize, 392 * gb, 350 * gb}, false},
	} {
		got := c.keep.nearest(x)
		if near := int64(got.Allows-c.want.Allows) < 200 && int64(c.want.Allows-got.Allows) < 200; got.By != c.want.By || !near || got.Counts != c.want.Counts || got.Over() != c.over {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

// What may go early, by the clock: 7 whole days of the summaries by minutes stay, and two months of those by the hour. Of the records the newest
// day stays, and what is still to come by the clock.
func TestWhatMayGo(t *testing.T) {
	t.Parallel()
	flow, minutes, hours, pairs := named("flow"), named("host_5m"), named("range_pair_1h"), named(HostPairs)
	days := []uint32{20261201, 20261218, 20261219, 20261225, 20261226}
	for name, c := range map[string]struct {
		table table
		have  []uint32
		at    time.Time
		want  int // how many of them, the oldest first
	}{
		"records":                              {flow, days, ten, 4},
		"records, before today has any":        {flow, days[:4], ten, 3},
		"records, one day":                     {flow, days[4:], ten, 0},
		"records, no router sends any more":    {flow, days, ten.AddDate(0, 0, 9), 4},
		"records of a clock that was ahead":    {flow, append(days, 20271226), ten, 4},
		"records, the clock is a year behind":  {flow, days, ten.AddDate(-1, 0, 0), 0},
		"records, behind, and flows go on":     {flow, append([]uint32{20251226}, days...), ten.AddDate(-1, 0, 0), 0},
		"pairs":                                {pairs, days, ten, 3},
		"pairs, one day":                       {pairs, days[4:], ten, 0},
		"pairs, no router sends any more":      {pairs, days, ten.AddDate(0, 0, 9), 3},
		"pairs of a clock that was ahead":      {pairs, append(days, 20271226), ten, 3},
		"pairs, the clock is a year behind":    {pairs, days, ten.AddDate(-1, 0, 0), 0},
		"minutes":                              {minutes, days, ten, 2},
		"minutes, just before midnight":        {minutes, days, time.Date(2026, 12, 26, 23, 59, 59, 0, time.UTC), 2},
		"minutes, just after midnight":         {minutes, days, time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC), 3},
		"minutes, the clock is a year behind":  {minutes, days, ten.AddDate(-1, 0, 0), 0},
		"hours":                                {hours, []uint32{202609, 202610, 202611, 202612}, ten, 2},
		"hours, on the first of a month":       {hours, []uint32{202610, 202611, 202612}, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), 1},
		"hours, over the end of a year":        {hours, []uint32{202511, 202512, 202601}, time.Date(2026, 1, 31, 23, 0, 0, 0, time.UTC), 1},
		"hours, in a zone where it is January": {hours, []uint32{202510, 202511, 202512}, time.Date(2026, 1, 1, 1, 0, 0, 0, time.FixedZone("", 7200)), 1},
	} {
		list := map[uint32]uint64{}
		for _, p := range c.have {
			list[p] = 1
		}
		got := c.table.mayGo(list, c.at)
		if len(got) != c.want || len(got) > 0 && got[0] != c.have[0] {
			t.Errorf("%s: %v may go, want the first %d of %v", name, got, c.want, c.have)
		}
	}
}
