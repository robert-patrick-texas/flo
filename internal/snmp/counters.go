package snmp

import (
	"context"
	"errors"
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
	At          time.Time     // when the answer came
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
	ctx, stop := r.limited(ctx)
	defer stop()
	s, err := connect(ctx, r)
	if err != nil {
		return nil, err
	}
	defer s.close()
	out, most := map[uint32]Count{}, together
	for len(indexes) > 0 {
		n := min(most, len(indexes))
		switch err := s.count(indexes[:n], out); {
		case errors.Is(err, errTooBig) && n > 1:
			most = 1
		case err != nil:
			return nil, err
		default:
			indexes = indexes[n:]
		}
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
	at := time.Now()
	up, err := s.since(got)
	if err != nil {
		return err
	}
	for _, i := range indexes {
		value := func(column string) *uint64 {
			if n, ok := number(got[of(column, i)]); ok {
				return &n
			}
			return nil
		}
		c := Count{At: at, Name: text(got[of(ifName, i)], maxName), Descr: text(got[of(ifDescr, i)], maxName), Up: up,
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

// slack is how much the clock of a router may differ from that of flo over a time: the way of the answers, and a clock that runs wrong.
func slack(passed time.Duration) time.Duration { return 10*time.Second + passed/50 }

// After gives what an interface counted since before, when passed went by on the clock of flo. There is nothing to give when its
// counters began again in between, or when another interface has its index now. The clock of the router then went on by another
// time: it restarted, or another router answers. A single counter that went down is not known: nobody can tell a restart from an
// overflow.
func (c Count) After(before Count, passed time.Duration) (model.InterfaceCounters, bool) {
	went := c.Up - before.Up
	seconds := went.Round(time.Second) / time.Second
	if seconds <= 0 || (went-passed).Abs() > slack(passed) || c.brokenAt != before.brokenAt || c.Name != before.Name || c.Descr != before.Descr {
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
