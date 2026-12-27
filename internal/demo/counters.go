package demo

import (
	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	counterStep = 5 * 60_000 // ms, as vakr and SNMP count
	framing     = 18         // bytes of each packet on the line that no flow has
)

// counters gives what each interface counted in the steps that end in a time: what its flows say, and the framing around each
// packet. So the page of an interface can hold the flows against it.
func (w *writer) counters(parts []*hour, from, to int64) (out []model.InterfaceCounters) {
	type port struct{ router, index uint32 }
	type sums struct{ in, out uint64 }
	for step := (from/counterStep + 1) * counterStep; step <= to; step += counterStep {
		all := map[port]*sums{}
		at := func(router, index uint32) *sums {
			p := port{router, index}
			if all[p] == nil {
				all[p] = new(sums)
			}
			return all[p]
		}
		for _, h := range parts {
			for _, f := range h.between(step-counterStep, step) {
				bytes := f.Bytes + framing*f.Packets
				at(f.Router, f.InIf).in += bytes
				at(f.Router, f.OutIf).out += bytes
			}
		}
		for p, s := range all {
			if p.index != 0 {
				out = append(out, model.InterfaceCounters{Time: (step - counterStep) / 1000, Router: p.router, Index: p.index, Seconds: counterStep / 1000, InBytes: &s.in, OutBytes: &s.out, Source: "snmp"})
			}
		}
	}
	return out
}
