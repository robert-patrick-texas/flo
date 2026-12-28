package exporter

import (
	"hash/maphash"
	"net/netip"

	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	longFlow  = 30_000      // ms: no active timeout in use is shorter
	longKept  = 20 * minute // a flow goes on with a record each active timeout
	mostLong  = 1 << 17     // as for copies: some 15 MB for the busiest router
	sureTotal = 16          // records in a row
	sureSame  = 16          // records that name the start of the one before, more than those with a new one
)

// longRecord is the last record of a flow that can go on. Times are ms after the start of the router, or absolute when nobody knows it.
type longRecord struct {
	start, end     int64
	bytes, packets uint64
}

// goesOn holds a record of a long flow against the one before. Two kinds of router name the start of the whole flow in each record:
//
//   - The amounts are those since the last record, as the standard allows it. The record then begins where the one before ended, and else
//     its bytes would stand in minutes that are over. This is the one place where flo corrects what a router says of a flow.
//   - The amounts are those of the whole flow, against the standard. Then they only grow, in proportion to the time. Nothing of them can
//     be counted: lackTotals.
func (r *Router) goesOn(d *domain, rec *model.Record, boot, at int64) {
	if rec.Start == 0 || rec.End-rec.Start < longFlow {
		return
	}
	h := maphash.Comparable(r.copies.seed, struct {
		src, dst         netip.Addr
		srcPort, dstPort uint16
		protocol, dscp   uint8
		leaving          bool
		domain, vrf      uint32
		in, out          uint32
	}{rec.Src, rec.Dst, rec.SrcPort, rec.DstPort, rec.Protocol, rec.DSCP, rec.Leaving, d.ID, rec.VRF, rec.InIf, rec.OutIf})
	now := longRecord{rec.Start - boot, rec.End - boot, rec.Bytes, rec.Packets}
	was, is := r.long.get(h)
	r.long.put(h, now, at)
	switch active := d.Timeouts[0]; {
	case !is:
		// flod started a moment ago, or did not know the router yet. From such a router the record has what came since the active timeout.
		if d.Same >= sureSame && active > 0 {
			rec.Before = max(0, now.end-now.start-active)
		}
		return
	case now.end <= was.end:
		return
	case max(now.start-was.start, was.start-now.start) > 1000: // a new start, as in the usual record
		d.Grown, d.Same = 0, max(d.Same-1, 0)
		return
	}
	if d.Same = min(d.Same+1, 4*sureSame); d.Same == sureSame { // until now its long transfers looked like a long active timeout
		d.times, d.Timeouts = timeouts{}, [2]int64{}
	}
	rec.Before = was.end - now.start
	if now.bytes < was.bytes || now.packets < was.packets {
		d.Grown = 0
		return
	}
	// By chance the amount of a record is larger than the one before too, but not in proportion to the whole time of the flow.
	lasted, more := float64(was.end-was.start), float64(now.end-was.end)
	if lasted <= 10*more && float64(now.bytes)*lasted >= float64(was.bytes)*(lasted+more/2) {
		d.Grown++
	}
	if d.Grown >= sureTotal {
		for _, c := range d.Minutes { // it did so before, too
			c.Totals = true
		}
	}
}
