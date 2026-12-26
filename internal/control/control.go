// Package control is how the commands on a server talk to flod, over a Unix socket that only root and the
// user flo can open. It works while flo-api and PostgreSQL are down. flod serves Handler, and flo and
// flo-worker use Dial.
package control

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// Collector is what flod can be asked to do.
type Collector interface {
	Status(context.Context) (*Status, error)
	// Hold stops the delivery to the database, so that a rebuild can replace a partition. The spool keeps
	// all flows. It ends by itself at the time limit, so a job that dies never stops flo for good.
	Hold(ctx context.Context, limit time.Duration) error
	Release(context.Context) error
	// Drain stops listening, stores all that waits, and returns when the spool is empty.
	Drain(context.Context) error
	// Replay sends batches again from a time on. What is stored already is not stored twice.
	Replay(ctx context.Context, from time.Time) error
	// Capture writes what arrives to a pcap file until a limit is reached. An empty request stops it.
	Capture(context.Context, CaptureRequest) error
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
	Capture   *CaptureStatus        `json:"capture"`
	Faults    []string              `json:"faults"` // in plain words, worst first
}

type SpoolStatus struct {
	Bytes     uint64    `json:"bytes"`
	Limit     uint64    `json:"limit"`
	Records   uint64    `json:"records"`
	Oldest    time.Time `json:"oldest"` // zero: nothing waits
	Batch     uint64    `json:"batch"`  // newest number
	Databases []Feed    `json:"databases"`
	Held      bool      `json:"held"`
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
}

type seconds struct {
	Seconds int64 `json:"seconds"`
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
	handle(mux, "/hold", func(ctx context.Context, in seconds) error {
		return c.Hold(ctx, time.Duration(in.Seconds)*time.Second)
	})
	handle(mux, "/release", func(ctx context.Context, _ struct{}) error { return c.Release(ctx) })
	handle(mux, "/drain", func(ctx context.Context, _ struct{}) error { return c.Drain(ctx) })
	handle(mux, "/replay", func(ctx context.Context, in moment) error { return c.Replay(ctx, in.From) })
	handle(mux, "/capture", c.Capture)
	return mux
}

func handle[In any](mux *http.ServeMux, path string, f func(context.Context, In) error) {
	mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
		var in In
		if err := apitypes.Read(http.MaxBytesReader(w, r.Body, maxBody), &in, true); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		answer(w, struct{}{}, f(r.Context(), in))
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

type client struct{ http *http.Client }

// Dial gives the flod that listens on a socket. It connects at the first call.
func Dial(socket string) Collector {
	return client{&http.Client{Transport: &http.Transport{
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
	body := new(bytes.Buffer)
	if err := apitypes.Write(body, in); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://flod"+path, body)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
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
	return c.call(ctx, http.MethodPost, path, in, new(struct{}))
}

func (c client) Status(ctx context.Context) (*Status, error) {
	s := new(Status)
	return s, c.call(ctx, http.MethodGet, "/status", struct{}{}, s)
}

func (c client) Hold(ctx context.Context, limit time.Duration) error {
	return c.do(ctx, "/hold", seconds{int64(limit.Seconds())})
}
func (c client) Release(ctx context.Context) error { return c.do(ctx, "/release", struct{}{}) }
func (c client) Drain(ctx context.Context) error   { return c.do(ctx, "/drain", struct{}{}) }
func (c client) Replay(ctx context.Context, from time.Time) error {
	return c.do(ctx, "/replay", moment{from})
}
func (c client) Capture(ctx context.Context, r CaptureRequest) error { return c.do(ctx, "/capture", r) }
