package api

import (
	"bytes"
	"context"
	"crypto/sha256"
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
	maxAsked   = 100_000          // questions of all sessions: see use
	admitTime  = 10 * time.Second // to find who sends a request. A settings database that hangs says nothing, and no error either
	changeTime = 20 * time.Minute // for a request that changes something, such as a large import. The command line waits a little longer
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
	stop := c.within(admitTime)
	err := s.admit(c)
	stop()
	c.r = r
	if err == nil && s.screens != nil && c.who != nil && c.who.Me.Display {
		w.Header().Del(demoHeader)
		s.screens.ServeHTTP(w, r)
		return
	}
	if err == nil {
		defer c.within(s.longest(op))()
		var done func()
		if done, err = s.oneLarge(c); err == nil {
			defer done()
			err = s.check(c)
		}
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

// within gives the work of a request a time limit.
func (c *call) within(d time.Duration) context.CancelFunc {
	ctx, stop := context.WithTimeout(c.r.Context(), d)
	c.r = c.r.WithContext(ctx)
	return stop
}

// oneLarge lets one large body in at a time, until its work is done. flo holds about ten times its size meanwhile, so a few dozen at
// once would take flo-api over the limit of its unit, and it would start again for everybody.
func (s *Server) oneLarge(c *call) (done func(), err error) {
	if n := c.r.ContentLength; c.op.maxBody == usualBody || n >= 0 && n <= usualBody {
		return func() {}, nil
	}
	select {
	case s.large <- struct{}{}:
		return func() { <-s.large }, nil
	case <-c.ctx().Done():
		return nil, c.ctx().Err()
	}
}

// longest is how long the work of a request may take. A page asks a few questions one after the other, and each one has a limit of its own.
func (s *Server) longest(op *operation) time.Duration {
	switch {
	case op.Operation == "getLive" || op.Operation == "getExportFile":
		return downloadTime // they stream
	case op.Method == http.MethodGet:
		return admitTime + 3*s.Config().Duration("query.timeout")
	}
	return changeTime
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
		if c.who, err = s.Auth.Cookie(c.ctx(), cookie, false); err == nil && c.r.Method != http.MethodGet && c.r.Method != http.MethodHead {
			err = auth.CheckCSRF(cookie, c.r.Header.Get("X-CSRF-Token"))
		}
	}
	if err != nil {
		return err
	}
	return allowed(c)
}

// use begins the idle time of a session again when the person asks for something. A page in front asks the same questions again and again
// by itself. That is no use, or nobody would be signed out while a page is open. Each step to another page is one.
func (s *Server) use(c *call, body []byte) {
	cookie := cookieOf(c.r)
	if c.who == nil || cookie == "" || c.op.Operation == "getLive" || c.op.Operation == "getStatus" {
		return
	}
	key := searchKey(sha256.Sum256(slices.Concat([]byte(cookie+" "+c.r.Method+" "+c.r.URL.RequestURI()+" "), body)))
	if s.asked.again(key, s.Config().Duration("auth.idle_timeout")) && c.op.Operation != "countPageView" {
		return
	}
	_, _ = s.Auth.Cookie(c.ctx(), cookie, true) // the request itself was let in already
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
	s.use(c, body)
	return nil
}
