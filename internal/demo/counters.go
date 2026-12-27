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

// counters gives what each interface counted in the steps whose last records arrived in a time: the flows that passed in them, and the
// framing around each packet. So the page of an interface can hold the flows against it. An interface that nobody used counted 0. A
// router counts on while its records are missing.
func (w *writer) counters(parts []*hour, from, to int64) (out []model.InterfaceCounters) {
	type key struct {
		at            int64
		router, index uint32
	}
	type sums struct{ in, out uint64 }
	first, end := max(w.state.Begin.UnixMilli(), (from-settling)/counterStep*counterStep), (to-settling)/counterStep*counterStep
	all := map[key]*sums{}
	at := func(time int64, router, index uint32) *sums {
		k := key{time, router, index}
		if all[k] == nil {
			all[k] = new(sums)
		}
		return all[k]
	}
	for _, x := range w.crew.settings.Interfaces {
		for step := first; step < end && w.crew.names[x.Router] != "" && len(x.Indexes) > 0; step += counterStep {
			at(step, x.Router, x.Indexes[len(x.Indexes)-1].Index)
		}
	}
	for _, h := range parts {
		for _, f := range slices.Concat(h.between(first, end+settling), h.missed) {
			begin, last := f.Span()
			spread.Over(begin, last, model.Amount{Bytes: f.Bytes, Packets: f.Packets}, counterStep, func(step int64, part model.Amount) {
				if first <= step && step < end {
					bytes := part.Bytes + framing*part.Packets
					at(step, f.Router, f.InIf).in += bytes
					at(step, f.Router, f.OutIf).out += bytes
				}
			})
		}
	}
	for k, s := range all {
		if k.index != 0 {
			out = append(out, model.InterfaceCounters{Time: k.at / 1000, Router: k.router, Index: k.index, Seconds: counterStep / 1000, InBytes: &s.in, OutBytes: &s.out, Source: "snmp"})
		}
	}
	return out
}
