package exporter

import "github.com/robert-patrick-texas/flo/internal/model"

type coverageKey struct {
	minute    int64
	site      uint32
	direction model.Direction
}

// cover works out the coverage of each site for the minutes of a round, and sends what differs from before.
func (g *Group) cover(t *round) {
	for _, m := range t.window {
		for _, row := range model.SiteCoverage(m*60, t.plan.sites, t.rows[m], t.from[m]) {
			k := coverageKey{m, row.Site, row.Direction}
			if old, had := g.coverage[k]; had && old == row {
				continue
			}
			g.coverage[k] = row
			t.health.Coverage = append(t.health.Coverage, row)
		}
	}
	for k := range g.coverage {
		if k.minute < t.minute-kept {
			delete(g.coverage, k)
		}
	}
}
