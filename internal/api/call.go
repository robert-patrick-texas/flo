package api

import (
	"context"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"runtime/debug"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/auth"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// call is one request with who sent it. The contract has checked its parameters and its body.
type call struct {
	s    *Server
	w    http.ResponseWriter
	r    *http.Request
	op   *operation
	who  *auth.Identity // nil: nobody is signed in, on a public route
	from origin
}

func (c *call) ctx() context.Context { return c.r.Context() }

// actor is who does it, for the settings store and the audit.
func (c *call) actor() audit.Actor {
	return audit.Actor{Viewer: c.who.Viewer, Address: c.from.address}
}

func (c *call) reader() bool { return !c.who.Role.Allows(model.Operator) }

func (c *call) text(name string) string { return c.r.URL.Query().Get(name) }
func (c *call) yes(name string) bool    { return c.text(name) == "true" }
func (c *call) dry() bool               { return c.yes("dry_run") }

// number gives a number of the path or the query, or 0. The contract refused what is none.
func (c *call) number(name string) int64 {
	text := c.r.PathValue(name)
	if text == "" {
		text = c.text(name)
	}
	n, _ := strconv.ParseInt(text, 10, 64)
	return n
}

func (c *call) id() int64 { return c.number("id") }

func (c *call) moment(name string) time.Time {
	t, _ := time.Parse(time.RFC3339, c.text(name)) // as number
	return t
}

// read reads the body. A field that the contract does not have is an error.
func read[T any](c *call) (T, error) {
	var in T
	if err := apitypes.Read(c.r.Body, &in, true); err != nil {
		return in, unread(err)
	}
	return in, nil
}

// sent says that a handler wrote its answer itself.
type sent struct{}

// writeTime is how long the other side may take for an answer that does not stream.
const writeTime = 2 * time.Minute

func (s *Server) answer(c *call, v any) {
	if _, own := v.(sent); own {
		return
	}
	status := c.op.success
	if _, effect := v.(*apitypes.Effect); effect && c.op.effect {
		status = http.StatusAccepted
	}
	if v == nil {
		c.w.WriteHeader(http.StatusNoContent)
		return
	}
	s.write(c.w, c.r, status, "application/json", v)
}

func (s *Server) write(w http.ResponseWriter, r *http.Request, status int, kind string, v any) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(writeTime)) // a test has no connection
	w.Header().Set("Content-Type", kind)
	w.WriteHeader(status)
	if err := apitypes.Write(w, v); err != nil && r.Context().Err() == nil {
		s.Log.Debug("an answer did not arrive", "path", r.Pattern, "error", err)
	}
}

// file sends a file that is in memory. It can have 32 MB, and the line can be slow.
func (s *Server) file(c *call, kind, name string, content []byte) (any, error) {
	h := c.w.Header()
	h.Set("Content-Type", kind)
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	h.Set("Content-Length", strconv.Itoa(len(content)))
	_ = http.NewResponseController(c.w).SetWriteDeadline(time.Now().Add(downloadTime)) // a test has no connection
	if _, err := c.w.Write(content); err != nil {
		s.Log.Debug("a file did not arrive", "path", c.r.Pattern, "error", err)
	}
	return sent{}, nil
}

// refuse writes a problem. One that no part of flo foresaw goes to the log, and the answer does not show it.
func (s *Server) refuse(w http.ResponseWriter, r *http.Request, err error) {
	p := s.problem(r, err)
	if wait, ok := errors.AsType[auth.Waiting](err); ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.After.Seconds())+1))
	} else if p.Status == http.StatusTooManyRequests || p.Status == http.StatusServiceUnavailable {
		w.Header().Set("Retry-After", "5")
	}
	if p.Status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	s.write(w, r, int(p.Status), "application/problem+json", p)
}

func (s *Server) problem(r *http.Request, err error) apitypes.Problem {
	if p, ok := errors.AsType[apitypes.Problem](err); ok {
		return p
	}
	if errors.Is(err, context.Canceled) && r.Context().Err() != nil {
		return apitypes.Problem{Code: "gone", Status: 499, Title: "The question was stopped.", Next: "Ask again."} // nobody reads it
	}
	if wrong, ok := errors.AsType[*pgconn.PgError](err); ok && wrong.Code == "25006" { // read_only_sql_transaction
		return apitypes.Problem{Code: "read_only", Status: http.StatusServiceUnavailable, Title: "This server takes no changes now: its settings database is a standby.", Next: "Make the change on the primary server."}
	}
	s.Log.Error("a request failed", "route", r.Pattern, "error", err)
	if full, ok := errors.AsType[*pgconn.PgError](err); ok && full.Code == "53100" { // disk_full
		return apitypes.Problem{Code: "disk_full", Status: http.StatusServiceUnavailable, Title: "The disk of the settings database is full, so no change can be saved.", Next: "Make space on it. On the server: sudo flo doctor names the disk."}
	}
	_, refused := errors.AsType[*pgconn.ConnectError](err)
	_, broke := errors.AsType[*net.OpError](err) // PostgreSQL ended in the middle of a request
	if refused || broke || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.ErrUnexpectedEOF) || pgconn.Timeout(err) {
		return apitypes.Problem{Code: "database_away", Status: http.StatusServiceUnavailable, Title: "The settings database does not answer.", Next: "Flows are still stored. Try again in a minute. On the server: systemctl status postgresql."}
	}
	return apitypes.Problem{Code: "failed", Status: http.StatusInternalServerError, Title: "flo could not do this.", Next: "Try again. If it stays, look at journalctl -u flo-api."}
}

// guard stands before every request: it keeps the program up, and sets what each answer says to the browser.
func (s *Server) guard(next http.Handler) http.Handler {
	cross := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if x := recover(); x != nil && x != http.ErrAbortHandler {
				s.Log.Error("a request broke", "route", r.Pattern, "error", x, "stack", string(debug.Stack()))
				s.refuse(w, r, errors.New("it broke"))
			}
		}()
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Content-Security-Policy", s.pages.policy)
		if err := cross.Check(r); err != nil {
			s.refuse(w, r, apitypes.Problem{Code: "bad_origin", Status: http.StatusForbidden, Title: "This request came from another site.", Next: "Open the page of flo itself. Behind a proxy, the proxy must send the Host that the browser sent."})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// origin is where a request came from.
type origin struct {
	address netip.Addr
	secure  bool   // the browser used TLS
	root    bool   // root on this server, over the socket
	below   string // the path of the site that flo stands below, such as /flo
}
