package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/robert-patrick-texas/flo/contract"
	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/demo"
	"github.com/robert-patrick-texas/flo/internal/imports"
)

// demoSide stands before the routes. While an admin shows the demo network, it hands each request to a second Server, whose two
// databases hold only made-up things: so no page can mix the two networks. Who may sign in is asked of the real one always.
type demoSide struct {
	real    *Server
	next    http.Handler // the real network
	handler http.Handler // what stands in its place
	open    func(context.Context) (*demo.World, error)

	mu    sync.Mutex
	known time.Time // when the switch was read last
	fault error     // of the last look
	world *demo.World
	made  *Server
	stop  context.CancelFunc
	asked *sync.WaitGroup // the requests that made still answers
}

// demoHeader is on each answer about the demo network, also where the answer has no place to say so. The command line reads it.
const demoHeader = "Flo-Demo"

const (
	switchKept = 2 * time.Second
	demoOpen   = 15 * time.Second
)

// ofReal are the routes that always go to the real network: who may use flo, and this server. notInDemo are those that need flo-worker,
// another system, or a file on the disk: the demo has none of these.
var (
	ofReal = []string{"getWelcome", "setDemo", "getHealth", "getMetrics", "listAccounts", "createAccount", "deleteAccount", "getAccount", "updateAccount", "setPassword",
		"listTokens", "createToken", "deleteToken", "listOptions", "listAudit", "getAuditFile", "clearAudit", "listPageUse", "getAlertChannels", "setAlertChannels", "testAlertChannels"}
	ofPeople  = []string{"createAccount", "updateAccount", "deleteAccount"} // of ofReal: the demo copies the people again after them
	notInDemo = []string{"createImport", "applyImport", "rollBackImport", "createSource", "updateSource", "deleteSource", "runSource", "createSnmpCredential", "updateSnmpCredential", "deleteSnmpCredential",
		"discoverRouters", "createRebuild", "removeFlows", "createExport"}
)

// openDemo opens the two databases of the demo, with the user who may only read the flows.
func (s *Server) openDemo(ctx context.Context) (*demo.World, error) {
	p, err := demo.PlaceOf(s.Config(), true)
	if err != nil {
		return nil, err
	}
	p.Flows.Conns = int32(s.Config().Int("query.at_once")) + 8 // as flo-api has for the real network
	return demo.Open(ctx, p)
}

// WithDemo puts the demo before the real network, until ctx ends. flo-api calls it once, before it answers anybody.
func (s *Server) WithDemo(ctx context.Context) error {
	routes, err := contract.Routes()
	if err != nil {
		return err
	}
	d := s.demoFirst(routes)
	s.handler = d.handler
	context.AfterFunc(ctx, d.close)
	return nil
}

func (s *Server) demoFirst(routes []contract.Route) *demoSide {
	next := s.handler
	d := &demoSide{real: s, next: next, open: s.openDemo}
	mux := http.NewServeMux()
	mux.Handle("/", next)
	for _, r := range routes {
		switch {
		case r.Operation == "setDemo":
			mux.HandleFunc(r.Method+" /api/v1"+r.Path, func(w http.ResponseWriter, req *http.Request) {
				next.ServeHTTP(w, req)
				d.look()
			})
		case slices.Contains(ofPeople, r.Operation):
			mux.HandleFunc(r.Method+" /api/v1"+r.Path, func(w http.ResponseWriter, req *http.Request) {
				next.ServeHTTP(w, req)
				d.forget()
			})
		case r.Area == "session" || slices.Contains(ofReal, r.Operation):
		default:
			mux.HandleFunc(r.Method+" /api/v1"+r.Path, func(w http.ResponseWriter, req *http.Request) { d.serve(w, req, r.Operation) })
		}
	}
	d.handler = mux
	return d
}

func (d *demoSide) serve(w http.ResponseWriter, r *http.Request, operation string) {
	made, done, err := d.shown(r.Context())
	defer done()
	switch {
	case err != nil:
		d.real.refuse(w, r, err)
	case made == nil, operation == "getStatus" && r.URL.Query().Get("network") == "own":
		d.next.ServeHTTP(w, r)
	case slices.Contains(notInDemo, operation):
		d.real.refuse(w, r, apitypes.Problem{Code: "demo", Status: http.StatusUnprocessableEntity, Title: "The demo network cannot do this.", Next: "It works with your own network. An admin turns the demo off on the page Welcome."})
	default:
		if operation != "getVersion" { // it has a field for that, and a command about the people of flo asks it for the time zone
			w.Header().Set(demoHeader, "1")
		}
		made.handler.ServeHTTP(w, r)
	}
}

// forget makes the next request read the switch and the people again.
func (d *demoSide) forget() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.known = time.Time{}
}

// look makes the next request read the switch again, and tells the open pages to ask again.
func (d *demoSide) look() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.known = time.Time{}
	for _, s := range []*Server{d.real, d.made} {
		if s != nil {
			s.live.tell(event{kind: "settings", data: "{}"})
		}
	}
}

// shown gives the server of the demo while it is shown, and nil for the real network. done says that the request has its answer. A fault is kept as long as an answer: else all who
// wait here would ask a database that hangs, one behind the other.
func (d *demoSide) shown(ctx context.Context) (made *Server, done func(), err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.known.IsZero() || time.Since(d.known) >= switchKept {
		d.fault = d.read(ctx)
		d.known = time.Now()
	}
	if d.fault != nil || d.made == nil {
		return nil, func() {}, d.fault
	}
	d.asked.Add(1)
	return d.made, d.asked.Done, nil
}

// read asks for the switch, and opens or closes the demo.
func (d *demoSide) read(ctx context.Context) error {
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), demoOpen) // a browser that goes away does not decide for the others
	defer stop()
	on, err := d.real.Settings.Demo(ctx)
	switch {
	case err != nil:
		return err
	case !on:
		d.leave()
	case d.made == nil:
		err = d.enter(ctx)
	default:
		if err = d.world.Know(ctx, d.real.DB); err != nil { // sudo flo demo may have made another one
			d.leave()
			err = d.enter(ctx)
		}
	}
	return err
}

// enter opens the demo. One that is not there, or that another version of flo made, is turned off: people then see their own network, and
// every page says so.
func (d *demoSide) enter(ctx context.Context) error {
	w, err := d.open(ctx)
	if missing, ok := errors.AsType[apitypes.Problem](err); ok {
		d.real.Log.Warn("the pages show the real network again", "cause", missing.Text())
		return d.real.Settings.SetDemo(ctx, audit.System, false)
	}
	if err != nil {
		return err
	}
	if err := w.Know(ctx, d.real.DB); err != nil {
		w.Close()
		return err
	}
	o := d.real.Options
	o.DB, o.Flows, o.Settings, o.Questions = w.DB, w.Flows, w.Store, w.Questions(o.Config)
	o.Imports = imports.New(imports.Options{DB: w.DB, Store: w.Store, Stop: func() int { return o.Config().Int("worker.stop_percent") }})
	o.FullDisks = w.Faults // the full disks of the server are not of the demo
	made, err := New(o)
	if err != nil {
		w.Close()
		return err
	}
	made.screens = d.next // a wall goes on with the real network: its dashboard is one of those
	life, stop := context.WithCancel(context.Background())
	d.world, d.made, d.stop, d.asked = w, made, stop, &sync.WaitGroup{}
	go w.Store.Run(life, d.real.Log)
	go made.live.run(life)
	return nil
}

// leave ends the demo. Its databases close when the last request that began in it has its answer, and nobody waits for that: here every
// request waits for d.mu.
func (d *demoSide) leave() {
	if d.made == nil {
		return
	}
	d.stop()
	d.made.live.end()
	go func(asked *sync.WaitGroup, w *demo.World) {
		asked.Wait()
		w.Close()
	}(d.asked, d.world)
	d.world, d.made, d.stop = nil, nil, nil
}

func (d *demoSide) close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.leave()
}
