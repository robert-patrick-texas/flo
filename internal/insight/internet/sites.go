package internet

import (
	"slices"
	"strconv"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// chosen says whether a field site fits every part of a selection. only() let through nothing but these fields.
func chosen(s *model.Site, terms []model.Term) bool {
	for _, t := range terms {
		_, f, _ := model.FindField(t.Field)
		value := map[string]string{"site": strconv.Itoa(int(s.ID)), "region": strconv.Itoa(int(s.Region)), "site_kind": s.Kind.String()}[f.Name]
		if slices.Contains(t.Values, value) == (t.Op == apitypes.TermOpNot) {
			return false
		}
	}
	return true
}

// ownLine is what the settings say of a line to the Internet at the site itself.
type ownLine uint8

const (
	noLine     ownLine = iota
	backupLine         // for when the WAN fails, such as a tunnel to another site
	someLine           // no circuit says what it is for
	mainLine
)

// lines gives the line of each site. The one that says the most about its use wins.
func lines(now *model.Settings) map[uint32]ownLine {
	site, kind := sitesOfRouters(now), map[uint32]ownLine{}
	for _, c := range now.Circuits {
		switch {
		case !c.Internet:
		case c.Backup:
			kind[c.Interface] = backupLine
		default:
			kind[c.Interface] = mainLine
		}
	}
	out := map[uint32]ownLine{}
	for i := range now.Interfaces {
		x := &now.Interfaces[i]
		line := kind[x.ID]
		if line == noLine && x.Role == model.RoleFirewall {
			line = someLine
		}
		out[site[x.Router]] = max(out[site[x.Router]], line)
	}
	return out
}

// rates adds up the main circuits of each site to the WAN, by direction. 0: not known, also when the rate of one of them is not.
func rates(now *model.Settings) map[uint32][3]uint64 {
	site, router := sitesOfRouters(now), map[uint32]uint32{}
	for i := range now.Interfaces {
		router[now.Interfaces[i].ID] = now.Interfaces[i].Router
	}
	out, missing := map[uint32][3]uint64{}, map[uint32][3]bool{}
	for _, c := range now.Circuits {
		at := site[router[c.Interface]]
		if at == 0 || c.Backup || c.Internet {
			continue
		}
		r, m := out[at], missing[at]
		for d, rate := range map[model.Direction]uint64{model.In: c.RateIn, model.Out: c.RateOut} {
			m[d] = m[d] || rate == 0
			if r[d] += rate; m[d] {
				r[d] = 0
			}
		}
		out[at], missing[at] = r, m
	}
	return out
}

func sitesOfRouters(now *model.Settings) map[uint32]uint32 {
	out := map[uint32]uint32{}
	for _, r := range now.Routers {
		if !r.Retired {
			out[r.ID] = r.Site
		}
	}
	return out
}
