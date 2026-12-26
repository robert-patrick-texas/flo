package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// host measures the server between two calls.
type host struct{ busy, all uint64 }

// measure fills in the processor and the memory. What cannot be read stays 0.
func (h *host) measure(m *model.CollectorMinute) {
	if busy, all, ok := processor(); ok {
		if all > h.all && h.all > 0 {
			m.CPUPercent = float32(100 * float64(busy-h.busy) / float64(all-h.all))
		}
		h.busy, h.all = busy, all
	}
	total, free := memoryOf("MemTotal:"), memoryOf("MemAvailable:")
	m.MemoryAll, m.MemoryUsed = total, total-min(free, total)
}

// processor reads the time of all cores since the start of the host.
func processor() (busy, all uint64, ok bool) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, false
	}
	line, _, _ := strings.Cut(string(data), "\n")
	fields := strings.Fields(line)
	if len(fields) < 9 || fields[0] != "cpu" {
		return 0, 0, false
	}
	for i, f := range fields[1:9] { // the times of guests stand in the first two already
		var n uint64
		_, _ = fmt.Sscan(f, &n)
		all += n
		if i != 3 && i != 4 { // idle, and waiting for a disk
			busy += n
		}
	}
	return busy, all, true
}

func memoryOf(name string) uint64 {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer f.Close()
	for s := bufio.NewScanner(f); s.Scan(); {
		if rest, ok := strings.CutPrefix(s.Text(), name); ok {
			var kb uint64
			_, _ = fmt.Sscan(rest, &kb)
			return kb << 10
		}
	}
	return 0
}
