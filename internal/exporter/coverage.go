package exporter

import (
	"math"

	"github.com/robert-patrick-texas/flo/internal/model"
)

type coverageKey struct {
	minute    int64
	site      uint32
	direction model.Direction
}

// share is the mean of the coverage of some routers.
type share struct {
	expected, reporting uint16
	sum                 float64
}

func (s *share) add(rows []model.RouterMinute) {
	s.expected++
	for i := range rows {
		if rows[i].Reporting {
			s.reporting++
			break
		}
	}
	s.sum += model.RouterCoverage(rows)
}

// row turns it into a row. A share that is nearly 1 stays below it: one lost record in a billion is a loss too.
func (s share) row(k coverageKey) model.CoverageMinute {
	c := model.CoverageMinute{Time: k.minute * 60, Site: k.site, Direction: k.direction, Expected: s.expected, Reporting: s.reporting}
	if s.expected > 0 {
		mean := s.sum / float64(s.expected)
		c.Share = float32(mean)
		if c.Share >= 1 && mean < 1 {
			c.Share = math.Nextafter32(1, 0)
		}
	}
	return c
}

// cover works out the coverage of each site for the minutes of a round (model.CoverageMinute has the rules), and sends
// what differs from before.
func (g *Group) cover(t *round) {
	kinds := map[uint32]model.SiteKind{}
	for _, s := range t.plan.sites {
		kinds[s.ID] = s.Kind
	}
	for _, m := range t.window {
		out, in := map[uint32]share{}, share{}
		for rows := t.rows[m]; len(rows) > 0; {
			n := 1
			for n < len(rows) && rows[n].Router == rows[0].Router {
				n++
			}
			if site := rows[0].Site; t.plan.counting(rows[0].Router, m) {
				s := out[site]
				s.add(rows[:n])
				out[site] = s
				if k := kinds[site]; k == model.DataCenter || k == model.Gateway {
					in.add(rows[:n])
				}
			}
			rows = rows[n:]
		}
		for _, s := range t.plan.sites {
			if s.ID < model.FirstNumber {
				continue
			}
			g.covered(t, coverageKey{m, s.ID, model.In}, in)
			if o := out[s.ID]; o.expected > 0 || t.from[m][s.ID] {
				g.covered(t, coverageKey{m, s.ID, model.Out}, o)
			}
		}
	}
	for k := range g.coverage {
		if k.minute < t.minute-kept {
			delete(g.coverage, k)
		}
	}
}

func (g *Group) covered(t *round, k coverageKey, s share) {
	row := s.row(k)
	if old, had := g.coverage[k]; had && old == row {
		return
	}
	g.coverage[k] = row
	t.health.Coverage = append(t.health.Coverage, row)
}
