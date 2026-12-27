package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/client"
	"github.com/robert-patrick-texas/flo/internal/mockapi"
)

// runMock runs flo with some arguments against the mock API. scene is the header X-Flo-Mock of the mock,
// such as "role=operator" or "state=partial".
func runMock(t *testing.T, scene string, args ...string) (out, errOut string, code int) {
	t.Helper()
	return runWith(t, scene, "", args...)
}

// runWith is runMock with a text on standard input. The clock is that of the mock.
func runWith(t *testing.T, scene, in string, args ...string) (out, errOut string, code int) {
	t.Helper()
	return runOver(t, nil, scene, in, args...)
}

// routes answer in place of the mock, by method and path, such as "GET /imports/42". "*" sees each request, and answers none.
type routes map[string]http.HandlerFunc

// mock is made once: reading the contract takes longer than a command. It stores nothing.
var mock = sync.OnceValues(mockapi.New)

func runOver(t *testing.T, own routes, scene, in string, args ...string) (out, errOut string, code int) {
	t.Helper()
	return runClock(t, own, scene, in, func() time.Time { return mockapi.Now }, args...)
}

// runAt runs flo at another time than that of the mock.
func runAt(t *testing.T, now func() time.Time, args ...string) (errOut string, code int) {
	t.Helper()
	_, errOut, code = runClock(t, nil, "", "", now, args...)
	return errOut, code
}

func runClock(t *testing.T, own routes, scene, in string, now func() time.Time, args ...string) (out, errOut string, code int) {
	t.Helper()
	api, err := mock()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if see := own["*"]; see != nil {
			see(w, r)
		}
		if f := own[r.Method+" "+strings.TrimPrefix(r.URL.Path, "/api/v1")]; f != nil {
			f(w, r)
			return
		}
		r.Header.Set("X-Flo-Mock", scene)
		api.ServeHTTP(w, r)
	}))
	defer server.Close()
	var o, e bytes.Buffer
	a := &App{In: strings.NewReader(in), Out: &o, Err: &e, api: client.Server(server.URL, ""), now: now}
	code = Run(t.Context(), a, args)
	return o.String(), e.String(), code
}

// says answers with these texts in turn, and with the last one from then on. Without a text it gives only the status.
func says(status int, texts ...string) http.HandlerFunc {
	var asked atomic.Int64
	return func(w http.ResponseWriter, _ *http.Request) {
		n := min(int(asked.Add(1)), len(texts))
		w.WriteHeader(status)
		if n > 0 {
			_, _ = io.WriteString(w, texts[n-1]) // the test sees what is missing
		}
	}
}

// keeps reads the body of a request into to, and then answers with next.
func keeps(t *testing.T, to any, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(to); err != nil {
			t.Error(err)
		}
		next(w, r)
	}
}

func holds(t *testing.T, where, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("%s: %q is not in\n%s", where, w, text)
		}
	}
}
