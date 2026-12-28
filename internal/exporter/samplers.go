package exporter

import "fmt"

const (
	fromFlows   = "flows"     // the key of the rate that flow records name
	samplerKept = 60 * minute // that a rate holds at least after it was said last
	samplerOnce = day * minute
	maxSamplers = maxNames
	longPause   = 10 * minute // without a packet: it does not count against a rate
)

// sampler is a rate that a router said, for one interface and one number of a sampler.
type sampler struct {
	ID    uint64 `json:"id"` // 0: the router named none, so it is the rate of all
	Rate  uint32 `json:"rate"`
	Last  int64  `json:"last"`  // when it was said last, in ms
	Every int64  `json:"every"` // ms between the last two times. 0: it was said once
}

// kept is how long it holds without being said again. A router repeats its option data, each in its own time. Too short
// a time would call sampled traffic complete. What was said once only holds for a day.
func (s sampler) kept() int64 {
	if s.Every == 0 {
		return samplerOnce
	}
	return max(samplerKept, 3*s.Every)
}

func samplerKey(iface uint32, id uint64) string { return fmt.Sprintf("%d/%d", iface, id) }

// sampled takes in what a router says about sampling. It says whether that is news. Of the flow records the highest rate
// holds, because each of them speaks for itself only.
func (d *domain) sampled(key string, id uint64, rate uint32, at int64) bool {
	s, had := d.Samplers[key]
	switch {
	case had && key == fromFlows && rate < s.Rate:
		return false
	case !had && len(d.Samplers) >= maxSamplers:
		return false
	case !had && d.Samplers == nil:
		d.Samplers = map[string]sampler{}
	}
	news := !had || s.Rate != rate
	if had && at > s.Last {
		s.Every = at - s.Last
	}
	s.ID, s.Rate, s.Last = id, rate, max(at, s.Last)
	d.Samplers[key] = s
	return news
}

// expire forgets the rates that the router no longer says, measured by its own packets: a silence says nothing.
func (d *domain) expire() (gone bool) {
	for k, s := range d.Samplers {
		if d.Last-s.Last > s.kept() {
			delete(d.Samplers, k)
			gone = true
		}
	}
	return gone
}

// quiet moves the times of the rates over a silence.
func (d *domain) quiet(idle int64) {
	if idle <= longPause {
		return
	}
	for k, s := range d.Samplers {
		s.Last += idle
		d.Samplers[k] = s
	}
}

// rated gives the samplers whose rate the router told, in any domain. Number 0 stands for all of them.
func (r *Router) rated() map[uint64]bool {
	out := map[uint64]bool{}
	for _, d := range r.domains {
		for key, s := range d.Samplers {
			if key != fromFlows {
				out[s.ID] = true
			}
		}
	}
	return out
}

// highest settles the rate that holds for the domain. changed says that it is another one.
func (d *domain) highest() (rate uint32, changed bool) {
	for _, s := range d.Samplers {
		rate = max(rate, s.Rate)
	}
	changed = rate != d.Sampling
	d.Sampling = rate
	return rate, changed
}
