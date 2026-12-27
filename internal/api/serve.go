package api

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/auth"
)

const (
	cookieName = "flo_session"
	usualBody  = 1 << 20 // contract/README.md
	readTime   = 2 * time.Minute
)

// operation is a route with what the contract says of its requests and answers.
type operation struct {
	contract.Route
	at      *routers.Route
	maxBody int64
	success int  // the status of a good answer
	effect  bool // a dry run answers 202
}

func (s *Server) operation(r contract.Route) (*operation, error) {
	item := s.doc.Paths.Value(r.Path)
	op := &operation{Route: r, maxBody: usualBody, at: &routers.Route{Spec: s.doc, Path: r.Path, PathItem: item, Method: r.Method, Operation: item.GetOperation(r.Method)}}
	codes := slices.Sorted(maps.Keys(op.at.Operation.Responses.Map()))
	for _, code := range codes {
		if n, err := strconv.Atoi(code); err == nil && n < 300 && op.success == 0 {
			op.success = n
		}
	}
	op.effect = op.success != http.StatusAccepted && slices.Contains(codes, "202")
	if limits, ok := op.at.Operation.Extensions["x-limits"].(map[string]any); ok && limits["body"] != nil {
		var mb int64
		if _, err := fmt.Sscanf(fmt.Sprint(limits["body"]), "%d MB", &mb); err != nil {
			return nil, fmt.Errorf("the contract has a body limit that nobody can read: %s: %w", r.Operation, err)
		}
		op.maxBody = mb<<20 + usualBody // the file, and the rest of the request
	}
	return op, nil
}

// serve is the way of every request to its handler: who is it, may he, is the request well formed, and then the work.
func (s *Server) serve(w http.ResponseWriter, r *http.Request, op *operation, h handler) {
	w.Header().Set("Cache-Control", "no-store")
	c := &call{s: s, w: w, r: r, op: op, from: s.originOf(r)}
	err := s.admit(c)
	if err == nil {
		err = s.check(c)
	}
	var v any
	if err == nil {
		v, err = h(c)
	}
	if err != nil {
		s.refuse(w, r, err)
		return
	}
	s.answer(c, v)
}

// admit finds who sends the request, and refuses what the role may not do.
func (s *Server) admit(c *call) error {
	if c.op.Public {
		return nil
	}
	secret, bearer := strings.CutPrefix(c.r.Header.Get("Authorization"), "Bearer ")
	cookie := cookieOf(c.r)
	var err error
	switch {
	case bearer:
		c.who, err = s.Auth.Bearer(c.ctx(), strings.TrimSpace(secret))
	case c.from.root:
		c.who = &auth.Identity{Viewer: auth.Root, Me: apitypes.Me{Name: auth.Root.Name, Role: auth.Root.Role, ExpiresAt: s.Now().UTC().AddDate(0, 0, 1)}}
	case c.op.Operation == "getMetrics" && cookie == "" && s.mayMeasure(c.from):
		return nil
	default:
		if c.who, err = s.Auth.Cookie(c.ctx(), cookie); err == nil && c.r.Method != http.MethodGet && c.r.Method != http.MethodHead {
			err = auth.CheckCSRF(cookie, c.r.Header.Get("X-CSRF-Token"))
		}
	}
	if err != nil {
		return err
	}
	return allowed(c)
}

func cookieOf(r *http.Request) string {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

// allowed holds a request against the role, the token of a wall screen, and a password that must change first.
func allowed(c *call) error {
	op := c.op
	switch {
	case c.who.Me.Display:
		if !op.Display || op.Operation == "getDashboard" && c.id() != c.who.Me.DashboardId {
			return apitypes.Problem{Code: "refused", Status: http.StatusForbidden, Title: "A wall screen shows one dashboard, and nothing else.", Next: "Sign in to open this.", Role: op.Role}
		}
	case c.who.Me.MustChange && !slices.Contains([]string{"getMe", "signOut", "changePassword"}, op.Operation):
		return apitypes.Problem{Code: "must_change", Status: http.StatusForbidden, Title: "Your password must be changed first.", Next: "Choose a password of your own. Then go on."}
	case !op.Allows(c.who.Role):
		return apitypes.Problem{Code: "refused", Status: http.StatusForbidden, Title: "Your role cannot do this.", Next: fmt.Sprintf("It needs the role %s. Ask an admin.", op.Role), Role: op.Role}
	}
	return nil
}

// check compares the request with the contract, and leaves the body ready to be read.
func (s *Server) check(c *call) error {
	slow := http.NewResponseController(c.w) // a test has no connection, so its errors mean nothing
	_ = slow.SetReadDeadline(time.Now().Add(readTime))
	body, err := io.ReadAll(http.MaxBytesReader(c.w, c.r.Body, c.op.maxBody))
	_ = slow.SetReadDeadline(time.Time{}) // else it would end a stream
	if big, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return apitypes.Problem{Code: "too_large", Status: http.StatusRequestEntityTooLarge, Title: fmt.Sprintf("The request is larger than %d MB.", big.Limit>>20), Next: "Cut it into parts, or leave something out."}
	}
	if err != nil {
		return apitypes.Invalid("The request did not arrive whole.", "Send it again.")
	}
	params := map[string]string{}
	for _, p := range c.op.at.Operation.Parameters {
		if p.Value.In == openapi3.ParameterInPath {
			params[p.Value.Name] = c.r.PathValue(p.Value.Name)
		}
	}
	c.r.Body = io.NopCloser(bytes.NewReader(body))
	err = openapi3filter.ValidateRequest(c.ctx(), &openapi3filter.RequestValidationInput{Request: c.r, PathParams: params, Route: c.op.at,
		Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc, MultiError: true}})
	c.r.Body = io.NopCloser(bytes.NewReader(body))
	if err != nil {
		return mistaken(err)
	}
	return nil
}

// maxFields is how many mistakes an answer names.
const maxFields = 100

// mistaken names each field that does not fit the contract. The value itself is left out: it can be a password.
func mistaken(err error) error {
	var fields []apitypes.FieldProblem
	var walk func(error, string)
	walk = func(err error, in string) {
		switch e := err.(type) {
		case openapi3.MultiError:
			for _, x := range e {
				walk(x, in)
			}
		case *openapi3filter.RequestError:
			switch {
			case e.Parameter != nil:
				in = e.Parameter.Name
			case e.Err == nil:
				fields = append(fields, apitypes.FieldProblem{Field: "body", Message: e.Reason})
				return
			}
			if e.Err != nil {
				walk(e.Err, in)
			}
		case *openapi3.SchemaError:
			name := strings.Join(e.JSONPointer(), ".")
			if name == "" {
				name = in
			}
			fields = append(fields, apitypes.FieldProblem{Field: name, Message: e.Reason})
		default:
			fields = append(fields, apitypes.FieldProblem{Field: in, Message: "is not in the form that the contract asks for"})
		}
	}
	walk(err, "body")
	return apitypes.Invalid("The request has a mistake.", "Correct the fields that are named.", fields[:min(len(fields), maxFields)]...)
}
