package mockapi

import (
	"context"
	"net/http"
	"net/netip"
	"strconv"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
)

// own gives the routes whose answer depends on the question. They come from the stand-in of the query
// layer. nil: the example of the contract will do.
func (m *mock) own(operation string, s scene) func(*http.Request) (any, error) {
	q := m.q
	q.Gap = s.state == "partial"
	viewer := model.Viewer{Key: "account:100", Account: 100, Name: "Example " + string(s.role), Role: s.role}
	switch operation {
	case "query":
		return asked(s, viewer, q.Query, empty)
	case "listFlows":
		return asked(s, viewer, q.Flows, func(p *model.FlowPage) { p.Items, p.Next = nil, "" })
	case "listConversations":
		return asked(s, viewer, q.Conversations, func(p *model.ConversationPage) { p.Items, p.Next, p.OneWay = nil, "", 0 })
	case "getTopTalkers":
		return asked(s, viewer, q.TopTalkers, func(t *apitypes.TopTalkers) {
			for _, l := range []*apitypes.TalkerList{&t.Volume, &t.Received, &t.Sent, &t.Packets, &t.Connections, &t.Clients, &t.Destinations, &t.Grew} {
				l.Rows, l.More = []apitypes.TalkerRow{}, false
			}
		})
	case "listHostPairs":
		return asked(s, viewer, q.HostPairs, func(p *apitypes.HostPairs) { p.Items, p.Total, p.Next = []apitypes.HostPair{}, 0, "" })
	case "compareConnections":
		return asked(s, viewer, func(_ context.Context, _ model.Viewer, in apitypes.ConnectionsCompare) (*apitypes.ConnectionsCompared, error) {
			return q.Compare(in)
		},
			func(c *apitypes.ConnectionsCompared) {
				c.Items, c.Total, c.Look = []apitypes.ConnectionCompared{}, 0, 0
			})
	case "listRouterChecks", "getCountedOnce", "getCheckLimits", "setCheckLimits":
		return checks(operation, s, q)
	case "getMe":
		return func(*http.Request) (any, error) { return s.me(), nil }
	case "signIn", "signInDisplay":
		return func(*http.Request) (any, error) { return apitypes.SignedIn{Me: s.me(), Secret: "made-up-secret"}, nil }
	case "parseSearch", "suggest":
		return func(r *http.Request) (any, error) {
			in, err := read[apitypes.SearchText](r)
			if err != nil {
				return nil, err
			}
			if operation == "suggest" {
				return q.Suggest(r.Context(), viewer, in.Text)
			}
			return q.Parse(r.Context(), viewer, in.Text)
		}
	case "explainAddress":
		return func(r *http.Request) (any, error) {
			a, err := netip.ParseAddr(r.PathValue("address"))
			if err != nil {
				return nil, apitypes.Invalid("This is not an address.", "Write one such as 192.0.2.77.")
			}
			return q.ExplainAddress(r.Context(), viewer, a)
		}
	case "explainInterface":
		return func(r *http.Request) (any, error) {
			id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64) // the contract has checked it
			return q.ExplainInterface(r.Context(), viewer, id, Now)
		}
	}
	return nil
}

// checks gives the routes that say whether flo measures and counts right, and by which numbers it judges.
func checks(operation string, s scene, q fake.Querier) func(*http.Request) (any, error) {
	return func(r *http.Request) (any, error) {
		switch operation {
		case "getCheckLimits":
			return fake.Limits(nil)
		case "setCheckLimits":
			in, err := read[apitypes.CheckLimitsInput](r)
			if err != nil {
				return nil, err
			}
			return fake.Limits(in.Items)
		case "getCountedOnce":
			out := q.CountedOnce()
			if s.state == "empty" {
				out.Items, out.Total = []apitypes.CountedOnceFinding{}, 0
			}
			return out, nil
		}
		router, _ := strconv.ParseInt(r.URL.Query().Get("router"), 10, 64) // the contract has checked it
		out := q.RouterChecks(r.URL.Query().Get("all") == "true", router)
		if s.state == "empty" {
			out.Items, out.Total, out.Fix = []apitypes.RouterChecks{}, 0, 0
		}
		return out, nil
	}
}

// asked reads a question and answers it. empty takes the rows out, for a scene without any.
func asked[In, Out any](s scene, v model.Viewer, ask func(context.Context, model.Viewer, In) (*Out, error), empty func(*Out)) func(*http.Request) (any, error) {
	return func(r *http.Request) (any, error) {
		in, err := read[In](r)
		if err != nil {
			return nil, err
		}
		out, err := ask(r.Context(), v, in)
		if err == nil && s.state == "empty" {
			empty(out)
		}
		return out, err
	}
}

func read[T any](r *http.Request) (T, error) {
	var in T
	if err := apitypes.Read(r.Body, &in, true); err != nil {
		return in, apitypes.Invalid("The request does not fit the contract.", err.Error())
	}
	return in, nil
}

// empty makes the answer of a selection that matches nothing: a measured 0, and no rows.
func empty(a *model.Answer) {
	zero := 0.0
	a.Rows, a.Rest = nil, apitypes.Rest{Row: model.Row{In: &zero, Out: &zero}}
	a.Total, a.Peak = model.Row{In: &zero, Out: &zero}, apitypes.Peak{}
}
