package flogen

import (
	"fmt"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Fault is something that goes wrong on purpose at one router, or that a router does in its own way.
type Fault struct {
	Kind     string `toml:"kind"`
	Router   string `toml:"router"`
	From     int64  `toml:"from"`     // seconds from the start: when it begins. Not for the kinds in whole
	To       int64  `toml:"to"`       // and ends. 0: with the scenario. Not for a restart and a template-change
	Every    int    `toml:"every"`    // copy, drop, late: each so many packets with flows
	Value    int64  `toml:"value"`    // sampled and unrated: one packet in so many. clock: ms that it is behind, below 0 ahead
	Renumber bool   `toml:"renumber"` // restart: the interfaces have other indexes afterward
}

// faultKinds says for each kind what flo must report. "" has no event of its own.
var faultKinds = map[string]model.EventKind{
	"copy":            "",       // a packet comes twice
	"late":            "",       // a packet comes after the two that follow it
	"template-late":   "",       // the templates come 30 seconds after the first flows
	"vendor-fields":   "",       // the templates have fields that nobody knows
	"drop":            "router", // a packet is lost: the alert rule for lost records
	"silent":          model.EventSilent,
	"restart":         model.EventRestart,
	"template-change": model.EventTemplate,
	"sampled":         model.EventSampled,
	"unrated":         model.EventSetting, // it samples, its records name a sampler, and nothing says the rate
	"same-start":      "",                 // each record of a long flow has the start of the whole flow, and in IPFIX says whether the flow goes on
	"sent-twice":      model.EventTwice,   // a second monitor of the same exporter sends each flow again
	"clock":           model.EventClock,
	"egress":          model.EventEgress,  // it meters what leaves too
	"egress-only":     model.EventEgress,  // it meters only what leaves
	"line-too":        model.EventSetting, // of a router that measures on its LANs: it meters what arrives everywhere too
	"no-output":       model.EventSetting, // of such a router: its LANs have no monitor for what leaves. flo sees it after ten minutes
	"not-set":         "",                 // nobody has set the role of its entry interfaces
	"unregistered":    "",                 // flo does not know it: it waits in the list
}

// whole are the kinds that last for the whole scenario: the settings say them, or the first packet does.
var whole = []string{"template-late", "vendor-fields", "sampled", "clock", "not-set", "unregistered", "unrated", "same-start", "sent-twice"}

// moment is how long flo may take to report what happens in one second, such as a restart.
const moment = 60

// quiet is how many seconds without a packet flo calls a silence. A shorter time has no event, but the coverage falls.
const quiet = 180

func has(faults []Fault, kind, router string) *Fault {
	for i := range faults {
		if faults[i].Kind == kind && faults[i].Router == router {
			return &faults[i]
		}
	}
	return nil
}

func (f *Fault) at(second int64) bool { return second >= f.From && (f.To == 0 || second < f.To) }

// end is when the fault is over, in seconds from the start.
func (f *Fault) end(s *Scenario) int64 {
	switch {
	case f.To > 0:
		return f.To
	case f.Kind == "restart":
		return min(f.From+moment, s.Minutes*60)
	}
	return s.Minutes * 60
}

// takes says that the records of the router's entry interfaces do not count while the fault lasts.
func takes(kind string) bool {
	return slices.Contains([]string{"egress-only", "not-set", "unregistered"}, kind)
}

func (n *Network) checkFaults(s *Scenario) error {
	for i := range s.Faults {
		f := &s.Faults[i]
		if err := f.check(s); err != nil {
			return err
		}
		if n.routers[f.Router] == nil {
			return fmt.Errorf("fault %s: the network has no router %q", f.Kind, f.Router)
		}
		if line := n.routers[f.Router].ifs["line"]; (f.Kind == "line-too" || f.Kind == "no-output") && !(line != nil && line.Leaving()) {
			return fmt.Errorf("fault %s needs a router of a site in lans, and not %s", f.Kind, f.Router)
		}
		for j := range i {
			if g := &s.Faults[j]; g.Kind == f.Kind && g.Router == f.Router && f.From < g.end(s) && g.From < f.end(s) {
				return fmt.Errorf("%s has the fault %s twice at one time: leave one out", f.Router, f.Kind)
			}
		}
	}
	return nil
}

func (f *Fault) check(s *Scenario) error {
	_, known := faultKinds[f.Kind]
	switch {
	case !known:
		return fmt.Errorf("there is no fault %q", f.Kind)
	case slices.Contains([]string{"copy", "drop", "late"}, f.Kind) && f.Every < 1:
		return fmt.Errorf("fault %s needs every, 1 or more", f.Kind)
	case (f.Kind == "sampled" || f.Kind == "unrated") && (f.Value < 2 || f.Value > 1_000_000), f.Kind == "clock" && (f.Value == 0 || f.Value%1000 != 0):
		return fmt.Errorf("fault %s needs a value: a rate of 2 to 1000000, or whole seconds in ms", f.Kind)
	case f.Kind == "clock" && f.Value < 0 && s.Clock == "traffic":
		return fmt.Errorf("a clock that is ahead needs clock = \"system\"")
	case slices.Contains(whole, f.Kind) && (f.From != 0 || f.To != 0):
		return fmt.Errorf("fault %s lasts for the whole scenario: leave from and to out", f.Kind)
	case (f.Kind == "restart" || f.Kind == "template-change") && f.To != 0:
		return fmt.Errorf("fault %s happens in one second: leave to out", f.Kind)
	case f.From < 0 || f.From >= s.Minutes*60 || (f.To != 0 && f.To <= f.From) || f.To > s.Minutes*60:
		return fmt.Errorf("fault %s: from and to are seconds inside the scenario", f.Kind)
	}
	return nil
}

// applySettings puts what a scenario says of its routers in place.
func (n *Network) applySettings(s *Scenario) error {
	for _, x := range s.Routers {
		r := n.routers[x.Name]
		if r == nil {
			return fmt.Errorf("the network has no router %q", x.Name)
		}
		if min(x.Active, x.Inactive) < 0 || max(x.Active, x.Inactive) > 3600 || x.Domains < 0 || x.Domains > maxDomains {
			return fmt.Errorf("router %s: active and inactive are 1 to 3600 seconds, and domains 1 to %d", x.Name, maxDomains)
		}
		if r.clock.Full = x.Full; x.Active > 0 {
			r.clock.Active = x.Active * 1000
		}
		if x.Inactive > 0 {
			r.idle = x.Inactive * 1000
		}
		switch x.Format {
		case "":
		case "netflow-v9":
			r.format = 9
		case "ipfix":
			r.format = 10
		default:
			return fmt.Errorf("router %s: format must be netflow-v9 or ipfix", x.Name)
		}
	}
	if err := n.checkFaults(s); err != nil {
		return err
	}
	for _, f := range s.Faults {
		if f.Kind == "restart" {
			r := n.routers[f.Router]
			r.clock.Restarts = append(r.clock.Restarts, (s.From.Unix()+f.From)*1000)
		}
	}
	return nil
}
