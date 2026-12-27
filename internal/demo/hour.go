package demo

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/robert-patrick-texas/flo/internal/flogen"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// hour is the traffic of one hour of the story, in the order in which it arrives. Its last records come in the next hour.
type hour struct {
	from  time.Time
	flows []model.Flow
	lost  []lost
}

// lost is a record that a router sent and that never came.
type lost struct {
	router   uint32
	received int64
}

// play makes an hour. Each record goes the way that flod gives it (package enrich), so a change of the definitions counts for what
// comes after it. Only who started a conversation comes from the plan: flod needs to see its begin for that, and hours are made
// side by side.
func (s *story) play(ctx context.Context, c *crew, from time.Time) (*hour, error) {
	r := &flogen.Run{Scenario: s.hour(from)}
	if err := r.Prepare(); err != nil {
		return nil, err
	}
	h, leaveOut := &hour{from: from}, spare(r.Network.Settings, s.hasNew(from))
	trouble, passed := s.trouble(c.names), 0
	r.OnFlow = func(plan *model.Flow) error {
		plan.Router = c.routers[plan.Router]
		if blocked(plan) || leaveOut(plan) || c.names[plan.Router] == "" {
			return nil
		}
		var f model.Flow
		c.enricher.Enrich(&plan.Record, &f)
		f.Initiator = plan.Initiator
		what := trouble(f.Router, f.Received)
		if what == losing {
			passed++
		}
		switch {
		case what == silent:
		case what == losing && passed%losesOneIn == 0:
			h.lost = append(h.lost, lost{f.Router, f.Received})
		default:
			h.flows = append(h.flows, f)
		}
		return nil
	}
	if _, err := r.Play(ctx); err != nil {
		return nil, err
	}
	slices.SortStableFunc(h.flows, func(a, b model.Flow) int { return cmp.Compare(a.Received, b.Received) })
	return h, nil
}

// blocked says that the firewall stops a flow, so nobody outside sees it: what goes to the first address on the threat list.
func blocked(f *model.Flow) bool {
	return f.Mark == model.Outside && f.DstFacts.Class&model.ClassThreat != 0 && f.Dst == blockedAddress
}

// The client port of a conversation that the story names, and what the firewall makes of it. Package flogen gives its first port to these. At
// random it takes one of 16,384.
const storyPort, storyPortOutside = 49152, 49165

func ofStory(f *model.Flow) bool {
	for _, port := range []uint16{f.SrcPort, f.DstPort} {
		if port == storyPort || port == storyPortOutside {
			return true
		}
	}
	return false
}

// spare says which flows that package flogen makes at random to leave out, for all routers. The story stays.
//
//   - All with the new server and with the threat range. Else hundreds of hosts have asked the place that is new, and nobody finds the one
//     host at S08 whose calls the firewall stops.
//   - Nine of ten backups. They are large, and people see little else beside them. Those of a site with a tunnel stay: its routers see them a
//     second time, packed.
func spare(planned *model.Settings, hasNew bool) func(*model.Flow) bool {
	backup, tunnel := uint16(0), map[uint32]bool{}
	for _, x := range planned.Categories {
		if x.Slug == "backup" {
			backup = x.ID
		}
	}
	for _, x := range planned.Sites {
		tunnel[x.ID] = x.Code[0] == 'S' && x.Code[len(x.Code)-1] == '2'
	}
	return func(f *model.Flow) bool {
		switch asksNew := f.Src == newAddress || f.Dst == newAddress; {
		case asksNew && !hasNew:
			return true
		case ofStory(f):
			return false
		case asksNew || (f.SrcFacts.Class|f.DstFacts.Class)&model.ClassThreat != 0:
			return true
		case f.Category != backup || tunnel[f.SrcFacts.Site] || tunnel[f.DstFacts.Site]:
			return false
		}
		return (uint32(max(f.SrcPort, f.DstPort))*2654435761)>>16%10 != 0 // the client's port is the higher one, and the same in both directions
	}
}

// between gives the flows that arrive in a time, in ms.
func (h *hour) between(from, to int64) []model.Flow {
	at := func(ms int64) int {
		i, _ := slices.BinarySearchFunc(h.flows, ms, func(f model.Flow, ms int64) int { return cmp.Compare(f.Received, ms) })
		return i
	}
	return h.flows[at(from):at(to)]
}
