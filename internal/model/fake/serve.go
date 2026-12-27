package fake

import (
	"net"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/control"
)

// Serve lets a collector answer on a socket, as flod does, until the test ends.
func Serve(t *testing.T, c control.Collector) (socket string) {
	t.Helper()
	socket = filepath.Join(t.TempDir(), "flod.sock")
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewUnstartedServer(control.Handler(c))
	s.Listener = l
	s.Start()
	t.Cleanup(s.Close)
	return socket
}
