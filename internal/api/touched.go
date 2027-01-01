package api

import (
	"context"
	"net/netip"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/ranges"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// maxFresh is how many new ranges a dry run looks up by address.
const maxFresh = 300

// change is what a dry run would do to ranges: those that get other facts, by their numbers, and new ones, whose flows carry
// the number of the range around them.
type change struct {
	numbers []uint32
	fresh   []freshRange
}

type freshRange struct {
	prefix netip.Prefix
	around uint32
}

func changeOf(p *settings.Preview) (out change) {
	was := map[netip.Prefix]*model.Range{}
	for i := range p.Before.Ranges {
		if r := &p.Before.Ranges[i]; r.Ended == nil {
			was[r.Prefix] = r
		}
	}
	before := ranges.TableOf(p.Before)
	still := map[netip.Prefix]bool{}
	for i := range p.After.Ranges {
		r := &p.After.Ranges[i]
		if r.Ended != nil {
			continue
		}
		still[r.Prefix] = true
		old := was[r.Prefix]
		switch {
		case old == nil:
			around := before.Find(r.Prefix.Addr()).Range
			for bits := r.Prefix.Bits() - 1; bits > 0; bits-- { // the first address can lie in a smaller range
				if x := was[netip.PrefixFrom(r.Prefix.Addr(), bits).Masked()]; x != nil {
					around = x.Number
					break
				}
			}
			out.fresh = append(out.fresh, freshRange{r.Prefix, around})
		case old.Site != r.Site || old.Scope != r.Scope || old.Class != r.Class || old.Organization != r.Organization || old.Label != r.Label:
			out.numbers = append(out.numbers, r.Number)
		}
	}
	for prefix, r := range was {
		if !still[prefix] {
			out.numbers = append(out.numbers, r.Number)
		}
	}
	return out
}

// touched gives the counted traffic of the past day whose ranges a change touches, in bytes and as a share of all. nil: it is
// not known, because the change is not about ranges, or the flow database does not say.
func (s *Server) touched(ctx context.Context, v model.Viewer, p *settings.Preview) (bytes, part *float64) {
	c := changeOf(p)
	if len(c.numbers)+len(c.fresh) == 0 {
		return nil, nil
	}
	if len(c.fresh) > maxFresh {
		p.Warnings = append(p.Warnings, "flo cannot say how much traffic it touches: the change adds too many ranges.")
		return nil, nil
	}
	unknown := func() (*float64, *float64) {
		p.Warnings = append(p.Warnings, "How much traffic it touches is not known now.")
		return nil, nil
	}
	if !s.figures.ready(ctx) {
		return unknown()
	}
	a := &query.Args{}
	numbers := a.Numbers(c.numbers)
	side := func(range_, addr string) string {
		any := []string{range_ + " IN " + numbers}
		for _, f := range c.fresh {
			low, high := f.prefix.Addr().As16(), ranges.Last(f.prefix).As16()
			any = append(any, "("+range_+" = "+a.Number(int64(f.around))+" AND "+addr+" BETWEEN toIPv6("+a.Text(netip.AddrFrom16(low).String())+") AND toIPv6("+a.Text(netip.AddrFrom16(high).String())+"))")
		}
		return "(" + strings.Join(any, " OR ") + ")"
	}
	from := model.Settled(s.Now()).Add(-day).Truncate(5 * time.Minute)
	table, only := "range_pair_5m", ""
	if len(c.fresh) > 0 { // only the records have addresses
		table, only = "flow", " AND mark = 1"
	}
	whole, err := s.wholeFrom(ctx, table)
	if err != nil {
		s.figures.failed(err)
	}
	if err != nil || from.Before(whole) {
		return unknown()
	}
	rows, err := query.Rows[struct{ Part, Total float64 }](ctx, s.Questions, v, "SELECT sumIf(bytes, "+side("src_range", "src_addr")+" OR "+side("dst_range", "dst_addr")+") AS Part, sum(bytes) AS Total FROM "+table+" WHERE time >= "+a.Moment(from)+only, a)
	var measured map[uint32]bool
	if err == nil {
		measured, err = s.measuredSites(ctx, v, from)
	}
	if err != nil {
		s.figures.failed(err)
	}
	if err != nil || len(rows) != 1 || len(measured) == 0 {
		return unknown()
	}
	return &rows[0].Part, share(&rows[0].Part, rows[0].Total)
}
