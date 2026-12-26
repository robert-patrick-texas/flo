package model

import (
	"sync/atomic"
	"time"
)

// Clock tells the time of the flows. For waiting and for limits use the package time, with
// testing/synctest in tests.
type Clock interface{ Now() time.Time }

// SystemClock is the clock of a real server.
type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now() }

// TestClock says what it was last told. The zero value is 1970.
type TestClock struct{ ms atomic.Int64 }

func (c *TestClock) Now() time.Time      { return time.UnixMilli(c.ms.Load()).UTC() }
func (c *TestClock) Set(t time.Time)     { c.ms.Store(t.UnixMilli()) }
func (c *TestClock) Add(d time.Duration) { c.ms.Add(d.Milliseconds()) }

// TrafficClock takes the newest export time that it has seen as now, so that a made-up day can be sent
// in minutes. The option collector.clock = "traffic" turns it on. flo doctor calls that a fault: on a
// real server one router with a wrong clock would move the time of all of them.
//
// So a scenario with this clock has only clocks that are right or behind. One with a clock that is ahead runs with
// the system clock. The clock stops with the last packet: a run ends with one packet that holds only a template, sent
// 4 minutes later, or the health of the last minutes is never written.
type TrafficClock struct{ TestClock }

// See moves the clock forward to an export time. It never moves back.
func (c *TrafficClock) See(exportedMs int64) {
	for {
		now := c.ms.Load()
		if exportedMs <= now || c.ms.CompareAndSwap(now, exportedMs) {
			return
		}
	}
}
