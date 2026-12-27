package capacity

import (
	"context"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// nothingYet is the coverage of a period that has not begun, or began a moment ago.
var nothingYet = apitypes.Coverage{Status: apitypes.CoverageStatusNone, Silent: []apitypes.Silence{}, Notes: []string{"No full step of this period is over yet, so no amount of it is known."}}

// coverage says how complete the figures of one circuit are. gaps says when no collector ran.
func (m *measured) coverage(from time.Time, zone *time.Location, gaps []string) apitypes.Coverage {
	c := apitypes.Coverage{Status: apitypes.CoverageStatusNone, Silent: []apitypes.Silence{}, Notes: []string{}}
	switch {
	case m.circuit.Interface == 0:
		c.Notes = append(c.Notes, "Nobody has said on which interface this circuit ends.")
		return c
	case m.known() == 0:
		c.Notes = append(c.Notes, "Neither counters nor flows are known of this interface in this period.")
		c.Notes = append(c.Notes, gaps...)
		return c
	}
	c.Status, c.Share = apitypes.CoverageStatusIncomplete, &m.share
	if m.seen.Lost > 0 {
		c.Lost = m.seen.Lost / (m.seen.Lost + m.seen.Records)
	}
	if m.share == 1 && c.Lost == 0 {
		c.Status, gaps = apitypes.CoverageStatusComplete, nil
	}
	c.Notes = append(c.Notes, gaps...)
	if m.since.After(from) {
		c.Notes = append(c.Notes, "The flows of each minute are kept only since "+m.since.In(zone).Format("January 2, 15:04")+".")
	}
	return c
}

// cover puts together how complete the measured circuits of a report are.
func (s *Service) cover(ctx context.Context, v model.Viewer, r *report) error {
	if !r.info.From.Before(r.info.To) {
		r.info.Coverage = nothingYet
		return nil
	}
	var routers []uint32
	share, lost, records := 0.0, 0.0, 0.0
	counted := map[string]int{} // circuits by what is special about them
	for _, m := range r.measured {
		c := m.coverage(r.info.From, s.Questions.Zone(), r.gaps)
		counted[string(c.Status)]++
		share += model.OrZero(c.Share)
		if m.known() == 0 {
			continue
		}
		if u := m.way; u[model.In].percentile95(always) == nil && u[model.Out].percentile95(always) == nil {
			counted["no mean"]++
		}
		if m.counters {
			continue
		}
		counted["flows"]++
		x := s.Questions.Interface(m.circuit.Interface)
		if x == nil || slices.Contains(routers, x.Router) {
			continue
		}
		routers = append(routers, x.Router)
		lost, records = lost+m.seen.Lost, records+m.seen.Records
	}
	c := &r.info.Coverage
	silent, err := s.Questions.CapacitySilences(ctx, v, routers, r.info.From, r.info.To)
	if err != nil {
		return err
	}
	*c = apitypes.Coverage{Status: apitypes.CoverageStatusIncomplete, Silent: append([]apitypes.Silence{}, silent...), Notes: r.remarks(counted)}
	if lost > 0 {
		c.Lost = lost / (lost + records)
	}
	switch n := len(r.measured); {
	case counted[string(apitypes.CoverageStatusNone)] == n: // of no circuit at all, too
		c.Status = apitypes.CoverageStatusNone
	case counted[string(apitypes.CoverageStatusComplete)] == n:
		c.Status = apitypes.CoverageStatusComplete
	}
	if n := len(r.measured); n > 0 {
		c.Share = new(share / float64(n))
		known := int64(*c.Share * r.info.To.Sub(r.info.From).Seconds())
		r.info.SecondsIn, r.info.SecondsOut = known, known
	}
	return nil
}

// remarks says in words what is special about the circuits, after what the report has noted already.
func (r *report) remarks(counted map[string]int) []string {
	notes := append([]string{}, r.notes...)
	note := func(what, one, many string) {
		switch n := counted[what]; n {
		case 0:
		case 1:
			notes = append(notes, "1 circuit "+one)
		default:
			notes = append(notes, format.Plural(n, "circuit")+" "+many)
		}
	}
	if counted[string(apitypes.CoverageStatusComplete)] < len(r.measured) {
		notes = append(notes, r.gaps...)
	}
	if r.dark {
		return notes
	}
	note(string(apitypes.CoverageStatusNone), "was not measured. Look at its interface, and at Data quality.", "were not measured. Look at their interfaces, and at Data quality.")
	note("flows", "is measured by its flows. Its counters are not known, or only for a part of this period. The line carries a little more.", "are measured by their flows. Their counters are not known, or only for a part of this period. The lines carry a little more.")
	if n := counted["no mean"]; n > 0 && n+counted[string(apitypes.CoverageStatusNone)] == len(r.measured) {
		notes = append(notes, "The 95th percentile goes by means of 15 minutes, from one quarter of an hour to the next, and needs 10 known minutes of one. This period has none.")
	}
	return notes
}
