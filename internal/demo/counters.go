package demo

import (
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/spread"
)

const (
	counterStep = spread.Five // ms, as vakr and SNMP count
	framing     = 18          // bytes of each packet on the line that no flow has
)

// counters gives what each interface with a circuit counted in the steps whose last records arrived in a time: the flows that passed in
// them, and the framing around each packet. So its page can hold the flows against it. flo reads no other counters of a real router
// either. An interface that nobody used counted 0. A router counts on while its records are missing.
func (w *writer) counters(parts []*hour, from, to int64) (out []model.InterfaceCounters) {
	type key struct {
		at            int64
		router, index uint32
	}
	type sums struct{ in, out uint64 }
	first, end := max(w.state.Begin.UnixMilli(), (from-settling)/counterStep*counterStep), (to-settling)/counterStep*counterStep
	all := map[key]*sums{}
	lines := map[uint32]bool{}
	for _, c := range w.crew.settings.Circuits {
		lines[c.Interface] = true
	}
	for _, x := range w.crew.settings.Interfaces {
		for step := first; step < end && lines[x.ID] && w.crew.names[x.Router] != "" && len(x.Indexes) > 0; step += counterStep {
			all[key{step, x.Router, x.Indexes[len(x.Indexes)-1].Index}] = new(sums)
		}
	}
	for _, h := range parts {
		for _, f := range slices.Concat(h.between(first, end+settling), h.missed) {
			begin, last := f.Span()
			spread.Over(begin, last, model.Amount{Bytes: f.Bytes, Packets: f.Packets}, counterStep, func(step int64, part model.Amount) {
				if first <= step && step < end {
					bytes := part.Bytes + framing*part.Packets
					if s := all[key{step, f.Router, f.InIf}]; s != nil {
						s.in += bytes
					}
					if s := all[key{step, f.Router, f.OutIf}]; s != nil {
						s.out += bytes
					}
				}
			})
		}
	}
	for k, s := range all {
		out = append(out, model.InterfaceCounters{Time: k.at / 1000, Router: k.router, Index: k.index, Seconds: counterStep / 1000, InBytes: &s.in, OutBytes: &s.out, Source: "snmp"})
	}
	return out
}
