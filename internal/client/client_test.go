package client

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/mockapi"
)

func mock(t *testing.T) *Client {
	t.Helper()
	h, err := mockapi.New()
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return Server(s.URL+"/", "a-token")
}

func TestDo(t *testing.T) {
	c := mock(t)
	var a apitypes.Answer
	err := c.Do(t.Context(), "POST", "/query", apitypes.Query{View: "counted", Kind: "ranking", GroupBy: []string{"app"}, Time: apitypes.TimeRange{Last: "1h"}}, &a)
	if err != nil || len(a.Rows) == 0 {
		t.Fatalf("%d rows: %v", len(a.Rows), err)
	}
	err = c.Do(t.Context(), "POST", "/query", apitypes.Query{View: "all"}, &a)
	var p apitypes.Problem
	if !errors.As(err, &p) || p.Status != 400 {
		t.Errorf("a wrong query gave %v", err)
	}
}

func TestDownload(t *testing.T) {
	var b strings.Builder
	if err := mock(t).Download(t.Context(), "/csv/ranges", &b); err != nil || !strings.HasPrefix(b.String(), "prefix,site") {
		t.Errorf("got %q, %v", b.String(), err)
	}
}

func TestLive(t *testing.T) {
	stop := errors.New("enough")
	var event string
	err := mock(t).Live(t.Context(), func(e string, _ []byte) error {
		if event = e; e == "" {
			return nil // a sign of life
		}
		return stop
	})
	if !errors.Is(err, stop) || event != "newest" {
		t.Errorf("got %q, %v", event, err)
	}
}

// A server that sends on, perhaps to plain HTTP, never gets the token to the next address.
func TestTheTokenGoesToOneAddressOnly(t *testing.T) {
	asked := false
	next := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	defer next.Close()
	for _, status := range []int{301, 302, 303, 307, 308} {
		first := httptest.NewTLSServer(http.RedirectHandler(next.URL, status))
		c := Server(first.URL, "a-token")
		c.http.Transport.(*http.Transport).TLSClientConfig = first.Client().Transport.(*http.Transport).TLSClientConfig
		err := c.Do(t.Context(), "GET", "/status", nil, nil)
		if asked || !errors.Is(err, ErrAway) || !strings.Contains(err.Error(), "it sends on to "+next.URL) {
			t.Errorf("%d: the next address was asked: %v; %v", status, asked, err)
		}
		first.Close()
	}
}

func TestAway(t *testing.T) {
	if err := Socket(filepath.Join(t.TempDir(), "none")).Do(t.Context(), "GET", "/status", nil, nil); !errors.Is(err, ErrAway) {
		t.Errorf("got %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Socket("/nowhere").Do(ctx, "GET", "/status", nil, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("a stopped question gave %v", err)
	}
}

// flo-api is killed while it answers a change. The person learns that the change may be saved.
func TestAServerThatEndsInItsAnswer(t *testing.T) {
	for name, says := range map[string]string{"before a word of it": "", "in the middle": `{"version":`} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if says != "" {
				_, _ = io.WriteString(w, says)
				_ = http.NewResponseController(w).Flush()
			}
			panic(http.ErrAbortHandler)
		}))
		err := Server(s.URL, "").Do(t.Context(), "POST", "/labels", struct{}{}, new(apitypes.Version))
		s.Close()
		if !errors.Is(err, ErrAway) || !strings.Contains(err.Error(), "look whether it was saved") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// No question waits for ever. Each has the time that query.timeout can give it: in line, and then to run.
func TestAServerThatNeverAnswers(t *testing.T) {
	options := config.Options()
	timeout := options[slices.IndexFunc(options, func(o config.Option) bool { return o.Key == "query.timeout" })]
	most, err := config.ParseDuration(timeout.Max.(string))
	if err != nil {
		t.Fatal(err)
	}
	silent := func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }
	halfway := func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"version":`)
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	}
	do := func(ctx context.Context, c *Client) error {
		return c.Do(ctx, "GET", "/version", nil, new(apitypes.Version))
	}
	for name, k := range map[string]struct {
		client *Client
		server http.HandlerFunc
		ask    func(context.Context, *Client) error
	}{
		"Do over the socket": {Socket("/run/flo/api.sock"), silent, do},
		"Do":                 {Server("http://flo.example.com", ""), silent, do},
		"Do, half an answer": {Server("http://flo.example.com", ""), halfway, do},
		"Download":           {Server("http://flo.example.com", ""), silent, func(ctx context.Context, c *Client) error { return c.Download(ctx, "/csv/ranges", io.Discard) }},
		"Live":               {Server("http://flo.example.com", ""), silent, func(ctx context.Context, c *Client) error { return c.Live(ctx, nil) }},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				memory := httptest.NewTestServer(t, k.server).Client().Transport.(*http.Transport)
				k.client.http.Transport.(*http.Transport).DialContext = memory.DialContext
				ctx, stop := context.WithTimeout(t.Context(), 24*time.Hour) // the test ends, whatever the client does
				defer stop()
				start := time.Now()
				err := k.ask(ctx, k.client)
				if took := time.Since(start); !errors.Is(err, ErrAway) || !strings.Contains(err.Error(), "systemctl status flo-api") || took < 2*most || took > 3*most {
					t.Errorf("after %s: %v", took, err)
				}
				ctx, stop = context.WithTimeout(t.Context(), time.Second)
				defer stop()
				start = time.Now()
				if err := k.ask(ctx, k.client); !errors.Is(err, ErrAway) || time.Since(start) != time.Second {
					t.Errorf("with a second, after %s: %v", time.Since(start), err)
				}
			})
		})
	}
}
