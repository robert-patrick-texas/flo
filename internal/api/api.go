// Package api answers /api/v1 and gives out the web pages. The contract (contract/openapi) names every route, its role and its
// limits: the frame takes them from there, checks each request against it, and calls the handler with the operationId.
//
// Each area has files of its own. A new area adds a file such as capacity_routes.go with
//
//	func init() { add((*Server).capacityRoutes) }
//
// where capacityRoutes gives its handlers by operationId. Each route of the contract has one.
package api

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ClickHouse/ch-go/chpool"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/auth"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/query"
	"github.com/robert-patrick-texas/flo/internal/ranges"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// Options is what a Server works with.
type Options struct {
	DB        *pgxpool.Pool // the settings database
	Flows     *chpool.Pool  // the flow database, with the user who may only read
	Settings  *settings.Store
	Auth      *auth.Auth
	Questions *query.Querier
	Config    func() *config.Config
	Log       *slog.Logger
	Now       func() time.Time // nil: the clock of the server
	RootID    uint32           // the user who is root on the socket. A test gives its own
	Pages     fs.FS            // the web pages. nil: those in the program

	// What other packages build.
	Imports   Imports
	Alerts    Alerts
	FullDisks func() []string // names each disk of this server that is full
}

// Server is a http.Handler for both listeners.
type Server struct {
	Options
	handler  http.Handler
	doc      *openapi3.T
	proxies  []netip.Prefix // api.trusted_proxies
	started  time.Time
	unmissed sync.Map // of tally.What: when howFar last saw that nobody misses its count
	searches *searches
	live     *live
	exports  *exports
	figures  *figures
	servers  serverBook
	once     once
	pages    *pages
	state    kept[*state]
	healthy  kept[bool]
	large    chan struct{} // holds one: see oneLarge
	screens  http.Handler  // answers a wall screen in the place of this server. nil: this one does
}

// handler answers one route. It gives the body, or nil for none.
type handler func(*call) (any, error)

// handlers has the routes of an area by operationId.
type handlers map[string]handler

var areas []func(*Server) handlers

func add(area func(*Server) handlers) { areas = append(areas, area) }

// New makes the server. Run does its work in the background.
func New(o Options) (*Server, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	doc, err := openapi3.NewLoader().LoadFromData(contract.OpenAPI)
	if err != nil {
		return nil, fmt.Errorf("contract/openapi.json: %w", err)
	}
	s := &Server{Options: o, doc: doc, started: o.Now(), large: make(chan struct{}, 1), proxies: ranges.Prefixes(o.Config().List("api.trusted_proxies")...)}
	s.searches, s.figures = newSearches(s), &figures{s: s}
	s.figures.tagged.keep, s.figures.counted.keep, s.figures.there.keep = figuresKept, figuresKept, statusKept
	s.state.keep, s.healthy.keep = statusKept, statusKept
	s.live, s.exports = newLive(s), &exports{s: s, wake: make(chan struct{}, 1), mine: map[int64]bool{}, writing: map[int64]int64{}}
	if s.pages, err = newPages(o.Pages); err != nil {
		return nil, err
	}
	routes, err := contract.Routes()
	if err != nil {
		return nil, err
	}
	all := handlers{}
	for _, area := range areas {
		maps.Copy(all, area(s))
	}
	mux := http.NewServeMux()
	for _, r := range routes {
		op, err := s.operation(r)
		if err != nil {
			return nil, err
		}
		h := all[r.Operation]
		if h == nil {
			return nil, fmt.Errorf("nothing answers %s of the contract", r.Operation)
		}
		delete(all, r.Operation)
		mux.HandleFunc(r.Method+" /api/v1"+r.Path, func(w http.ResponseWriter, req *http.Request) { s.serve(w, req, op, h) })
	}
	if len(all) > 0 {
		return nil, fmt.Errorf("the contract has no route for %v", slices.Sorted(maps.Keys(all)))
	}
	mux.HandleFunc("/api/", s.noRoute(routes))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { s.pages.serve(w, r, s.originOf(r).below) })
	s.handler = s.guard(mux)
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.handler.ServeHTTP(w, r) }

// Run does what goes on without a request, until ctx ends.
func (s *Server) Run(ctx context.Context) {
	var all sync.WaitGroup
	all.Go(func() { s.live.run(ctx) })
	all.Go(func() { s.exports.run(ctx) })
	all.Go(func() { s.lookEachHour(ctx) })
	all.Wait()
}

// noRoute tells a wrong method from a path that is not there.
func (s *Server) noRoute(routes []contract.Route) http.HandlerFunc {
	paths := http.NewServeMux()
	known := map[string][]string{}
	for _, r := range routes {
		if known[r.Path] == nil {
			paths.HandleFunc("/api/v1"+r.Path, func(http.ResponseWriter, *http.Request) {})
		}
		known[r.Path] = append(known[r.Path], r.Method)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		p := apitypes.Problem{Code: "not_found", Status: http.StatusNotFound, Title: "The API has no such route.", Next: "Look at the path. contract/openapi has them all."}
		if _, pattern := paths.Handler(r); pattern != "" {
			p.Code, p.Status, p.Title, p.Next = "wrong_method", http.StatusMethodNotAllowed, "This route does not take "+r.Method+".", "contract/openapi says what it takes."
			w.Header().Set("Allow", strings.Join(known[pattern[len("/api/v1"):]], ", "))
		}
		s.refuse(w, r, p)
	}
}

// Limits of a connection. An answer that streams sets its own deadline.
const (
	headerTime = 10 * time.Second
	idleTime   = 2 * time.Minute
	maxHeader  = 64 << 10
	stopTime   = 10 * time.Second
)

func (s *Server) web(work context.Context) *http.Server {
	return &http.Server{Handler: s, ReadHeaderTimeout: headerTime, IdleTimeout: idleTime, MaxHeaderBytes: maxHeader, ConnContext: s.peer,
		BaseContext: func(net.Listener) context.Context { return work }, ErrorLog: slog.NewLogLogger(s.Log.Handler(), slog.LevelDebug)}
}

// Serve answers on the listeners until ctx ends. Then it lets running answers end for a few seconds.
func (s *Server) Serve(ctx context.Context, listeners ...net.Listener) error {
	work, stop := context.WithCancel(ctx)
	defer stop()
	web := s.web(work)
	ended := make(chan error, len(listeners))
	for _, l := range listeners {
		go func() { ended <- web.Serve(l) }()
	}
	var err error
	select {
	case <-ctx.Done():
	case err = <-ended:
	}
	s.live.end() // else each open page keeps the program for stopTime
	last, done := context.WithTimeout(context.WithoutCancel(ctx), stopTime)
	defer done()
	if down := web.Shutdown(last); down != nil {
		_ = web.Close()
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
