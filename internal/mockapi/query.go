package mockapi

import (
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/model/fake"
)

// own gives the routes whose answer depends on the question. They come from the stand-in of the query
// layer. nil: the example of the contract will do.
func (m *mock) own(operation string, s scene) func(*http.Request) (any, error) {
	q := m.q
	q.Gap = s.state == "partial"
	viewer := model.Viewer{Account: 100, Name: "Example Admin", Role: s.role}
	switch operation {
	case "query":
		return func(r *http.Request) (any, error) {
			in, err := read[model.Query](r)
			if err != nil {
				return nil, err
			}
			a, err := q.Query(r.Context(), viewer, in)
			if err == nil && s.state == "empty" {
				empty(a)
			}
			return a, err
		}
	case "listFlows":
		return func(r *http.Request) (any, error) {
			in, err := read[model.FlowQuery](r)
			if err != nil {
				return nil, err
			}
			p, err := q.Flows(r.Context(), viewer, in)
			if err == nil && s.state == "empty" {
				p.Items, p.Next = nil, ""
			}
			return p, err
		}
	case "listConversations":
		return func(r *http.Request) (any, error) {
			in, err := read[model.ConversationQuery](r)
			if err != nil {
				return nil, err
			}
			p, err := q.Conversations(r.Context(), viewer, in)
			if err == nil && s.state == "empty" {
				p.Items, p.Next, p.OneWay = nil, "", 0
			}
			return p, err
		}
	}
	return m.small(operation, q, viewer)
}

func (m *mock) small(operation string, q fake.Querier, viewer model.Viewer) func(*http.Request) (any, error) {
	switch operation {
	case "getMe", "signIn", "signInDisplay":
		return func(*http.Request) (any, error) {
			return apitypes.Me{Id: 100, SignIn: "example-" + string(viewer.Role), Name: "Example " + string(viewer.Role), Role: viewer.Role, CsrfToken: "made-up-token", ExpiresAt: Now.Add(12 * time.Hour)}, nil
		}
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
				return nil, apitypes.Problem{Code: "invalid", Status: 400, Title: "This is not an address.", Next: "Write one such as 192.0.2.77."}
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

func read[T any](r *http.Request) (T, error) {
	var in T
	if err := apitypes.Read(r.Body, &in, true); err != nil {
		return in, apitypes.Problem{Code: "invalid", Status: 400, Title: "The request does not fit the contract.", Next: err.Error()}
	}
	return in, nil
}

// empty makes the answer of a selection that matches nothing: a measured 0, and no rows.
func empty(a *model.Answer) {
	zero := 0.0
	a.Rows, a.Rest = nil, apitypes.Rest{Row: model.Row{In: &zero, Out: &zero}}
	a.Total, a.Peak = model.Row{In: &zero, Out: &zero}, apitypes.Peak{}
}
