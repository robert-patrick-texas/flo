package client

import (
	"context"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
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
	err := mock(t).Live(t.Context(), func(e string, _ []byte) error { event = e; return stop })
	if !errors.Is(err, stop) || event != "newest" {
		t.Errorf("got %q, %v", event, err)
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
