package api

import (
	"context"
	"fmt"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func init() { add((*Server).welcomeRoutes) }

func (s *Server) welcomeRoutes() handlers {
	return handlers{
		"getWelcome": func(c *call) (any, error) {
			shown, err := s.Settings.Demo(c.ctx())
			if err != nil {
				return nil, err
			}
			steps, err := s.steps(c.ctx())
			return apitypes.Welcome{Steps: steps, Demo: shown}, err
		},
		"setDemo": func(c *call) (any, error) {
			in, err := read[apitypes.DemoSwitch](c)
			if err != nil {
				return nil, err
			}
			if in.Enabled { // only what can be shown is turned on
				w, err := s.openDemo(c.ctx())
				if err != nil {
					return nil, err
				}
				w.Close()
			}
			return nil, s.Settings.SetDemo(c.ctx(), c.actor(), in.Enabled)
		},
	}
}

// setupStep is one thing to set up. needed: flo says little without it, so the first of these that is not done is the next one.
type setupStep struct {
	apitypes.WelcomeStep
	needed bool
}

const (
	stepDone    = apitypes.WelcomeStepStateDone
	stepNext    = apitypes.WelcomeStepStateNext
	stepLater   = apitypes.WelcomeStepStateLater
	stepProblem = apitypes.WelcomeStepStateProblem
)

// steps says what is set up in the real network, and what comes next, in the order of the guide.
func (s *Server) steps(ctx context.Context) ([]apitypes.WelcomeStep, error) {
	var people, sources, rules int64
	if err := s.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM account WHERE deleted_at IS NULL AND disabled_at IS NULL), (SELECT count(*) FROM source WHERE deleted_at IS NULL AND disabled_at IS NULL AND kind <> 'csv'),
		(SELECT count(*) FROM alert_rule WHERE deleted_at IS NULL AND disabled_at IS NULL)`).Scan(&people, &sources, &rules); err != nil {
		return nil, err
	}
	links, err := s.Settings.ToolLinks(ctx)
	if err != nil {
		return nil, err
	}
	now := s.Settings.Current()
	list := append(networkSteps(now), s.flowStep(ctx),
		counted("people", "People", "/admin/users", max(0, people-1), "person beside you can sign in", "people beside you can sign in", "Only you can sign in. Add the people who will use flo.", false),
		counted("organizations", "Organizations", "/organizations", int64(len(now.Organizations)), "organization", "organizations", "None yet. With them, flo says which part of the company uses the network.", false),
		counted("circuits", "Circuits", "/admin/circuits", int64(len(now.Circuits)), "circuit with its rate", "circuits with their rates", "None yet. With their rates, flo says how full each line is.", false),
		counted("sources", "Other systems", "/admin/sources", sources, "system is connected", "systems are connected", "None is connected. hirdir, vakr and Infoblox can keep places, interfaces and addresses up to date.", false),
		counted("alerts", "Alert rules", "/alerts", rules, "rule", "rules", "None yet. A rule tells you when a router is silent or a circuit is full.", false),
		linkStep(links))
	out, next := make([]apitypes.WelcomeStep, len(list)), false
	for i, x := range list {
		if x.State == stepLater && x.needed && !next {
			x.State, next = stepNext, true
		}
		out[i] = x.WelcomeStep
	}
	return out, nil
}

// counted is a step that is done when there is one of its things. one and many are the words after the number.
func counted(key, title, page string, n int64, one, many, none string, needed bool) setupStep {
	x := setupStep{apitypes.WelcomeStep{Key: key, Title: title, Page: page, Count: n, State: stepDone, Detail: format.Count(float64(n)) + " " + many + "."}, needed}
	switch n {
	case 0:
		x.State, x.Detail = stepLater, none
	case 1:
		x.Detail = "1 " + one + "."
	}
	return x
}

// networkSteps are those of the network itself.
func networkSteps(now *model.Settings) []setupStep {
	ranges, routers := int64(0), map[uint32]bool{}
	for _, r := range now.Ranges {
		if r.Ended == nil && !r.WatchOnly {
			ranges++
		}
	}
	for _, r := range now.Routers {
		if !r.Retired {
			routers[r.ID] = true
		}
	}
	unset, known := int64(0), int64(0)
	for _, f := range now.Interfaces {
		if routers[f.Router] {
			known++
			if f.Role == model.RoleNotSet {
				unset++
			}
		}
	}
	roles := counted("roles", "Roles of the interfaces", "/admin/interfaces", known-unset, "interface has a role", "interfaces have a role", "No interface has a role yet. A role says where traffic enters, and flo counts it there.", true)
	if unset > 0 && known > unset {
		roles.State, roles.Detail = stepProblem, format.Plural(unset, "interface")+" without a role. What arrives there may be missing in the totals."
	}
	return []setupStep{
		counted("places", "Sites", "/admin/places", int64(len(now.Sites)), "site", "sites", "No site yet. Import a CSV, connect hirdir, or add one by hand.", true),
		counted("ranges", "Address ranges", "/admin/addresses", ranges, "range", "ranges", "No range yet. Import a CSV, or connect Infoblox. They tell flo where each address is.", true),
		counted("routers", "Routers", "/admin/routers", int64(len(routers)), "router", "routers", "No router yet. flo keeps flows only from the routers that you add or accept.", true),
		roles,
	}
}

// flowStep says whether flows arrive. A database that is away is a problem of this step, and the page still opens.
func (s *Server) flowStep(ctx context.Context) setupStep {
	x := setupStep{apitypes.WelcomeStep{Key: "flows", Title: "Flows", Page: "/quality", State: stepDone}, true}
	st, err := s.status(ctx)
	switch {
	case err != nil:
		s.Log.Warn("the page Welcome cannot say whether flows arrive", "error", err)
		x.State, x.Detail = stepProblem, "The flow database does not answer. On the server: sudo flo doctor."
	case st.Newest.IsZero() && st.SendersWaiting > 0:
		x.State, x.Page, x.Count, x.Detail = stepNext, "/admin/routers", st.SendersWaiting, format.Plural(st.SendersWaiting, "sender")+" waiting to be accepted. flo keeps none of their flows yet."
	case st.Newest.IsZero():
		x.State, x.Page, x.Detail = stepLater, "/admin/routers", "No flow has arrived. Let a router send NetFlow v9 to UDP port 2055 of this server, or IPFIX to 4739."
	case st.AgeSeconds > int64(silentAfter.Seconds()):
		x.State, x.Detail = stepProblem, "No flow for "+format.Plural(st.AgeSeconds/60, "minute")+". On the server: sudo flo doctor."
	case st.RoutersReporting < st.RoutersExpected:
		x.State, x.Count, x.Detail = stepProblem, st.RoutersReporting, fmt.Sprintf("%d of %d routers send flows.", st.RoutersReporting, st.RoutersExpected)
	default:
		x.Count, x.Detail = st.RoutersReporting, format.Plural(st.RoutersReporting, "router")+" sending flows."
	}
	return x
}

func linkStep(l *apitypes.ToolLinks) setupStep {
	n := int64(0)
	for _, address := range []string{l.VakrRouter, l.VakrInterface, l.HirdirRouter, l.HirdirSite, l.SunstoneSite} {
		if address != "" {
			n++
		}
	}
	return counted("links", "Links to your other tools", "/admin/settings", n, "link", "links", "None yet. flo can lead from a router or a site to vakr, hirdir and sunstone.", false)
}
