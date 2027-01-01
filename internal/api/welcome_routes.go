package api

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strings"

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
	network, flows := networkSteps(now), s.flowStep(ctx)
	// The page of the routers has the next thing to do while none of them has sent, and flo learns the interfaces only from one that did.
	if i := slices.IndexFunc(network, func(x apitypes.WelcomeStep) bool { return x.Key == "routers" }); flows.State == stepLater && flows.Page == network[i].Page && network[i].State == stepDone {
		network[i].State, network[i].Detail = stepLater, network[i].Detail+" "+flows.Detail
	}
	out := append(network, flows,
		counted("people", "People", "/admin/users", max(0, people-1), "person beside you can sign in", "people beside you can sign in", "Only you can sign in. Add the people who will use flo.", false),
		counted("organizations", "Organizations", "/organizations", int64(len(now.Organizations)), "organization", "organizations", "None yet. With them, flo says which part of the company uses the network.", false),
		counted("circuits", "Circuits", "/admin/circuits", int64(len(now.Circuits)), "circuit with its rate", "circuits with their rates", "None yet. With their rates, flo says how full each line is.", false),
		counted("sources", "Other systems", "/admin/sources", sources, "system is connected", "systems are connected", "None is connected. hirdir, vakr and Infoblox can keep places, interfaces and addresses up to date.", false),
		counted("alerts", "Alert rules", "/alerts?view=rules", rules, "rule", "rules", "None yet. A rule tells you when a router is silent or a circuit is full.", false),
		linkStep(links))
	// flo says little without the needed ones. So the first of them that is not done is the next one, and it is the only one.
	if i := slices.IndexFunc(out, func(x apitypes.WelcomeStep) bool { return x.Needed && x.State == stepLater }); i >= 0 {
		out[i].State = stepNext
	}
	return out, nil
}

// counted is a step that is done when there is one of its things. one and many are the words after the number.
func counted(key, title, page string, n int64, one, many, none string, needed bool) apitypes.WelcomeStep {
	x := apitypes.WelcomeStep{Key: key, Title: title, Page: page, Needed: needed, Count: n, State: stepDone, Detail: format.Count(float64(n)) + " " + many + "."}
	switch n {
	case 0:
		x.State, x.Detail = stepLater, none
	case 1:
		x.Detail = "1 " + one + "."
	}
	return x
}

// networkSteps are those of the network itself.
func networkSteps(now *model.Settings) []apitypes.WelcomeStep {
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
	return []apitypes.WelcomeStep{
		counted("places", "Sites", "/admin/places", int64(len(now.Sites)), "site", "sites", "No site yet. Import a CSV, connect hirdir, or add one by hand.", true),
		counted("ranges", "Address ranges", "/admin/addresses", ranges, "range", "ranges", "No range yet. Import a CSV, or connect Infoblox. They tell flo where each address is.", true),
		counted("routers", "Routers", "/admin/routers", int64(len(routers)), "router", "routers", "No router yet. flo keeps flows only from the routers that you add or accept.", true),
		roles,
	}
}

// flowStep says whether flows arrive. A database that is away is a problem of this step, and the page still opens.
func (s *Server) flowStep(ctx context.Context) apitypes.WelcomeStep {
	x := apitypes.WelcomeStep{Key: "flows", Title: "Flows", Page: "/quality", Needed: true, State: stepDone}
	ports := "to this server, " + udpPorts(s.Config().List("collector.listen")) + "."
	st, err := s.status(ctx)
	switch {
	case err != nil:
		s.Log.Warn("the page Welcome cannot say whether flows arrive", "error", err)
		x.State, x.Detail = stepProblem, "The flow database does not answer. On the server: sudo flo doctor."
	case st.Newest.IsZero() && st.SendersWaiting > 0:
		x.State, x.Page, x.Count, x.Detail = stepLater, "/admin/routers", st.SendersWaiting, format.Plural(st.SendersWaiting, "sender")+" waiting to be accepted. flo keeps none of their flows yet."
	case st.Newest.IsZero():
		x.State, x.Page, x.Detail = stepLater, "/admin/routers", "No flow has arrived. Let a router send NetFlow v9 or IPFIX "+ports
	case st.held:
		x.Count, x.Detail = st.RoutersReporting, "A correction of stored flows holds up new data. New flows wait in the spool until it is done."
	case *st.AgeSeconds > int64(silentAfter.Seconds()):
		x.State, x.Detail = stepProblem, "No flow for "+format.Plural(*st.AgeSeconds/60, "minute")+". On the server: sudo flo doctor."
	case st.RoutersReporting == 0 && st.RoutersExpected > 0: // flo measures a router by whole minutes, and the first one is not over
		x.State, x.Detail = stepLater, "The first flows are here. In a minute or two flo knows which routers send them."
	case len(st.silent) > 0:
		x.State, x.Count, x.Detail = stepProblem, st.RoutersReporting, fmt.Sprintf("%d of %d routers send flows. %s Flows go %s", st.RoutersReporting, st.RoutersExpected, silentWords(st.silent), ports)
	case st.SendersWaiting > 0:
		x.State, x.Page, x.Count, x.Detail = stepProblem, "/admin/routers", st.RoutersReporting, fmt.Sprintf("%s sending flows. %s waiting to be accepted: flo keeps none of their flows.", format.Plural(st.RoutersReporting, "router"), format.Plural(st.SendersWaiting, "sender"))
	default:
		x.Count, x.Detail = st.RoutersReporting, format.Plural(st.RoutersReporting, "router")+" sending flows."
	}
	if err == nil && x.Page == "/quality" {
		if young, err := s.anyNew(ctx); err != nil {
			s.Log.Warn("the page Welcome cannot say whether a router is new", "error", err)
		} else if young {
			x.Page = "/admin/first-week" // it checks each new router, and Data quality all of them
		}
	}
	return x
}

// udpPorts names the ports where the collector listens. Each takes both forms.
func udpPorts(addresses []string) string {
	var ports []string
	for _, a := range addresses {
		if _, port, err := net.SplitHostPort(a); err == nil && !slices.Contains(ports, port) {
			ports = append(ports, port)
		}
	}
	return "UDP port " + strings.Join(ports, " or ")
}

func linkStep(l *apitypes.ToolLinks) apitypes.WelcomeStep {
	n := int64(0)
	for _, address := range []string{l.VakrRouter, l.VakrInterface, l.HirdirRouter, l.HirdirSite, l.SunstoneSite} {
		if address != "" {
			n++
		}
	}
	return counted("links", "Links to your other tools", "/admin/settings?show=links", n, "link", "links", "None yet. flo can lead from a router or a site to vakr, hirdir and sunstone.", false)
}
