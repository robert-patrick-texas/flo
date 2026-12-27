package snmp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	inDiscards  = ".1.3.6.1.2.1.2.2.1.13"
	inErrors    = ".1.3.6.1.2.1.2.2.1.14"
	outDiscards = ".1.3.6.1.2.1.2.2.1.19"
	outErrors   = ".1.3.6.1.2.1.2.2.1.20"
	hcInOctets  = ".1.3.6.1.2.1.31.1.1.1.6"
	hcOutOctets = ".1.3.6.1.2.1.31.1.1.1.10"
	brokenAt    = ".1.3.6.1.2.1.31.1.1.1.19" // ifCounterDiscontinuityTime
)

// Count is what the counters of an interface say at one moment. A nil value is one that the router does not have.
type Count struct {
	Name, Descr string        // whom the index means now
	Up          time.Duration // the clock of the router
	brokenAt    uint64        // when its counters last began again

	inBytes, outBytes, inErrors, outErrors, inDrops, outDrops *uint64
}

// together is how many interfaces go into one question. The answer must fit into one packet of 1500 bytes: many routers send
// no larger one.
const together = 3

// Counters asks for the 64-bit byte counters of some interfaces, and for their errors and drops. An index that the router does
// not have is missing from the map. There is no way around by the 32-bit byte counters: they begin again every 34 seconds at 1 Gbit/s.
func Counters(ctx context.Context, r Router, indexes []uint32) (map[uint32]Count, error) {
	ctx, stop := limited(ctx)
	defer stop()
	s, err := connect(ctx, r)
	if err != nil {
		return nil, err
	}
	defer s.close()
	out := map[uint32]Count{}
	for len(indexes) > 0 {
		n := min(together, len(indexes))
		if err := s.count(indexes[:n], out); err != nil {
			return nil, err
		}
		indexes = indexes[n:]
	}
	return out, nil
}

func (s *session) count(indexes []uint32, out map[uint32]Count) error {
	oids := []string{upTime}
	of := func(column string, index uint32) string { return fmt.Sprintf("%s.%d", column, index) }
	for _, i := range indexes {
		for _, c := range []string{ifName, ifDescr, brokenAt, hcInOctets, hcOutOctets, inErrors, outErrors, inDiscards, outDiscards} {
			oids = append(oids, of(c, i))
		}
	}
	got, err := s.get(oids...)
	if err != nil {
		return err
	}
	ticks, ok := number(got[upTime])
	if !ok {
		return fmt.Errorf("%s does not say how long it has been up. Let the credential read the group system", s.router.Address)
	}
	for _, i := range indexes {
		value := func(column string) *uint64 {
			if n, ok := number(got[of(column, i)]); ok {
				return &n
			}
			return nil
		}
		c := Count{Name: text(got[of(ifName, i)]), Descr: text(got[of(ifDescr, i)]), Up: time.Duration(ticks) * tick,
			inBytes: value(hcInOctets), outBytes: value(hcOutOctets), inErrors: value(inErrors), outErrors: value(outErrors), inDrops: value(inDiscards), outDrops: value(outDiscards)}
		if c.Name == "" && c.Descr == "" {
			continue
		}
		if at := value(brokenAt); at != nil {
			c.brokenAt = *at
		}
		out[i] = c
	}
	return nil
}

// Is says whether the router calls the interface so.
func (c Count) Is(name string) bool {
	return strings.EqualFold(name, c.Name) || strings.EqualFold(name, c.Descr)
}

// After gives what an interface counted since before. There is nothing to give when its counters began again in between, or
// when another interface has its index now. A single counter that went down is not known: nobody can tell a restart from an overflow.
func (c Count) After(before Count) (model.InterfaceCounters, bool) {
	seconds := (c.Up - before.Up).Round(time.Second) / time.Second
	if seconds <= 0 || c.brokenAt != before.brokenAt || c.Name != before.Name || c.Descr != before.Descr {
		return model.InterfaceCounters{}, false
	}
	m := model.InterfaceCounters{Seconds: uint32(seconds), Source: "snmp",
		InBytes: grown(before.inBytes, c.inBytes), OutBytes: grown(before.outBytes, c.outBytes),
		InErrors: grown(before.inErrors, c.inErrors), OutErrors: grown(before.outErrors, c.outErrors),
		InDrops: grown(before.inDrops, c.inDrops), OutDrops: grown(before.outDrops, c.outDrops)}
	return m, m.InBytes != nil || m.OutBytes != nil
}

func grown(before, now *uint64) *uint64 {
	if before == nil || now == nil || *now < *before {
		return nil
	}
	return new(*now - *before)
}
