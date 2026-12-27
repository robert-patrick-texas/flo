package cli

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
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
	mock, err := mockapi.New()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Flo-Mock", scene)
		mock.ServeHTTP(w, r)
	}))
	defer server.Close()
	var o, e bytes.Buffer
	a := &App{In: strings.NewReader(in), Out: &o, Err: &e, api: client.Server(server.URL, ""), now: func() time.Time { return mockapi.Now }}
	code = Run(t.Context(), a, args)
	return o.String(), e.String(), code
}
