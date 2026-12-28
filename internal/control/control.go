// Package control is how the commands on a server talk to flod, over a Unix socket that only root and the
// user flo-worker can open. It works while flo-api and PostgreSQL are down. flod serves Handler, and flo and
// flo-worker use Dial.
package control

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Socket is where flod serves. The folder is its own: systemd removes a runtime folder when its service stops, so two
// services never share one.
const Socket = "/run/flo-collector/control.sock"

// MaxHold is the longest time that one Hold lasts.
const MaxHold = time.Hour

// Collector is what flod can be asked to do.
type Collector interface {
	Status(context.Context) (*Status, error)
	// Hold stops the delivery to the database, so that a rebuild can replace a partition. The spool keeps
	// all flows. It ends by itself at the time limit, MaxHold at most, so a job that dies never stops flo for good. Only
	// one can be in force: a second one is refused.
	Hold(ctx context.Context, limit time.Duration) (*Hold, error)
	// Held says whether a hold is in force still. Ask right before each swap of a partition, and leave time for it: a
	// batch that arrives between the copy and the swap would be lost.
	Held(ctx context.Context, id string) (*Hold, error)
	// Release ends a hold. An ID that is not in force is an error, so nobody ends the hold of another.
	Release(ctx context.Context, id string) error
	// Drain stops listening, stores all that waits, and returns when the spool is empty. After the limit it is an error,
	// with the number of records that still wait. Either way flod listens again only after systemctl restart flod.
	Drain(ctx context.Context, limit time.Duration) error
	// Replay sends batches again from a time on. What is stored already is not stored twice.
	Replay(ctx context.Context, from time.Time) error
	// Capture writes what arrives to a pcap file until a limit is reached. An empty request stops it.
	Capture(context.Context, CaptureRequest) error
}

// Hold is a hold in force.
type Hold struct {
	ID   string    `json:"id"`
	Ends time.Time `json:"ends"` // by itself
}

// Status is the state of flod now. The API reads the minutes before from ClickHouse.
type Status struct {
	Version   string                `json:"version"`
	Collector uint16                `json:"collector"`
	Started   time.Time             `json:"started"`
	Settings  uint32                `json:"settings"` // version in use
	Clock     string                `json:"clock"`    // "system", or "traffic" in a test
	Listen    []string              `json:"listen"`
	Last      model.CollectorMinute `json:"last"` // the last full minute
	Spool     SpoolStatus           `json:"spool"`
	Capture   *CaptureStatus        `json:"capture"` // that runs, or the last one when its file is not whole
	Faults    []string              `json:"faults"`  // in plain words, worst first
}

type SpoolStatus struct {
	Bytes     uint64    `json:"bytes"`
	Limit     uint64    `json:"limit"`
	Records   uint64    `json:"records"`
	Oldest    time.Time `json:"oldest,omitzero"` // not there: nothing waits
	Batch     uint64    `json:"batch"`           // newest number
	Databases []Feed    `json:"databases"`
	Hold      *Hold     `json:"hold"` // nil: delivery goes on
	Again     *Again    `json:"again,omitempty"`
}

// Again is the last time that a flow database had lost flows, so that the spool sent them once more, as they were on their arrival. What was
// corrected in them since then is gone.
type Again struct {
	At   time.Time `json:"at"`
	From time.Time `json:"from"` // the arrival of the first one
}

// Feed is the delivery to one database.
type Feed struct {
	Name   string `json:"name"`
	Stored uint64 `json:"stored"` // all batches up to this one are in it
	Error  string `json:"error"`  // what went wrong last, or ""
}

type CaptureRequest struct {
	File    string `json:"file"` // a new file in the capture directory of the options
	Router  string `json:"router"`
	Bytes   int64  `json:"bytes"`
	Seconds int64  `json:"seconds"`
}

type CaptureStatus struct {
	File    string    `json:"file"`
	Bytes   int64     `json:"bytes"`
	Packets int64     `json:"packets"`
	Started time.Time `json:"started"`
	Running bool      `json:"running"`
	Fault   string    `json:"fault"` // why the file is not whole, or ""
}

type seconds struct {
	Seconds int64 `json:"seconds"`
}

func (s seconds) duration() time.Duration { return time.Duration(s.Seconds) * time.Second }

type name struct {
	ID string `json:"id"`
}

type moment struct {
	From time.Time `json:"from"`
}

const maxBody = 1 << 20

// Handler serves c.
func Handler(c Collector) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		s, err := c.Status(r.Context())
		answer(w, s, err)
	})
	handle(mux, "/hold", func(ctx context.Context, in seconds) (*Hold, error) {
		if limit := in.duration(); limit > 0 && limit <= MaxHold {
			return c.Hold(ctx, limit)
		}
		return nil, fmt.Errorf("a hold lasts from 1 second to %d minutes", int(MaxHold.Minutes()))
	})
	handle(mux, "/held", func(ctx context.Context, in name) (*Hold, error) { return c.Held(ctx, in.ID) })
	handle(mux, "/release", func(ctx context.Context, in name) (none, error) { return none{}, c.Release(ctx, in.ID) })
	handle(mux, "/drain", func(ctx context.Context, in seconds) (none, error) { return none{}, c.Drain(ctx, in.duration()) })
	handle(mux, "/replay", func(ctx context.Context, in moment) (none, error) { return none{}, c.Replay(ctx, in.From) })
	handle(mux, "/capture", func(ctx context.Context, in CaptureRequest) (none, error) { return none{}, c.Capture(ctx, in) })
	return mux
}

type none struct{}

func handle[In, Out any](mux *http.ServeMux, path string, f func(context.Context, In) (Out, error)) {
	mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
		var in In
		if err := apitypes.Read(http.MaxBytesReader(w, r.Body, maxBody), &in, true); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		out, err := f(r.Context(), in)
		answer(w, out, err)
	})
}

func answer(w http.ResponseWriter, v any, err error) {
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = apitypes.Write(w, v) // the caller went away: nothing to do
}

type client struct {
	http  *http.Client
	limit time.Duration
}

// callLimit is the longest wait for an answer, beside the time that a caller gives to Drain.
const callLimit = 10 * time.Second

// Dial gives the flod that listens on a socket: Socket, but for tests. It connects at the first call.
func Dial(socket string) Collector {
	return client{limit: callLimit, http: &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			conn, err := new(net.Dialer).DialContext(ctx, "unix", socket)
			if err != nil {
				return nil, fmt.Errorf("the collector does not answer on %s: run this as root, and look at systemctl status flod: %w", socket, err)
			}
			return conn, nil
		},
	}}}
}

func (c client) call(ctx context.Context, method, path string, in, out any) error {
	ctx, cancel := context.WithTimeout(ctx, c.limit)
	defer cancel()
	body := new(bytes.Buffer)
	if err := apitypes.Write(body, in); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://flod"+path, body)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if errors.Is(err, context.DeadlineExceeded) {
		next := "flo spool status" // it shows how far the work is
		if path == "/status" {
			next = "systemctl status flod"
		}
		return fmt.Errorf("the collector did not answer in time: look at %s", next)
	}
	if err != nil {
		if u, ok := err.(*url.Error); ok {
			return u.Err
		}
		return err
	}
	defer resp.Body.Close()
	limited := io.LimitReader(resp.Body, maxBody)
	if resp.StatusCode != http.StatusOK {
		text, _ := io.ReadAll(limited)
		return fmt.Errorf("the collector refused: %s", bytes.TrimSpace(text))
	}
	return apitypes.Read(limited, out, false)
}

func (c client) do(ctx context.Context, path string, in any) error {
	return c.call(ctx, http.MethodPost, path, in, new(none))
}

func (c client) Status(ctx context.Context) (*Status, error) {
	s := new(Status)
	return s, c.call(ctx, http.MethodGet, "/status", none{}, s)
}

func (c client) Hold(ctx context.Context, limit time.Duration) (*Hold, error) {
	return c.hold(ctx, "/hold", seconds{int64(limit.Seconds())})
}

func (c client) Held(ctx context.Context, id string) (*Hold, error) {
	return c.hold(ctx, "/held", name{id})
}

func (c client) hold(ctx context.Context, path string, in any) (*Hold, error) {
	h := new(Hold)
	if err := c.call(ctx, http.MethodPost, path, in, h); err != nil {
		return nil, err
	}
	return h, nil
}

func (c client) Release(ctx context.Context, id string) error {
	return c.do(ctx, "/release", name{id})
}

func (c client) Drain(ctx context.Context, limit time.Duration) error {
	c.limit = limit + callLimit
	return c.do(ctx, "/drain", seconds{int64(limit.Seconds())})
}

func (c client) Replay(ctx context.Context, from time.Time) error {
	return c.do(ctx, "/replay", moment{from})
}
func (c client) Capture(ctx context.Context, r CaptureRequest) error { return c.do(ctx, "/capture", r) }
